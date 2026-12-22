package service

import (
	"archive/zip"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const myExportMaxRows = 20_000

// mySource describes one CSV of a person's own export: a collection, whose rows are theirs, and the columns allowed out. Only listed
// columns are ever exported, so a secret (password hash, two-step material, token version) cannot leak by being added to a record later.
// ownerOnly names columns that are blank unless the person is the owner given by the field (a delivery address belongs to the buyer).
type mySource struct {
	file, coll string
	filter     func(me bson.ObjectID) bson.M
	cols       []string
	ownerOnly  map[string]string
}

func ownBy(field string) func(bson.ObjectID) bson.M {
	return func(me bson.ObjectID) bson.M { return bson.M{field: me} }
}

func eitherSide(a, b string) func(bson.ObjectID) bson.M {
	return func(me bson.ObjectID) bson.M { return bson.M{"$or": bson.A{bson.M{a: me}, bson.M{b: me}}} }
}

var mySources = []mySource{
	{"account.csv", "users", func(me bson.ObjectID) bson.M { return bson.M{"_id": me} },
		[]string{"email", "first_name", "last_name", "role", "phone", "address", "barangay", "municipality", "province", "region", "photo_url",
			"gcash_number", "gcash_name", "maya_number", "maya_name", "bank_name", "bank_account_no", "bank_account_name", "position",
			"profile.headline", "profile.bio", "profile.crops", "privacy.version", "privacy.at", "created_at", "last_login_at"}, nil},
	{"devices.csv", "sessions", ownBy("user_id"), []string{"created_at", "last_used_at", "expires_at", "ip", "user_agent", "device", "revoked_at"}, nil},
	{"posts.csv", "community_posts", ownBy("author_id"), []string{"created_at", "category", "title", "body", "image_url", "video_url", "total_reactions", "comments_count"}, nil},
	{"comments.csv", "community_comments", ownBy("author_id"), []string{"created_at", "post_id", "body"}, nil},
	{"messages.csv", "chat_messages", eitherSide("sender_id", "recipient_id"), []string{"created_at", "conversation_id", "sender_name", "content"}, nil},
	{"notifications.csv", "notifications", ownBy("user_id"), []string{"created_at", "title", "message", "link", "is_read"}, nil},
	{"crop-listings.csv", "produce_listings", ownBy("farmer_id"), []string{"created_at", "crop_name", "category", "quantity", "unit", "price_per_unit", "harvest_date", "location", "description", "status"}, nil},
	{"crop-orders.csv", "produce_transactions", eitherSide("buyer_id", "farmer_id"),
		[]string{"created_at", "crop_name", "buyer_name", "farmer_name", "quantity", "unit_price", "subtotal", "shipping_fee", "total_price", "delivery_method", "delivery_address", "contact_message", "payment_method", "payment_status", "payment_ref_no", "status"},
		map[string]string{"delivery_address": "buyer_id", "contact_message": "buyer_id", "payment_ref_no": "buyer_id"}},
	{"supply-products.csv", "supply_products", ownBy("supplier_id"), []string{"created_at", "name", "category", "description", "price", "stock_quantity", "unit", "location", "paused"}, nil},
	{"supply-orders.csv", "supply_orders", eitherSide("buyer_id", "supplier_id"),
		[]string{"created_at", "buyer_name", "supplier_name", "items", "subtotal", "shipping_fee", "total_amount", "delivery_method", "delivery_address", "payment_method", "payment_status", "payment_note", "payment_ref_no", "status"},
		map[string]string{"delivery_address": "buyer_id", "payment_note": "buyer_id", "payment_ref_no": "buyer_id"}},
	{"farm-finances.csv", "financial_entries", ownBy("farmer_id"), []string{"date", "type", "category", "title", "amount", "related_crop", "notes"}, nil},
	{"farm-calendar.csv", "farm_activities", ownBy("farmer_id"), []string{"date", "kind", "title", "crop", "notes", "done", "done_at"}, nil},
	{"my-farms.csv", "farms", ownBy("farmer_id"), []string{"created_at", "name", "status", "area_ha", "barangay", "crops", "ring", "evidence", "submitted_at", "decided_at", "decision_note", "consent_at", "assisted"}, nil},
	{"program-applications.csv", "program_applications", ownBy("farmer_id"), []string{"submitted_at", "program_id", "status", "remarks", "farmer_name", "farmer_phone", "farmer_municipality", "farm_size_hectares", "crops_grown", "rsbsa_number"}, nil},
	{"price-follows.csv", "price_watches", ownBy("user_id"), []string{"created_at", "crop_id", "unit", "region", "threshold_pct", "direction"}, nil},
	{"assistant-questions.csv", "ai_messages", ownBy("user_id"), []string{"created_at", "role", "text"}, nil},
	{"notification-devices.csv", "push_subscriptions", ownBy("user_id"), []string{"created_at", "endpoint_host"}, nil},
	{"your-actions.csv", "audit_logs", ownBy("actor_id"), []string{"created_at", "action", "target_label", "outcome", "ip", "user_agent"}, nil},
}

const myExportReadme = `This is a copy of the personal data AgriConnect keeps about you.

Each file is a spreadsheet (CSV, UTF-8). What is NOT here, on purpose: your password and sign-in secrets, other people's phone numbers and
addresses, and what other people wrote that is not addressed to you. Who you follow or block is shown in the app (Community > Blocked).
Records that the other side of an order also needs (orders, billing) and the security log stay when you delete your account, with your
name removed.

Questions, corrections or a deletion request: use the app (Profile > Privacy) or contact the Data Protection Officer named in the privacy notice.
`

// MyExport is a validated export of one person's own data.
type MyExport struct {
	Filename string
	svc      *ExportService
	actor    *models.User
}

// PrepareMyExport returns the signed-in person's own export. Anyone with an account may export their own data.
func (s *ExportService) PrepareMyExport(ctx context.Context, actorID string) (*MyExport, error) {
	actor, err := s.ts.loadActor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	return &MyExport{Filename: "my-agriconnect-data-" + s.now().In(phtZone).Format("2006-01-02") + ".zip", svc: s, actor: actor}, nil
}

// cell turns a stored value into text for a spreadsheet.
func cell(v interface{}) string {
	switch x := v.(type) {
	case nil:
		return ""
	case bson.DateTime:
		return x.Time().In(phtZone).Format("2006-01-02 15:04")
	case time.Time:
		return x.In(phtZone).Format("2006-01-02 15:04")
	case bson.ObjectID:
		return x.Hex()
	case bson.A:
		parts := make([]string, len(x))
		for i := range x {
			parts[i] = cell(x[i])
		}
		return strings.Join(parts, "; ")
	case bson.M, bson.D:
		// an attached farm file is listed by its name and kind, never by its private address
		if name, ok := lookup(bson.M{"v": x}, "v.name").(string); ok && lookup(bson.M{"v": x}, "v.url") != nil {
			return name + " (" + fmt.Sprint(lookup(bson.M{"v": x}, "v.kind")) + ")"
		}
		return fmt.Sprint(x)
	case []interface{}:
		return cell(bson.A(x))
	default:
		return fmt.Sprint(x)
	}
}

// lookup reads a (possibly dotted) field from a stored document.
func lookup(doc bson.M, path string) interface{} {
	var cur interface{} = doc
	for _, key := range strings.Split(path, ".") {
		switch m := cur.(type) {
		case bson.M:
			cur = m[key]
		case bson.D:
			var next interface{}
			for _, e := range m {
				if e.Key == key {
					next = e.Value
				}
			}
			cur = next
		default:
			return nil
		}
	}
	return cur
}

// Write streams the zip and records the export in the audit trail.
func (e *MyExport) Write(ctx context.Context, w io.Writer) (err error) {
	total := 0
	defer func() {
		entry := models.AuditEntry{Action: models.AuditMeExport, TargetType: "user", TargetID: e.actor.ID.Hex(), TargetLabel: e.actor.Email,
			Note: fmt.Sprintf("%d rows in %d files", total, len(mySources)), Municipality: e.actor.Municipality, Province: e.actor.Province, Region: e.actor.Region}
		if err != nil {
			entry.Outcome = models.AuditOutcomeFailed
		}
		e.svc.audit.Log(ctx, e.actor, entry)
	}()
	zw := zip.NewWriter(w)
	if fw, cerr := zw.Create("README.txt"); cerr != nil {
		return cerr
	} else if _, cerr = io.WriteString(fw, myExportReadme); cerr != nil {
		return cerr
	}
	me := e.actor.ID
	for _, src := range mySources {
		fw, cerr := zw.Create(src.file)
		if cerr != nil {
			return cerr
		}
		if _, cerr = io.WriteString(fw, "\xEF\xBB\xBF"); cerr != nil {
			return cerr
		}
		cw := csv.NewWriter(fw)
		cw.UseCRLF = true
		if cerr = cw.Write(src.cols); cerr != nil {
			return cerr
		}
		cerr = e.svc.repo.Records(ctx, src.coll, src.filter(me), myExportMaxRows, func(doc bson.M) error {
			total++
			out := make([]string, len(src.cols))
			for i, col := range src.cols {
				if owner, ok := src.ownerOnly[col]; ok {
					if id, _ := lookup(doc, owner).(bson.ObjectID); id != me {
						continue // the other side's address or note: not yours to take away
					}
				}
				if col == "assisted" { // yes or no, never which staff member
					out[i] = "no"
					if lookup(doc, "assisted_at") != nil {
						out[i] = "yes"
					}
					continue
				}
				out[i] = csvSafe(cell(lookup(doc, col)))
			}
			return cw.Write(out)
		})
		if cerr != nil {
			return cerr
		}
		cw.Flush()
		if cerr = cw.Error(); cerr != nil {
			return cerr
		}
	}
	return zw.Close()
}
