package service

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func ptr[T any](v T) *T { return &v }

func TestCoverAndOpenToChoices(t *testing.T) {
	e := newProfEnv(t)
	farmer := e.member("f@x.com", "Fay", models.RoleFarmer, e.tenantA)
	buyer := e.member("b@x.com", "Bea", models.RoleBuyer, e.tenantA)

	for _, cover := range []string{"/uploads/123_cover.png"} {
		if p, err := e.svc.Update(e.ctx, farmer.ID.Hex(), models.UpdatePublicProfileRequest{CoverURL: ptr(cover)}); err != nil || p.CoverURL != cover {
			t.Errorf("%s: %v %+v", cover, err, p)
		}
	}
	for _, bad := range []string{"https://evil.example/pixel.png", "http://x/uploads/a.png", "data:image/png;base64,AAAA", "/uploads/../secret", "/uploads/", "/uploads/a b.png", "javascript:alert(1)", "/uploads/" + strings.Repeat("a", 600)} {
		if _, err := e.svc.Update(e.ctx, farmer.ID.Hex(), models.UpdatePublicProfileRequest{CoverURL: ptr(bad)}); err == nil {
			t.Errorf("cover %q accepted", bad)
		}
	}
	// other storages: the prefix must end at a slash
	e.svc.SetImagePrefixes("/uploads/", "https://cdn.example")
	if _, err := e.svc.Update(e.ctx, farmer.ID.Hex(), models.UpdatePublicProfileRequest{CoverURL: ptr("https://cdn.example/a.png")}); err != nil {
		t.Errorf("own storage: %v", err)
	}
	if _, err := e.svc.Update(e.ctx, farmer.ID.Hex(), models.UpdatePublicProfileRequest{CoverURL: ptr("https://cdn.example.evil.com/a.png")}); err == nil {
		t.Error("a look-alike host was accepted")
	}
	// removing it
	if p, err := e.svc.Update(e.ctx, farmer.ID.Hex(), models.UpdatePublicProfileRequest{CoverURL: ptr("")}); err != nil || p.CoverURL != "" {
		t.Errorf("remove: %v %+v", err, p)
	}

	// chips depend on the role
	if p, err := e.svc.Update(e.ctx, farmer.ID.Hex(), models.UpdatePublicProfileRequest{OpenTo: &[]string{"selling_produce", "selling_produce", "buying_supplies"}}); err != nil || len(p.OpenTo) != 2 || len(p.OpenToChoices) != 2 {
		t.Errorf("farmer chips: %v %+v", err, p)
	}
	if _, err := e.svc.Update(e.ctx, farmer.ID.Hex(), models.UpdatePublicProfileRequest{OpenTo: &[]string{"buying_produce"}}); err == nil {
		t.Error("a farmer got a buyer chip")
	}
	if _, err := e.svc.Update(e.ctx, buyer.ID.Hex(), models.UpdatePublicProfileRequest{OpenTo: &[]string{"selling_produce"}}); err == nil {
		t.Error("a buyer got a farmer chip")
	}
	other, _ := e.view(buyer, farmer)
	if len(other.OpenTo) != 2 || other.OpenToChoices != nil {
		t.Errorf("what others see: %+v", other)
	}
}

func TestFollowing(t *testing.T) {
	e := newProfEnv(t)
	a := e.member("a@x.com", "Ann", models.RoleFarmer, e.tenantA)
	b := e.member("b@x.com", "Ben", models.RoleBuyer, e.tenantB)
	if _, err := e.svc.Follow(e.ctx, a.ID.Hex(), a.ID.Hex()); err == nil {
		t.Error("followed yourself")
	}
	p, err := e.svc.Follow(e.ctx, b.ID.Hex(), a.ID.Hex())
	if err != nil || !p.IsFollowing || p.Followers != 1 {
		t.Fatalf("follow: %v %+v", err, p)
	}
	if p, _ = e.svc.Follow(e.ctx, b.ID.Hex(), a.ID.Hex()); p.Followers != 1 { // twice is still one
		t.Errorf("followed twice: %d", p.Followers)
	}
	if me, _ := e.view(b, b); me.Following != 1 || me.IsFollowing {
		t.Errorf("my own counts: %+v", me)
	}
	if p, err = e.svc.Unfollow(e.ctx, b.ID.Hex(), a.ID.Hex()); err != nil || p.IsFollowing || p.Followers != 0 {
		t.Errorf("unfollow: %v %+v", err, p)
	}
	if _, err := e.svc.Unfollow(e.ctx, b.ID.Hex(), a.ID.Hex()); err != nil { // repeating is fine
		t.Errorf("unfollow again: %v", err)
	}
	// a profile you may not see cannot be followed
	e.setProfile(a, models.UserProfile{Visibility: models.ProfileVisibilityMunicipality})
	if _, err := e.svc.Follow(e.ctx, b.ID.Hex(), a.ID.Hex()); !errors.Is(err, ErrProfileNotFound) {
		t.Errorf("follow a hidden profile: %v", err)
	}
	// the Following filter keeps only followed people
	e.setProfile(a, models.UserProfile{})
	post := func(u *models.User, body string) {
		if _, err := e.comm.CreatePost(e.ctx, u.ID.Hex(), models.CreatePostRequest{Title: body, Body: body, Category: "general"}); err != nil {
			t.Fatal(err)
		}
	}
	c := e.member("c@x.com", "Cy", models.RoleSupplier, e.tenantA)
	post(a, "from ann")
	post(c, "from cy")
	if _, err := e.svc.Follow(e.ctx, b.ID.Hex(), a.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	got, err := e.comm.ListPostsFor(e.ctx, "", b.ID.Hex(), true, repository.Page{})
	if err != nil || len(got) != 1 || got[0].Body != "from ann" {
		t.Errorf("following feed: %v %+v", err, got)
	}
	if all, _ := e.comm.ListPostsFor(e.ctx, "", b.ID.Hex(), false, repository.Page{}); len(all) != 2 {
		t.Errorf("full feed: %d", len(all))
	}
	if _, err := e.comm.ListPostsFor(e.ctx, "", "", true, repository.Page{}); !errors.Is(err, ErrSignInToFilter) {
		t.Errorf("anonymous following: %v", err)
	}
}

func TestBlocking(t *testing.T) {
	e := newProfEnv(t)
	me := e.member("me@x.com", "Mia", models.RoleFarmer, e.tenantA)
	pest := e.member("pest@x.com", "Pete", models.RoleBuyer, e.tenantB)
	third := e.member("third@x.com", "Tia", models.RoleBuyer, e.tenantB)

	if err := e.svc.Block(e.ctx, me.ID.Hex(), me.ID.Hex()); err == nil {
		t.Error("blocked yourself")
	}
	for name, official := range map[string]*models.User{"staff": e.staffA, "Platform Admin": e.super, "tenant admin": e.adminOf(e.tenantA, "ta@x.com")} {
		if err := e.svc.Block(e.ctx, me.ID.Hex(), official.ID.Hex()); err == nil {
			t.Errorf("blocked %s", name)
		}
	}
	if _, err := e.svc.Follow(e.ctx, pest.ID.Hex(), me.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Follow(e.ctx, me.ID.Hex(), pest.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	post := func(u *models.User, body string) *models.Post {
		p, err := e.comm.CreatePost(e.ctx, u.ID.Hex(), models.CreatePostRequest{Title: body, Body: body, Category: "general"})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	mine, theirs := post(me, "mine"), post(pest, "pest post")
	post(third, "third post")
	if _, err := e.comm.CreateComment(e.ctx, pest.ID.Hex(), mine.ID.Hex(), models.CreateCommentRequest{Body: "rude comment"}); err != nil {
		t.Fatal(err)
	}
	_ = theirs

	if err := e.svc.Block(e.ctx, me.ID.Hex(), pest.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Block(e.ctx, me.ID.Hex(), pest.ID.Hex()); err != nil { // repeating is fine
		t.Fatal(err)
	}
	// the blocked person cannot open my profile or its posts; I can still open theirs, marked as blocked
	if _, err := e.view(pest, me); !errors.Is(err, ErrProfileNotFound) {
		t.Errorf("blocked person opened my profile: %v", err)
	}
	if _, err := e.svc.Posts(e.ctx, pest.ID.Hex(), me.ID.Hex(), "", 10); !errors.Is(err, ErrProfileNotFound) {
		t.Errorf("blocked person read my posts: %v", err)
	}
	if p, err := e.view(me, pest); err != nil || !p.IsBlocked || p.IsFollowing {
		t.Errorf("my view of the blocked person: %v %+v", err, p)
	}
	// follows in both directions are gone, and neither can follow the other
	if f, _ := e.view(third, me); f.Followers != 0 {
		t.Errorf("followers after block: %d", f.Followers)
	}
	if _, err := e.svc.Follow(e.ctx, me.ID.Hex(), pest.ID.Hex()); err == nil {
		t.Error("followed someone I blocked")
	}
	if _, err := e.svc.Follow(e.ctx, pest.ID.Hex(), me.ID.Hex()); !errors.Is(err, ErrProfileNotFound) {
		t.Errorf("blocked person followed me: %v", err)
	}
	// feed and comments, for both sides
	for _, viewer := range []*models.User{me, pest} {
		posts, _ := e.comm.ListPostsFor(e.ctx, "", viewer.ID.Hex(), false, repository.Page{})
		for _, p := range posts {
			if (viewer == me && p.Body == "pest post") || (viewer == pest && p.Body == "mine") {
				t.Errorf("%s still sees %q", viewer.FirstName, p.Body)
			}
		}
		if len(posts) != 2 {
			t.Errorf("%s sees %d posts, want 2", viewer.FirstName, len(posts))
		}
	}
	if cs, _ := e.comm.ListCommentsByPostFor(e.ctx, mine.ID.Hex(), me.ID.Hex()); len(cs) != 0 {
		t.Errorf("I still see the blocked person's comment: %d", len(cs))
	}
	if cs, _ := e.comm.ListCommentsByPostFor(e.ctx, mine.ID.Hex(), third.ID.Hex()); len(cs) != 1 {
		t.Errorf("others still see it: %d", len(cs))
	}
	if cs, _ := e.comm.ListCommentsByPostFor(e.ctx, mine.ID.Hex(), ""); len(cs) != 1 {
		t.Errorf("anonymous viewers see it: %d", len(cs))
	}
	// messages, both ways, new and existing conversations
	if _, err := e.chat.FindOrCreateConversation(e.ctx, pest.ID.Hex(), me.ID.Hex(), nil, "hi"); !errors.Is(err, ErrBlockedChat) {
		t.Errorf("blocked person started a chat: %v", err)
	}
	if _, err := e.chat.FindOrCreateConversation(e.ctx, me.ID.Hex(), pest.ID.Hex(), nil, "hi"); !errors.Is(err, ErrBlockedChat) {
		t.Errorf("I started a chat with someone I blocked: %v", err)
	}
	// the list, then unblock
	if list, err := e.svc.Blocked(e.ctx, me.ID.Hex()); err != nil || len(list) != 1 || list[0].ID != pest.ID.Hex() {
		t.Errorf("blocked list: %v %+v", err, list)
	}
	if list, _ := e.svc.Blocked(e.ctx, pest.ID.Hex()); len(list) != 0 {
		t.Error("the blocked person sees who blocked them")
	}
	if err := e.svc.Unblock(e.ctx, me.ID.Hex(), pest.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.view(pest, me); err != nil {
		t.Errorf("after unblocking: %v", err)
	}
	if _, err := e.chat.FindOrCreateConversation(e.ctx, pest.ID.Hex(), me.ID.Hex(), nil, "hi"); err != nil {
		t.Errorf("chat after unblocking: %v", err)
	}
}

func TestOffersShowOnlyWhatIsForSale(t *testing.T) {
	e := newProfEnv(t)
	farmer := e.member("f@x.com", "Fay", models.RoleFarmer, e.tenantA)
	supplier := e.member("s@x.com", "Sam", models.RoleSupplier, e.tenantA)
	buyer := e.member("b@x.com", "Bea", models.RoleBuyer, e.tenantB)
	if err := e.users.Update(e.ctx, farmer.ID, bson.M{"phone": "09170000000"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, l := range []models.ProduceListing{
		{FarmerID: farmer.ID, FarmerPhone: "09170000000", CropName: "Corn", Category: "grains", Quantity: 50, Unit: "kg", PricePerUnit: 30, Status: models.ListingAvailable, Photos: []string{"/uploads/c.png"}, CreatedAt: now},
		{FarmerID: farmer.ID, CropName: "Sold rice", Quantity: 10, Unit: "kg", PricePerUnit: 40, Status: models.ListingSold, CreatedAt: now},
	} {
		if _, err := e.db.Collection("produce_listings").InsertOne(e.ctx, l); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []models.SupplyProduct{
		{SupplierID: supplier.ID, Name: "Seeds", Category: "seeds", Price: 100, StockQuantity: 5, Unit: "bag", CreatedAt: now},
		{SupplierID: supplier.ID, Name: "Empty", Category: "seeds", Price: 1, StockQuantity: 0, Unit: "bag", CreatedAt: now},
	} {
		if _, err := e.db.Collection("supply_products").InsertOne(e.ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	crops, err := e.svc.Offers(e.ctx, buyer.ID.Hex(), farmer.ID.Hex())
	if err != nil || len(crops) != 1 || crops[0].Name != "Corn" || crops[0].Kind != "crop" || crops[0].Image != "/uploads/c.png" {
		t.Fatalf("crops: %v %+v", err, crops)
	}
	if b, _ := jsonOf(crops); strings.Contains(b, "09170000000") || strings.Contains(strings.ToLower(b), "phone") {
		t.Errorf("an offer carries the seller's phone: %s", b)
	}
	if prods, err := e.svc.Offers(e.ctx, buyer.ID.Hex(), supplier.ID.Hex()); err != nil || len(prods) != 1 || prods[0].Name != "Seeds" || prods[0].Kind != "product" {
		t.Errorf("products: %v %+v", err, prods)
	}
	if none, err := e.svc.Offers(e.ctx, farmer.ID.Hex(), buyer.ID.Hex()); err != nil || len(none) != 0 {
		t.Errorf("a buyer has nothing for sale: %v %+v", err, none)
	}
	e.setProfile(farmer, models.UserProfile{Visibility: models.ProfileVisibilityMunicipality})
	if _, err := e.svc.Offers(e.ctx, buyer.ID.Hex(), farmer.ID.Hex()); !errors.Is(err, ErrProfileNotFound) {
		t.Errorf("a hidden profile's offers: %v", err)
	}
}

func TestPeopleSearchIsNarrow(t *testing.T) {
	e := newProfEnv(t)
	me := e.member("me@x.com", "Zed", models.RoleBuyer, e.tenantA)
	same := e.member("s1@x.com", "Maria", models.RoleFarmer, e.tenantA)
	other := e.member("s2@x.com", "Marta", models.RoleFarmer, e.tenantB)
	hidden := e.member("s3@x.com", "Marco", models.RoleFarmer, e.tenantB)
	e.setProfile(hidden, models.UserProfile{Visibility: models.ProfileVisibilityMunicipality})
	blocked := e.member("s4@x.com", "Marvin", models.RoleFarmer, e.tenantB)
	pending := e.mk("s5@x.com", "Marlon", models.RoleFarmer, models.StatusPending, region, province, "Malaybalay")
	if err := e.users.Update(e.ctx, e.staffA.ID, bson.M{"first_name": "Marcus"}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Block(e.ctx, me.ID.Hex(), blocked.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	_ = pending

	for _, short := range []string{"", "ma", "  m "} {
		if _, err := e.svc.Search(e.ctx, me.ID.Hex(), short); err == nil {
			t.Errorf("%q accepted", short)
		}
	}
	got, err := e.svc.Search(e.ctx, me.ID.Hex(), "mar")
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, r := range got {
		names = append(names, r.Name[:5])
	}
	if len(got) != 2 {
		t.Fatalf("results %v: want only Maria and Marta (not Marco: limited to his town, Marvin: blocked, Marlon: pending, Marcus: staff)", names)
	}
	_ = same
	_ = other
	// regular-expression characters are plain text, and you do not find yourself
	if all, _ := e.svc.Search(e.ctx, me.ID.Hex(), ".*."); len(all) != 0 {
		t.Errorf("a pattern matched %d people", len(all))
	}
	if self, _ := e.svc.Search(e.ctx, me.ID.Hex(), "zed"); len(self) != 0 {
		t.Error("found myself")
	}
	// at most ten results
	for i := 0; i < 15; i++ {
		e.member("bulk"+string(rune('a'+i))+"@x.com", "Bulky"+string(rune('a'+i)), models.RoleFarmer, e.tenantA)
	}
	if many, _ := e.svc.Search(e.ctx, me.ID.Hex(), "bulk"); len(many) != 10 {
		t.Errorf("results capped at %d, want 10", len(many))
	}
}

func TestReports(t *testing.T) {
	e := newProfEnv(t)
	me := e.member("me@x.com", "Mia", models.RoleFarmer, e.tenantA)
	pest := e.member("pest@x.com", "Pete", models.RoleBuyer, e.tenantB)
	admin := e.adminOf(e.tenantA, "ta@x.com")

	bad := []models.CreateReportRequest{
		{TargetID: me.ID.Hex(), Reason: "spam"}, {TargetID: pest.ID.Hex(), Reason: "because"}, {TargetID: "nope", Reason: "spam"}, {TargetID: bson.NewObjectID().Hex(), Reason: "spam"},
	}
	for _, req := range bad {
		if err := e.svc.Report(e.ctx, me.ID.Hex(), req); err == nil {
			t.Errorf("report %+v accepted", req)
		}
	}
	if err := e.svc.Report(e.ctx, me.ID.Hex(), models.CreateReportRequest{TargetID: pest.ID.Hex(), Reason: "harassment", Note: "rude\x00 messages " + strings.Repeat("x", 500)}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Report(e.ctx, me.ID.Hex(), models.CreateReportRequest{TargetID: pest.ID.Hex(), Reason: "spam"}); err != nil { // a second one while open: same report
		t.Fatal(err)
	}
	// only the Platform Admin reads reports
	for name, u := range map[string]*models.User{"member": me, "staff": e.staffA, "tenant admin": admin} {
		if _, err := e.svc.Reports(e.ctx, u.ID.Hex(), ""); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s listed reports: %v", name, err)
		}
		if _, err := e.svc.ResolveReport(e.ctx, u.ID.Hex(), bson.NewObjectID().Hex(), models.ResolveReportRequest{}); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s resolved a report: %v", name, err)
		}
	}
	list, err := e.svc.Reports(e.ctx, e.super.ID.Hex(), "open")
	if err != nil || len(list) != 1 || list[0].Reason != "harassment" || list[0].TargetName == "" || strings.ContainsAny(list[0].Note, "\x00") || len([]rune(list[0].Note)) > 300 {
		t.Fatalf("open reports: %v %+v", err, list)
	}
	if _, err := e.svc.Reports(e.ctx, e.super.ID.Hex(), "weird"); err == nil {
		t.Error("an unknown status was accepted")
	}
	if n, _ := e.svc.OpenReports(e.ctx); n != 1 {
		t.Errorf("open count: %d", n)
	}
	// resolving: once, with the audit trail
	rep, err := e.svc.ResolveReport(e.ctx, e.super.ID.Hex(), list[0].ID.Hex(), models.ResolveReportRequest{Note: "warned the member"})
	if err != nil || rep.Status != models.ReportResolved || rep.ResolutionNote != "warned the member" || rep.ResolvedAt == nil {
		t.Fatalf("resolve: %v %+v", err, rep)
	}
	if _, err := e.svc.ResolveReport(e.ctx, e.super.ID.Hex(), list[0].ID.Hex(), models.ResolveReportRequest{}); err == nil {
		t.Error("a report was resolved twice")
	}
	entries := e.list(e.super, models.AuditQuery{Action: models.AuditReportResolve})
	if len(entries) != 1 || entries[0].TargetLabel != rep.TargetName || !strings.Contains(entries[0].Note, "harassment") || entries[0].ActorID != e.super.ID || entries[0].Outcome != models.AuditOutcomeSuccess {
		t.Errorf("audit: %+v", entries)
	}
	if n, _ := e.svc.OpenReports(e.ctx); n != 0 {
		t.Errorf("open count after resolving: %d", n)
	}
	// at most five a day
	for i := 0; i < 8; i++ {
		target := e.member("rep"+string(rune('a'+i))+"@x.com", "Target"+string(rune('a'+i)), models.RoleBuyer, e.tenantB)
		err := e.svc.Report(e.ctx, me.ID.Hex(), models.CreateReportRequest{TargetID: target.ID.Hex(), Reason: "other"})
		if (i < 4 && err != nil) || (i >= 4 && err == nil) { // one was already filed above, so four more fit
			t.Errorf("report %d: %v", i, err)
		}
	}
}

// A member's current name and photo show on old posts; the job title stays as it was.
func TestPostsShowTheAuthorsCurrentNameAndPhoto(t *testing.T) {
	e := newProfEnv(t)
	author := e.member("a@x.com", "Old", models.RoleFarmer, e.tenantA)
	viewer := e.member("v@x.com", "Vera", models.RoleBuyer, e.tenantB)
	post, err := e.comm.CreatePost(e.ctx, author.ID.Hex(), models.CreatePostRequest{Title: "t", Body: "hello", Category: "general"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.users.Update(e.ctx, author.ID, bson.M{"first_name": "New", "photo_url": "/uploads/new.png"}); err != nil {
		t.Fatal(err)
	}
	feed, _ := e.comm.ListPostsFor(e.ctx, "", viewer.ID.Hex(), false, repository.Page{})
	if len(feed) != 1 || !strings.HasPrefix(feed[0].AuthorName, "New") || feed[0].AuthorPhotoUrl != "/uploads/new.png" {
		t.Errorf("feed: %+v", feed)
	}
	one, _ := e.comm.GetPostByID(e.ctx, post.ID.Hex(), viewer.ID.Hex())
	if !strings.HasPrefix(one.AuthorName, "New") {
		t.Errorf("single post: %s", one.AuthorName)
	}
	if _, err := e.comm.CreateComment(e.ctx, author.ID.Hex(), post.ID.Hex(), models.CreateCommentRequest{Body: "me again"}); err != nil {
		t.Fatal(err)
	}
	if cs, _ := e.comm.ListCommentsByPostFor(e.ctx, post.ID.Hex(), viewer.ID.Hex()); len(cs) != 1 || !strings.HasPrefix(cs[0].AuthorName, "New") {
		t.Errorf("comments: %+v", cs)
	}
}

func jsonOf(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}

func TestOverviewCountsOpenReports(t *testing.T) {
	e := newProfEnv(t)
	me := e.member("me@x.com", "Mia", models.RoleFarmer, e.tenantA)
	pest := e.member("pest@x.com", "Pete", models.RoleBuyer, e.tenantB)
	o := newOverviewSvc(e.auditEnv)
	o.SetReports(e.svc.OpenReports)
	if err := e.svc.Report(e.ctx, me.ID.Hex(), models.CreateReportRequest{TargetID: pest.ID.Hex(), Reason: "spam"}); err != nil {
		t.Fatal(err)
	}
	got, err := o.Overview(e.ctx, e.super.ID.Hex())
	if err != nil || got.Queues.OpenReports != 1 {
		t.Errorf("overview: %v %+v", err, got.Queues)
	}
}
