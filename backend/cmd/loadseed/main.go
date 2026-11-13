// Command loadseed fills a LOAD-TEST database with realistic volumes (tenants, users, crops, prices, listings, orders, chat, notifications,
// posts) directly, in batches, so a load test (loadtest/) has something to read at the size of the target (100,000 users). It writes the
// documents the services would write, with the real model types, but skips the services: the public API is rate limited and would take
// days. Start the API on the same database afterwards: it creates its indexes at start-up.
//
// Guards: it refuses unless the database name contains "loadtest" (or -i-know-this-is-a-load-test-db), refuses APP_ENV=production,
// refuses a database that already holds users unless -drop is given (which only works for a loadtest-named database), and refuses a
// MongoDB that is not on this machine unless -allow-remote is given (a staging cluster). Everything it makes is fake. All accounts share
// one random password (printed once, never stored in the repository); a CSV of member accounts is written for the load scripts.
package main

import (
	"context"
	"crypto/rand"
	"encoding/csv"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"math"
	mrand "math/rand/v2" // nosemgrep: go.lang.security.audit.crypto.math_random.math-random-used -- a seeded generator makes the same fake load-test data every time; it never makes a secret
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/privacy"
	"github.com/agriconnect/backend/internal/psgc"
	"github.com/joho/godotenv"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"golang.org/x/crypto/bcrypt"
)

type plan struct {
	users, tenants                                            int
	listingsPerFarmer, ordersPerBuyer, supplyProductsPerSupp  float64
	supplyOrdersPerMember, convsPerUser, msgsPerConv, notifPU float64
	postsPerUser                                              float64
}

func main() {
	_ = godotenv.Load()
	users := flag.Int("users", 5000, "how many users (100000 for the full target)")
	tenants := flag.Int("tenants", 0, "how many municipalities (default users/400, at least 2)")
	dbName := flag.String("db", "agriconnect_loadtest", "database name (must contain \"loadtest\")")
	drop := flag.Bool("drop", false, "drop the database first (only for a loadtest-named database)")
	allowRemote := flag.Bool("allow-remote", false, "allow a MongoDB that is not on this machine (a staging cluster)")
	forceName := flag.Bool("i-know-this-is-a-load-test-db", false, "allow a database name without \"loadtest\" (never a real one)")
	accounts := flag.String("accounts", "../loadtest/accounts.csv", "where to write the member accounts the load scripts sign in with")
	nAccounts := flag.Int("accounts-count", 2000, "how many member accounts to write")
	seed := flag.Uint64("seed", 1, "random seed (same seed, same data)")
	flag.Parse()

	uri := os.Getenv("MONGO_URI")
	if err := guard(uri, *dbName, *drop, *allowRemote, *forceName); err != nil {
		log.Fatalf("refused: %v", err)
	}
	if *tenants <= 0 {
		*tenants = max(2, *users/400)
	}
	p := plan{users: *users, tenants: *tenants, listingsPerFarmer: 3, ordersPerBuyer: 3, supplyProductsPerSupp: 20, supplyOrdersPerMember: 1.5, convsPerUser: 0.5, msgsPerConv: 20, notifPU: 25, postsPerUser: 0.5}

	ctx := context.Background()
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		log.Fatalf("connect: %v", err)
	}
	defer client.Disconnect(ctx)
	db := client.Database(*dbName)
	if *drop {
		if err := db.Drop(ctx); err != nil {
			log.Fatalf("drop: %v", err)
		}
		log.Printf("dropped %s", *dbName)
	}
	if n, _ := db.Collection("users").EstimatedDocumentCount(ctx); n > 0 {
		log.Fatalf("refused: %s already holds %d users (use -drop on a loadtest database)", *dbName, n) // #nosec G706 -- an operator's own flag value in a dev tool
	}

	r := mrand.New(mrand.NewPCG(*seed, 0x9e3779b97f4a7c15)) // #nosec G404 -- repeatable fake load-test data, never a secret
	password := randomPassword()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12) // the real cost: a sign-in under load costs what it will cost in production
	if err != nil {
		log.Fatalf("hash: %v", err)
	}
	if err := run(ctx, db, r, p, string(hash), *accounts, *nAccounts); err != nil {
		log.Fatalf("seed: %v", err)
	}
	fmt.Printf("done. every account's password: %s\naccounts file: %s (%d member accounts)\n", password, *accounts, *nAccounts)
}

// guard enforces the safety rules; it returns an error that says what to change.
func guard(uri, db string, drop, allowRemote, forceName bool) error {
	if os.Getenv("APP_ENV") == "production" {
		return fmt.Errorf("APP_ENV is production")
	}
	if uri == "" {
		return fmt.Errorf("MONGO_URI is not set")
	}
	if !strings.Contains(strings.ToLower(db), "loadtest") && !forceName {
		return fmt.Errorf("the database name %q does not contain \"loadtest\"", db)
	}
	if drop && !strings.Contains(strings.ToLower(db), "loadtest") {
		return fmt.Errorf("-drop only works for a database whose name contains \"loadtest\"")
	}
	u, err := url.Parse(uri)
	if err != nil {
		return fmt.Errorf("MONGO_URI is not a valid address")
	}
	h := strings.ToLower(u.Hostname())
	if !allowRemote && h != "localhost" && h != "127.0.0.1" && h != "::1" {
		return fmt.Errorf("MONGO_URI is not on this machine (add -allow-remote for a staging cluster)")
	}
	return nil
}

func randomPassword() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "Lt-" + hex.EncodeToString(b)
}

// batcher inserts documents in batches of 5,000.
type batcher struct {
	ctx  context.Context
	coll *mongo.Collection
	buf  []any
	n    int
}

func (b *batcher) add(doc any) error {
	b.buf = append(b.buf, doc)
	if len(b.buf) >= 5000 {
		return b.flush()
	}
	return nil
}

func (b *batcher) flush() error {
	if len(b.buf) == 0 {
		return nil
	}
	if _, err := b.coll.InsertMany(b.ctx, b.buf, options.InsertMany().SetOrdered(false)); err != nil {
		return err
	}
	b.n += len(b.buf)
	b.buf = b.buf[:0]
	return nil
}

type account struct {
	id      bson.ObjectID
	name    string
	role    models.Role
	tenant  int // index into tenants
	email   string
	created time.Time
}

func run(ctx context.Context, db *mongo.Database, r *mrand.Rand, p plan, hash, accountsPath string, nAccounts int) error {
	start := time.Now()
	ix := psgc.MustDefault()
	now := time.Now()
	yearAgo := now.AddDate(-1, 0, 0)
	when := func() time.Time { return yearAgo.Add(time.Duration(r.Int64N(int64(now.Sub(yearAgo))))) }

	// --- places: real municipalities and cities; each tenant gets one
	var munis []*psgc.Place
	for _, reg := range ix.Regions() {
		for _, prov := range ix.Children(reg.Code) {
			for _, m := range ix.Children(prov.Code) {
				if m.Level == psgc.LevelMunicipality || m.Level == psgc.LevelCity {
					munis = append(munis, m)
				}
			}
		}
	}
	if len(munis) < p.tenants {
		return fmt.Errorf("only %d municipalities in the place list, need %d", len(munis), p.tenants)
	}
	r.Shuffle(len(munis), func(i, j int) { munis[i], munis[j] = munis[j], munis[i] })

	type tenantInfo struct {
		id  bson.ObjectID
		loc psgc.Location
	}
	tenants := make([]tenantInfo, p.tenants)
	tb := &batcher{ctx: ctx, coll: db.Collection("tenants")}
	for i := range tenants {
		loc, err := ix.Locate(munis[i].Code)
		if err != nil {
			return err
		}
		id := bson.NewObjectID()
		activated := yearAgo
		tenants[i] = tenantInfo{id, loc}
		if err := tb.add(models.Tenant{ID: id, Name: loc.Municipality, Type: models.TenantMunicipality, Region: loc.Region, Province: loc.Province, Municipality: loc.Municipality,
			PlaceCodes: models.PlaceCodes{RegionCode: loc.RegionCode, ProvinceCode: loc.ProvinceCode, MunicipalityCode: loc.MunicipalityCode},
			Status:     models.TenantActive, SeatLimit: 0, ActivatedAt: &activated, CreatedAt: yearAgo, UpdatedAt: yearAgo}); err != nil {
			return err
		}
	}
	if err := tb.flush(); err != nil {
		return err
	}
	log.Printf("tenants: %d", tb.n)

	// tenant popularity: a few big municipalities and a long tail (weights ~ 1/rank^0.8)
	weights := make([]float64, p.tenants)
	var total float64
	for i := range weights {
		weights[i] = 1 / math.Pow(float64(i+1), 0.8)
		total += weights[i]
	}
	pickTenant := func() int {
		x := r.Float64() * total
		for i, w := range weights {
			if x -= w; x <= 0 {
				return i
			}
		}
		return p.tenants - 1
	}

	// --- users: 60% farmers, 25% buyers, 10% suppliers, the rest staff (one admin per tenant first)
	ub := &batcher{ctx: ctx, coll: db.Collection("users")}
	var farmers, buyers, suppliers, members []account
	consent := &models.PrivacyConsent{Version: privacy.Version, At: yearAgo}
	crops := []string{"Rice", "Corn", "Tomato", "Eggplant", "Banana", "Mango", "Cassava", "Sweet potato", "Cabbage", "Onion"}
	_ = crops
	mkUser := func(i int, role models.Role, tenant int) error {
		loc := tenants[tenant].loc
		a := account{id: bson.NewObjectID(), name: fmt.Sprintf("Load %s %d", role, i), role: role, tenant: tenant, email: fmt.Sprintf("load.%s.%d@loadtest.invalid", role, i), created: when()}
		u := models.User{ID: a.id, Email: a.email, Password: hash, Role: role, FirstName: "Load", LastName: fmt.Sprintf("%s %d", role, i), Status: models.StatusApproved,
			Region: loc.Region, Province: loc.Province, Municipality: loc.Municipality,
			PlaceCodes: models.PlaceCodes{RegionCode: loc.RegionCode, ProvinceCode: loc.ProvinceCode, MunicipalityCode: loc.MunicipalityCode},
			TenantID:   tenants[tenant].id, Privacy: consent, CreatedAt: a.created, UpdatedAt: a.created}
		if role == models.RoleLGUStaff || role == models.RoleTenantAdmin {
			u.Permissions = models.PermissionPresets["full"]
		}
		if err := ub.add(u); err != nil {
			return err
		}
		switch role {
		case models.RoleFarmer:
			farmers = append(farmers, a)
			members = append(members, a)
		case models.RoleBuyer:
			buyers = append(buyers, a)
			members = append(members, a)
		case models.RoleSupplier:
			suppliers = append(suppliers, a)
			members = append(members, a)
		}
		return nil
	}
	for t := range tenants {
		if err := mkUser(t, models.RoleTenantAdmin, t); err != nil {
			return err
		}
	}
	for i := 0; i < p.users; i++ {
		role := models.RoleFarmer
		switch x := r.Float64(); {
		case x < 0.60:
		case x < 0.85:
			role = models.RoleBuyer
		case x < 0.95:
			role = models.RoleSupplier
		default:
			role = models.RoleLGUStaff
		}
		if err := mkUser(i, role, pickTenant()); err != nil {
			return err
		}
	}
	if err := ub.flush(); err != nil {
		return err
	}
	log.Printf("users: %d (farmers %d, buyers %d, suppliers %d)", ub.n, len(farmers), len(buyers), len(suppliers))
	if len(farmers) == 0 || len(buyers) == 0 || len(suppliers) == 0 {
		return fmt.Errorf("too few users to make a marketplace (use -users 100 or more)")
	}

	// --- crop catalog and 90 days of prices per region
	cb := &batcher{ctx: ctx, coll: db.Collection("crops")}
	type cropInfo struct {
		id    bson.ObjectID
		name  string
		unit  string
		price float64
	}
	var catalog []cropInfo
	for i, name := range crops {
		id := bson.NewObjectID()
		catalog = append(catalog, cropInfo{id, name, "kg", 20 + float64(i)*7})
		if err := cb.add(models.Crop{ID: id, Name: name, Keys: []string{strings.ToLower(name)}, LocalNames: []string{}, Category: models.CropGrains, DefaultUnit: "kg", Units: []string{"kg", "sack"}, Active: true, CreatedAt: yearAgo, UpdatedAt: yearAgo}); err != nil {
			return err
		}
	}
	if err := cb.flush(); err != nil {
		return err
	}
	pb := &batcher{ctx: ctx, coll: db.Collection("market_prices")}
	admin := bson.NewObjectID()
	for _, t := range tenants[:min(len(tenants), 40)] { // the recorders: the biggest municipalities
		for d := 0; d < 90; d++ {
			day := now.AddDate(0, 0, -d)
			for _, c := range catalog {
				price := c.price * (0.85 + 0.3*r.Float64())
				if err := pb.add(models.MarketPrice{ID: bson.NewObjectID(), CropID: c.id, CropName: c.name, Category: string(models.CropGrains), Unit: c.unit, Price: math.Round(price*100) / 100,
					Region: t.loc.Region, RegionCode: t.loc.RegionCode, MarketLocation: t.loc.Municipality + " Public Market", RecordedAt: day, Source: "LGU Agri Office", RecordedBy: admin, TenantID: t.id, CreatedAt: day, UpdatedAt: day}); err != nil {
					return err
				}
			}
		}
	}
	if err := pb.flush(); err != nil {
		return err
	}
	log.Printf("market prices: %d", pb.n)

	pick := func(a []account) account { return a[r.IntN(len(a))] }

	// --- produce listings and orders
	lb := &batcher{ctx: ctx, coll: db.Collection("produce_listings")}
	type listing struct {
		id    bson.ObjectID
		owner account
		crop  cropInfo
		price float64
	}
	var listings []listing
	for _, f := range farmers {
		n := int(math.Round(r.ExpFloat64() * p.listingsPerFarmer))
		for i := 0; i < min(n, 12); i++ {
			c := catalog[r.IntN(len(catalog))]
			price := math.Round(c.price*(0.8+0.5*r.Float64())*100) / 100
			l := listing{bson.NewObjectID(), f, c, price}
			listings = append(listings, l)
			t := when()
			if err := lb.add(models.ProduceListing{ID: l.id, FarmerID: f.id, FarmerName: f.name, CropName: c.name, Category: "Grains & Cereals", Quantity: float64(50 + r.IntN(950)), Unit: "kg", PricePerUnit: price,
				HarvestDate: t, Location: tenants[f.tenant].loc.Municipality, Description: "Fresh harvest, ready for pickup or delivery.", Status: models.ListingAvailable, CreatedAt: t, UpdatedAt: t}); err != nil {
				return err
			}
		}
	}
	if err := lb.flush(); err != nil {
		return err
	}
	log.Printf("produce listings: %d", lb.n)
	if len(listings) == 0 {
		return fmt.Errorf("no listings were made")
	}
	statuses := []models.TransactionStatus{models.TxPending, models.TxQuoted, models.TxConfirmed, models.TxCompleted, models.TxCompleted, models.TxCompleted, models.TxCancelled}
	tb2 := &batcher{ctx: ctx, coll: db.Collection("produce_transactions")}
	for _, b := range buyers {
		n := int(math.Round(r.ExpFloat64() * p.ordersPerBuyer))
		for i := 0; i < min(n, 15); i++ {
			l := listings[r.IntN(len(listings))]
			qty := float64(1 + r.IntN(30))
			t := when()
			sub := math.Round(qty*l.price*100) / 100
			if err := tb2.add(models.ProduceTransaction{ID: bson.NewObjectID(), ListingID: l.id, CropName: l.crop.name, BuyerID: b.id, BuyerName: b.name, FarmerID: l.owner.id, FarmerName: l.owner.name,
				Quantity: qty, UnitPrice: l.price, Subtotal: sub, TotalPrice: sub, DeliveryMethod: "pickup", PaymentMethod: "cod", PaymentStatus: "pending_payment",
				Status: statuses[r.IntN(len(statuses))], CreatedAt: t, UpdatedAt: t}); err != nil {
				return err
			}
		}
	}
	if err := tb2.flush(); err != nil {
		return err
	}
	log.Printf("produce orders: %d", tb2.n)

	// --- supply products and orders
	sb := &batcher{ctx: ctx, coll: db.Collection("supply_products")}
	type product struct {
		id       bson.ObjectID
		supplier account
		name     string
		price    float64
	}
	var products []product
	cats := []models.SupplyCategory{models.SupplyFertilizer, models.SupplySeedsSeedlings, models.SupplyAnimalFeeds, models.SupplyTools, models.SupplyIrrigation}
	for _, s := range suppliers {
		for i := 0; i < int(p.supplyProductsPerSupp); i++ {
			price := math.Round((100+r.Float64()*2400)*100) / 100
			pr := product{bson.NewObjectID(), s, fmt.Sprintf("Product %d of %s", i, s.name), price}
			products = append(products, pr)
			t := when()
			if err := sb.add(models.SupplyProduct{ID: pr.id, SupplierID: s.id, SupplierName: s.name, IsVerified: r.IntN(3) == 0, Name: pr.name, Category: cats[r.IntN(len(cats))],
				Description: "Quality farm input.", Price: price, StockQuantity: 10 + r.IntN(500), Unit: "bag", Location: tenants[s.tenant].loc.Municipality, CreatedAt: t, UpdatedAt: t}); err != nil {
				return err
			}
		}
	}
	if err := sb.flush(); err != nil {
		return err
	}
	log.Printf("supply products: %d", sb.n)
	ob := &batcher{ctx: ctx, coll: db.Collection("supply_orders")}
	soStatus := []models.SupplyOrderStatus{models.SupplyOrderPending, models.SupplyOrderProcessing, models.SupplyOrderShipped, models.SupplyOrderCompleted, models.SupplyOrderCompleted, models.SupplyOrderCancelled}
	for _, m := range members {
		if m.role == models.RoleSupplier {
			continue
		}
		n := int(math.Round(r.ExpFloat64() * p.supplyOrdersPerMember))
		for i := 0; i < min(n, 8); i++ {
			pr := products[r.IntN(len(products))]
			qty := 1 + r.IntN(5)
			total := math.Round(float64(qty)*pr.price*100) / 100
			t := when()
			if err := ob.add(models.SupplyOrder{ID: bson.NewObjectID(), BuyerID: m.id, BuyerName: m.name, SupplierID: pr.supplier.id, SupplierName: pr.supplier.name,
				Items:    []models.SupplyOrderItem{{ProductID: pr.id, ProductName: pr.name, Quantity: qty, PricePerItem: pr.price}},
				Subtotal: total, TotalAmount: total, DeliveryMethod: models.DeliveryPickup, Status: soStatus[r.IntN(len(soStatus))], PaymentMethod: models.PaymentCOD, PaymentStatus: models.PaymentStatusPending, CreatedAt: t, UpdatedAt: t}); err != nil {
				return err
			}
		}
	}
	if err := ob.flush(); err != nil {
		return err
	}
	log.Printf("supply orders: %d", ob.n)

	// --- chat: conversations between a buyer and a farmer, with messages
	cvb := &batcher{ctx: ctx, coll: db.Collection("conversations")}
	mb := &batcher{ctx: ctx, coll: db.Collection("chat_messages")}
	nConv := int(float64(p.users) * p.convsPerUser)
	for i := 0; i < nConv; i++ {
		a, b := pick(buyers), pick(farmers)
		cid := bson.NewObjectID()
		count := 1 + int(r.ExpFloat64()*p.msgsPerConv)
		count = min(count, 200)
		t0 := when()
		var last time.Time
		var lastMsg models.LastMessageSummary
		for k := 0; k < count; k++ {
			s, rc := a, b
			if r.IntN(2) == 0 {
				s, rc = b, a
			}
			last = t0.Add(time.Duration(k) * 7 * time.Minute)
			content := fmt.Sprintf("Message %d: is it still available?", k)
			lastMsg = models.LastMessageSummary{SenderID: s.id, Content: content, CreatedAt: last}
			if err := mb.add(models.ChatMessage{ID: bson.NewObjectID(), ConversationID: cid, SenderID: s.id, SenderName: s.name, SenderRole: s.role, RecipientID: rc.id, Content: content, IsRead: k < count-1, CreatedAt: last}); err != nil {
				return err
			}
		}
		if err := cvb.add(models.Conversation{ID: cid, ParticipantIDs: []bson.ObjectID{a.id, b.id},
			Participants: []models.ConversationParticipant{{UserID: a.id, Name: a.name, Role: a.role}, {UserID: b.id, Name: b.name, Role: b.role}},
			LastMessage:  &lastMsg, UnreadCounts: map[string]int{a.id.Hex(): 0, b.id.Hex(): 0}, CreatedAt: t0, UpdatedAt: last}); err != nil {
			return err
		}
	}
	if err := cvb.flush(); err != nil {
		return err
	}
	if err := mb.flush(); err != nil {
		return err
	}
	log.Printf("conversations: %d, chat messages: %d", cvb.n, mb.n)

	// --- notifications and community posts
	nb := &batcher{ctx: ctx, coll: db.Collection("notifications")}
	types := []models.NotificationType{models.NotifTypeOrderStatus, models.NotifTypePaymentStatus, models.NotifTypeCommunityReply, models.NotifTypeSystem}
	for _, m := range members {
		n := int(r.ExpFloat64() * p.notifPU)
		for i := 0; i < min(n, 150); i++ {
			t := now.AddDate(0, 0, -r.IntN(90))
			if err := nb.add(models.Notification{ID: bson.NewObjectID(), UserID: m.id, Title: "Order update", Message: "An order was updated.", Type: types[r.IntN(len(types))], IsRead: r.IntN(4) != 0, CreatedAt: t}); err != nil {
				return err
			}
		}
	}
	if err := nb.flush(); err != nil {
		return err
	}
	log.Printf("notifications: %d", nb.n)
	pob := &batcher{ctx: ctx, coll: db.Collection("community_posts")}
	cats2 := []models.PostCategory{models.PostCategoryGeneral, models.PostCategoryCropAdvice, models.PostCategoryPestControl, models.PostCategoryMarketTalk}
	for i := 0; i < int(float64(p.users)*p.postsPerUser); i++ {
		a := pick(members)
		t := when()
		if err := pob.add(models.Post{ID: bson.NewObjectID(), AuthorID: a.id, AuthorName: a.name, AuthorRole: a.role, Title: "Tips for this season", Body: "Share what worked for you this harvest.", Category: cats2[r.IntN(len(cats2))],
			UpvotedBy: []bson.ObjectID{}, TotalReactions: r.IntN(30), CommentsCount: r.IntN(10), CreatedAt: t, UpdatedAt: t}); err != nil {
			return err
		}
	}
	if err := pob.flush(); err != nil {
		return err
	}
	log.Printf("community posts: %d", pob.n)

	// --- the accounts file for the load scripts (member accounts only: staff need two-step sign-in)
	if err := os.MkdirAll(dirOf(accountsPath), 0o750); err != nil {
		return err
	}
	f, err := os.OpenFile(accountsPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600) // #nosec G304 -- the operator chooses where the accounts file goes
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	_ = w.Write([]string{"email", "role", "id"})
	for i := 0; i < min(nAccounts, len(members)); i++ {
		m := members[r.IntN(len(members))]
		_ = w.Write([]string{m.email, string(m.role), m.id.Hex()})
	}
	w.Flush()
	log.Printf("finished in %s", time.Since(start).Round(time.Second))
	return w.Error()
}

func dirOf(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[:i]
	}
	return "."
}
