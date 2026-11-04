package service

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/psgc"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/testdb"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type auditEnv struct {
	t     *testing.T
	ctx   context.Context
	db    *mongo.Database
	users *repository.UserRepository
	audit *AuditService
	admin *AdminService
	prog  *ProgramService
	price *PriceService
	crops *CropService
	auth  *AuthService
	usrs  *UserService
	tsvc  *TenantService
	inv   *InviteService
	chat  *ChatService

	tenants          *repository.TenantRepository
	tenantA, tenantB *models.Tenant

	mfaSecrets                               map[string]string // TOTP secrets of accounts enrolled by mfaLogin
	super, staffA, staffA2, staffB, noRegion *models.User
	farmerA, farmerB                         *models.User
}

const region, province = "Region X", "Bukidnon"

func newAuditEnv(t *testing.T) *auditEnv {
	t.Helper()
	db := testdb.New(t)
	e := &auditEnv{t: t, db: db}
	e.ctx = models.WithAuditMeta(context.Background(), models.AuditMeta{IP: "203.0.113.9", UserAgent: "test-agent", RequestID: "req-1"})
	e.users = repository.NewUserRepository(db.Collection("users"))
	e.tenants = repository.NewTenantRepository(db)
	e.audit = NewAuditService(repository.NewAuditRepository(db, 0), e.users)
	e.audit.SetTenantRepo(e.tenants)
	e.admin = NewAdminService(e.users, e.audit)
	e.prog = NewProgramService(repository.NewProgramRepository(db), e.users, repository.NewNotificationRepository(db), e.audit)
	priceRepo, cropRepo := repository.NewPriceRepository(db), repository.NewCropRepository(db)
	e.price = NewPriceService(priceRepo, e.users, cropRepo, e.audit)
	e.crops = NewCropService(cropRepo, priceRepo, repository.NewCropRequestRepository(db), e.users, e.tenants, repository.NewNotificationRepository(db), e.audit)
	tokens := repository.NewResetTokenRepository(db)
	e.auth = NewAuthService(e.users, tokens, nil, "test-secret-test-secret-test-secret", 10*time.Minute, "http://x", e.audit)
	e.auth.SetMFA(testRing(t))
	e.prog.SetRing(testRing(t))
	e.auth.SetSessions(repository.NewSessionRepository(db), 10*time.Minute)
	e.auth.SetTenantRepo(e.tenants)
	e.usrs = NewUserService(e.users, nil, e.audit)
	e.usrs.SetTenantRepo(e.tenants)
	e.usrs.SetSessions(e.auth)
	e.admin.SetSessionRevoker(e.auth)
	e.admin.SetTenantRepo(e.tenants)

	e.inv = NewInviteService(tokens, nil, "http://staff.test", "http://member.test")
	e.tsvc = NewTenantService(e.tenants, e.users, e.inv, e.audit)
	e.tsvc.SetSessionRevoker(e.auth)
	e.chat = NewChatService(repository.NewChatRepository(db), e.users, repository.NewNotificationRepository(db))

	e.tenantA = e.mkTenant("Malaybalay City", "Malaybalay")
	e.tenantB = e.mkTenant("Valencia City", "Valencia")

	e.super = e.mk("super@x.com", "Sue", models.RoleSuperAdmin, models.StatusApproved, "Central Office", "", "")
	full := models.PermissionPresets["full"]
	e.staffA = e.place(e.mk("sa@x.com", "Alice", models.RoleLGUStaff, models.StatusApproved, region, province, "Malaybalay"), e.tenantA, full)
	e.staffA2 = e.place(e.mk("sa2@x.com", "Adam", models.RoleLGUStaff, models.StatusApproved, region, province, "Malaybalay"), e.tenantA, full)
	e.staffB = e.place(e.mk("sb@x.com", "Bob", models.RoleLGUStaff, models.StatusApproved, region, province, "Valencia"), e.tenantB, full)
	e.noRegion = e.mk("sn@x.com", "Nora", models.RoleLGUStaff, models.StatusApproved, "", "", "") // staff without a tenant
	_ = e.users.Update(e.ctx, e.noRegion.ID, bson.M{"permissions": full})
	e.noRegion, _ = e.users.FindByID(e.ctx, e.noRegion.ID)
	e.farmerA = e.place(e.mk("fa@x.com", "Fay", models.RoleFarmer, models.StatusPending, region, province, "Malaybalay"), e.tenantA, nil)
	e.farmerB = e.place(e.mk("fb@x.com", "Ben", models.RoleFarmer, models.StatusPending, region, province, "Valencia"), e.tenantB, nil)
	return e
}

// mkCrop adds an active catalog crop (via the Platform Admin) with default units kg and sack.
func (e *auditEnv) mkCrop(name string, local ...string) *models.Crop {
	e.t.Helper()
	units := []string{"kg", "sack"}
	c, err := e.crops.CreateCrop(e.ctx, e.super.ID.Hex(), models.CropInput{Name: &name, LocalNames: &local, Units: &units})
	if err != nil {
		e.t.Fatal(err)
	}
	return c
}

func (e *auditEnv) mkTenant(name, muni string) *models.Tenant {
	e.t.Helper()
	now := time.Now()
	tn := &models.Tenant{Name: name, Type: models.TenantMunicipality, Region: region, Province: province, Municipality: muni, Status: models.TenantActive, SeatLimit: 5, ActivatedAt: &now, PlaceCodes: codesOf(psgc.MustDefault().Match(region, province, muni, "").Location)}
	if err := e.tenants.Create(e.ctx, tn); err != nil {
		e.t.Fatal(err)
	}
	return tn
}

// place attaches u to tenant t (with staff permissions) and returns the stored user.
func (e *auditEnv) place(u *models.User, t *models.Tenant, perms []string) *models.User {
	e.t.Helper()
	set := bson.M{"tenant_id": t.ID}
	if perms != nil {
		set["permissions"] = perms
	}
	if err := e.users.Update(e.ctx, u.ID, set); err != nil {
		e.t.Fatal(err)
	}
	got, err := e.users.FindByID(e.ctx, u.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return got
}

var (
	hashOnce sync.Once
	hashVal  string
)

// testPasswordHash is the bcrypt hash of "password1", computed once per test process (hashing it for every user made each fixture slow).
func testPasswordHash() string {
	hashOnce.Do(func() { hashVal, _ = HashPassword("password1") })
	return hashVal
}

func (e *auditEnv) mk(email, first string, role models.Role, status, reg, prov, muni string) *models.User {
	e.t.Helper()
	hash := testPasswordHash()
	u := &models.User{Email: email, Password: hash, FirstName: first, LastName: "T", Role: role, Status: status, Region: reg, Province: prov, Municipality: muni, PlaceCodes: codesOf(psgc.MustDefault().Match(reg, prov, muni, "").Location)}
	if err := e.users.Create(e.ctx, u); err != nil {
		e.t.Fatal(err)
	}
	got, err := e.users.FindByEmail(e.ctx, email)
	if err != nil {
		e.t.Fatal(err)
	}
	return got
}

// list returns every entry visible to u (all pages).
func (e *auditEnv) list(u *models.User, q models.AuditQuery) []models.AuditEntry {
	e.t.Helper()
	q.Limit = 100
	page, err := e.audit.List(e.ctx, u.ID.Hex(), q)
	if err != nil {
		e.t.Fatalf("list as %s: %v", u.Email, err)
	}
	// Reading the trail writes an "audit.view" entry of its own; the tests here count what happened BEFORE the reading.
	out := make([]models.AuditEntry, 0, len(page.Items))
	for _, it := range page.Items {
		if it.Action != models.AuditView {
			out = append(out, it)
		}
	}
	return out
}

func (e *auditEnv) count(action string, outcome string) int {
	n, err := e.db.Collection("audit_logs").CountDocuments(e.ctx, bson.M{"action": action, "outcome": outcome})
	if err != nil {
		e.t.Fatal(err)
	}
	return int(n)
}

func (e *auditEnv) total() int {
	n, _ := e.db.Collection("audit_logs").CountDocuments(e.ctx, bson.M{})
	return int(n)
}

func TestLogFillsMetaAndTruncates(t *testing.T) {
	e := newAuditEnv(t)
	e.audit.Log(e.ctx, e.staffA, models.AuditEntry{Action: models.AuditProgramCreate, Note: strings.Repeat("x", 900), TargetLabel: strings.Repeat("é", 400), Region: region})

	got := e.list(e.super, models.AuditQuery{})
	if len(got) != 1 {
		t.Fatalf("entries = %d", len(got))
	}
	en := got[0]
	if en.IP != "203.0.113.9" || en.UserAgent != "test-agent" || en.RequestID != "req-1" {
		t.Errorf("meta not recorded: %+v", en)
	}
	if len(en.Note) != 500 || len([]rune(en.TargetLabel)) != 200 {
		t.Errorf("not truncated: note=%d label=%d", len(en.Note), len([]rune(en.TargetLabel)))
	}
	if en.ActorName != "Alice T" || en.ActorRole != "lgu_staff" || en.Outcome != models.AuditOutcomeSuccess || en.Timestamp.IsZero() {
		t.Errorf("actor/outcome/timestamp wrong: %+v", en)
	}
}

func TestLogIsNilSafe(t *testing.T) {
	var s *AuditService
	s.Log(context.Background(), nil, models.AuditEntry{Action: "x"}) // must not panic
	(&AuditService{}).Log(context.Background(), nil, models.AuditEntry{Action: "x"})
}

func TestUserStatusChangesAreAuditedAndJurisdictionEnforced(t *testing.T) {
	e := newAuditEnv(t)

	// Approve in own municipality.
	if err := e.admin.ApproveUser(e.ctx, e.staffA.ID.Hex(), e.farmerA.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	if e.count(models.AuditUserApprove, models.AuditOutcomeSuccess) != 1 {
		t.Fatal("approve not logged exactly once")
	}
	en := e.list(e.staffA, models.AuditQuery{})[0]
	if en.TargetID != e.farmerA.ID.Hex() || en.Municipality != "Malaybalay" || en.Changes["status"] != [2]string{"pending", "approved"} || en.ActorID != e.staffA.ID {
		t.Errorf("approve entry wrong: %+v", en)
	}

	// Other municipality in the same region: refused (403-mapped message), logged as denied, target unchanged.
	err := e.admin.ApproveUser(e.ctx, e.staffA.ID.Hex(), e.farmerB.ID.Hex())
	if err == nil || !isRefusal(err) {
		t.Fatalf("cross-municipality approve error = %v", err)
	}
	if e.count(models.AuditUserApprove, models.AuditOutcomeDenied) != 1 {
		t.Error("denied attempt not logged")
	}
	if u, _ := e.users.FindByID(e.ctx, e.farmerB.ID); u.Status != models.StatusPending {
		t.Errorf("farmerB status = %s, want pending", u.Status)
	}

	// Staff cannot touch staff/admin accounts: denied and logged.
	if err := e.admin.SuspendUser(e.ctx, e.staffA.ID.Hex(), e.staffA2.ID.Hex()); err == nil {
		t.Fatal("staff suspended staff")
	}
	if e.count(models.AuditUserSuspend, models.AuditOutcomeDenied) != 1 {
		t.Error("staff-on-staff denial not logged")
	}

	// A state-machine rejection (approve an already-approved account) is NOT a denial and logs nothing new.
	before := e.total()
	if err := e.admin.ApproveUser(e.ctx, e.staffA.ID.Hex(), e.farmerA.ID.Hex()); err == nil {
		t.Fatal("re-approve should fail")
	}
	if e.total() != before {
		t.Error("state-machine rejection must not create an entry")
	}

	// Suspend, unsuspend, reject map to distinct actions.
	if err := e.admin.SuspendUser(e.ctx, e.staffA.ID.Hex(), e.farmerA.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	if err := e.admin.UnsuspendUser(e.ctx, e.staffA.ID.Hex(), e.farmerA.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	if err := e.admin.RejectUser(e.ctx, e.super.ID.Hex(), e.farmerB.ID.Hex(), "not a farmer of this town"); err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{models.AuditUserSuspend, models.AuditUserUnsuspend, models.AuditUserReject} {
		if e.count(a, models.AuditOutcomeSuccess) != 1 {
			t.Errorf("%s not logged exactly once", a)
		}
	}

	// Super Admin acting on a Super Admin is denied and logged.
	if err := e.admin.SuspendUser(e.ctx, e.super.ID.Hex(), e.super.ID.Hex()); err == nil {
		t.Fatal("super admin suspended super admin")
	}
}

func TestAuditVisibility(t *testing.T) {
	e := newAuditEnv(t)
	_ = e.admin.ApproveUser(e.ctx, e.staffA.ID.Hex(), e.farmerA.ID.Hex())
	_ = e.admin.ApproveUser(e.ctx, e.staffB.ID.Hex(), e.farmerB.ID.Hex())

	if n := len(e.list(e.staffA, models.AuditQuery{})); n != 1 {
		t.Errorf("staffA sees %d entries, want 1", n)
	}
	// Colleague in the same municipality sees the same entry (D1).
	if got := e.list(e.staffA2, models.AuditQuery{}); len(got) != 1 || got[0].Municipality != "Malaybalay" {
		t.Errorf("staffA2 sees %+v", got)
	}
	// Staff cannot widen the scope with the municipality parameter.
	if got := e.list(e.staffA, models.AuditQuery{Municipality: "Valencia"}); len(got) != 1 || got[0].Municipality != "Malaybalay" {
		t.Errorf("staffA with municipality=Valencia sees %+v", got)
	}
	if n := len(e.list(e.super, models.AuditQuery{})); n != 2 {
		t.Errorf("super sees %d, want 2", n)
	}
	if got := e.list(e.super, models.AuditQuery{Municipality: "valencia"}); len(got) != 1 || got[0].Municipality != "Valencia" {
		t.Errorf("super municipality filter: %+v", got)
	}
	// Staff without a tenant: fail closed.
	if n := len(e.list(e.noRegion, models.AuditQuery{})); n != 0 {
		t.Errorf("staff without region sees %d", n)
	}
	// Other roles are forbidden.
	if _, err := e.audit.List(e.ctx, e.farmerA.ID.Hex(), models.AuditQuery{}); err != ErrAuditForbidden {
		t.Errorf("farmer error = %v", err)
	}
	if _, err := e.audit.List(e.ctx, "not-an-id", models.AuditQuery{}); err == nil {
		t.Error("bad requester ID accepted")
	}
}

func TestAuditPaginationAndFilters(t *testing.T) {
	e := newAuditEnv(t)
	// Many rapid inserts: several share a millisecond, exercising the (ts, _id) tiebreak.
	for i := 0; i < 11; i++ {
		action := models.AuditProgramCreate
		label := "Rice program"
		if i%2 == 0 {
			action, label = models.AuditPriceRecord, "Corn price"
		}
		e.audit.Log(e.ctx, e.staffA, models.AuditEntry{Action: action, TargetLabel: label, Region: region, Province: province, Municipality: "Malaybalay"})
	}

	seen := map[bson.ObjectID]bool{}
	var prev time.Time
	cursor := ""
	for pages := 0; pages < 10; pages++ {
		page, err := e.audit.List(e.ctx, e.staffA.ID.Hex(), models.AuditQuery{Limit: 4, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range page.Items {
			if seen[it.ID] {
				t.Fatalf("entry %s returned twice", it.ID.Hex())
			}
			seen[it.ID] = true
			if !prev.IsZero() && it.Timestamp.After(prev) {
				t.Fatal("not newest-first")
			}
			prev = it.Timestamp
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	if len(seen) != 11 {
		t.Fatalf("paged through %d entries, want 11", len(seen))
	}

	// Search + cursor together (both are $or conditions internally).
	cursor, total := "", 0
	for pages := 0; pages < 10; pages++ {
		page, err := e.audit.List(e.ctx, e.staffA.ID.Hex(), models.AuditQuery{Q: "corn", Limit: 2, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		total += len(page.Items)
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	if total != 6 {
		t.Errorf("q=corn across pages = %d, want 6", total)
	}

	if n := len(e.list(e.staffA, models.AuditQuery{Action: "price.*"})); n != 6 {
		t.Errorf("price.* = %d, want 6", n)
	}
	if n := len(e.list(e.staffA, models.AuditQuery{Action: models.AuditProgramCreate})); n != 5 {
		t.Errorf("program.create = %d, want 5", n)
	}
	if n := len(e.list(e.staffA, models.AuditQuery{ActorID: e.staffA.ID.Hex()})); n != 11 {
		t.Errorf("actor filter = %d", n)
	}
	if n := len(e.list(e.staffA, models.AuditQuery{ActorID: e.staffA2.ID.Hex()})); n != 0 {
		t.Errorf("other actor = %d", n)
	}
	// Regex metacharacters in q are literal, not patterns.
	if n := len(e.list(e.staffA, models.AuditQuery{Q: ".*"})); n != 0 {
		t.Errorf("q=.* matched %d", n)
	}

	today := time.Now().In(phtZone).Format("2006-01-02")
	yesterday := time.Now().In(phtZone).AddDate(0, 0, -1).Format("2006-01-02")
	if n := len(e.list(e.staffA, models.AuditQuery{From: today, To: today})); n != 11 {
		t.Errorf("today..today = %d, want 11 (to is inclusive)", n)
	}
	if n := len(e.list(e.staffA, models.AuditQuery{To: yesterday})); n != 0 {
		t.Errorf("to=yesterday = %d, want 0", n)
	}

	for name, q := range map[string]models.AuditQuery{
		"bad action":  {Action: "user.*;drop"},
		"bad actor":   {ActorID: "zzz"},
		"bad outcome": {Outcome: "maybe"},
		"bad from":    {From: "10/26/2026"},
		"bad to":      {To: "tomorrow"},
		"bad cursor":  {Cursor: "!!!"},
	} {
		if _, err := e.audit.List(e.ctx, e.staffA.ID.Hex(), q); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestProgramAudit(t *testing.T) {
	e := newAuditEnv(t)
	req := models.CreateProgramRequest{Title: "Seed Subsidy", Description: "d", Deadline: "2030-01-01"}

	progA, err := e.prog.CreateProgram(e.ctx, e.staffA.ID.Hex(), req)
	if err != nil {
		t.Fatal(err)
	}
	if e.count(models.AuditProgramCreate, models.AuditOutcomeSuccess) != 1 {
		t.Fatal("program.create not logged")
	}
	if got := e.list(e.staffA, models.AuditQuery{Action: models.AuditProgramCreate}); len(got) != 1 || got[0].Municipality != "Malaybalay" || got[0].TargetLabel != "Seed Subsidy" {
		t.Errorf("create entry: %+v", got)
	}

	// Own program: allowed and logged with before/after.
	if err := e.prog.UpdateProgramStatus(e.ctx, e.staffA2.ID.Hex(), progA.ID.Hex(), models.ProgramStatusClosed); err != nil {
		t.Fatal(err)
	}
	st := e.list(e.staffA, models.AuditQuery{Action: models.AuditProgramStatus})
	if len(st) != 1 || st[0].Changes["status"] != [2]string{"open", "closed"} {
		t.Errorf("status entry: %+v", st)
	}

	// Staff of another municipality: refused, denied entry, status unchanged.
	err = e.prog.UpdateProgramStatus(e.ctx, e.staffB.ID.Hex(), progA.ID.Hex(), models.ProgramStatusOpen)
	if err == nil || !isRefusal(err) {
		t.Fatalf("cross-municipality status change error = %v", err)
	}
	if p, _ := e.prog.GetProgramByID(e.ctx, progA.ID.Hex()); p.Status != models.ProgramStatusClosed {
		t.Errorf("status changed to %s despite denial", p.Status)
	}
	if e.count(models.AuditProgramStatus, models.AuditOutcomeDenied) != 1 {
		t.Error("denied status change not logged")
	}
	// Invalid status value is rejected before any write.
	if err := e.prog.UpdateProgramStatus(e.ctx, e.staffA.ID.Hex(), progA.ID.Hex(), "weird"); err == nil {
		t.Error("invalid status accepted")
	}
	// Super Admin may change any program.
	if err := e.prog.UpdateProgramStatus(e.ctx, e.super.ID.Hex(), progA.ID.Hex(), models.ProgramStatusOpen); err != nil {
		t.Errorf("super admin refused: %v", err)
	}

	// Application review.
	_ = e.admin.ApproveUser(e.ctx, e.staffA.ID.Hex(), e.farmerA.ID.Hex())
	app, err := e.prog.SubmitApplication(e.ctx, e.farmerA.ID.Hex(), progA.ID.Hex(), models.SubmitApplicationRequest{FarmSizeHectares: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.prog.ReviewApplication(e.ctx, e.staffA.ID.Hex(), app.ID.Hex(), models.UpdateApplicationStatusRequest{Status: models.ApplicationStatusApproved, Remarks: "ok"}); err != nil {
		t.Fatal(err)
	}
	rv := e.list(e.staffA, models.AuditQuery{Action: models.AuditApplicationRev})
	if len(rv) != 1 || rv[0].Changes["status"] != [2]string{"submitted", "approved"} || rv[0].Note != "ok" || rv[0].Municipality != "Malaybalay" {
		t.Errorf("review entry: %+v", rv)
	}
	if n := len(e.list(e.staffB, models.AuditQuery{Action: models.AuditApplicationRev})); n != 0 {
		t.Errorf("other municipality sees review: %d", n)
	}

	// A region-wide program (no municipality, created by Super Admin): the review must still show up
	// for the staff member who did it, because it is filed under the applicant's jurisdiction.
	wide, err := e.prog.CreateProgram(e.ctx, e.super.ID.Hex(), models.CreateProgramRequest{Title: "Region-wide", Description: "d", Deadline: "2030-01-01", Region: region})
	if err != nil {
		t.Fatal(err)
	}
	if wide.Municipality != "" {
		t.Fatalf("expected a region-wide program, got municipality %q", wide.Municipality)
	}
	wideApp, err := e.prog.SubmitApplication(e.ctx, e.farmerA.ID.Hex(), wide.ID.Hex(), models.SubmitApplicationRequest{FarmSizeHectares: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.prog.ReviewApplication(e.ctx, e.staffA.ID.Hex(), wideApp.ID.Hex(), models.UpdateApplicationStatusRequest{Status: models.ApplicationStatusRejected}); err != nil {
		t.Fatal(err)
	}
	if n := len(e.list(e.staffA, models.AuditQuery{Action: models.AuditApplicationRev})); n != 2 {
		t.Errorf("staffA sees %d review entries, want 2 (own-town and region-wide program)", n)
	}
	// Staff cannot open/close a region-wide program they do not own (their municipality is not its municipality).
	if err := e.prog.UpdateProgramStatus(e.ctx, e.staffA.ID.Hex(), wide.ID.Hex(), models.ProgramStatusClosed); err == nil {
		t.Error("staff closed a region-wide program")
	}
}

func TestPriceAudit(t *testing.T) {
	e := newAuditEnv(t)
	rice := e.mkCrop("Rice")
	if _, err := e.price.CreatePriceRecord(e.ctx, e.staffA.ID.Hex(), models.CreateMarketPriceRequest{CropID: rice.ID.Hex(), Price: 50, Unit: "kg", Region: region, MarketLocation: "Public Market"}); err != nil {
		t.Fatal(err)
	}
	got := e.list(e.staffA, models.AuditQuery{Action: models.AuditPriceRecord})
	if len(got) != 1 || got[0].ActorID != e.staffA.ID || got[0].Municipality != "Malaybalay" || !strings.Contains(got[0].TargetLabel, "Rice") {
		t.Errorf("price entry: %+v", got)
	}
	// Validation failure writes nothing.
	before := e.total()
	if _, err := e.price.CreatePriceRecord(e.ctx, e.staffA.ID.Hex(), models.CreateMarketPriceRequest{}); err == nil {
		t.Fatal("empty price accepted")
	}
	if e.total() != before {
		t.Error("failed record created an entry")
	}
}

func TestAuthAudit(t *testing.T) {
	e := newAuditEnv(t)
	login := func(email, pw string) error {
		_, err := e.mfaLogin(email, pw)
		return err
	}

	if err := login("sa@x.com", "password1"); err != nil {
		t.Fatal(err)
	}
	if err := login("sa@x.com", "wrong-password"); err == nil {
		t.Fatal("bad password accepted")
	}
	if err := login("super@x.com", "password1"); err != nil {
		t.Fatal(err)
	}
	if e.count(models.AuditLogin, models.AuditOutcomeSuccess) != 2 || e.count(models.AuditLoginFailed, models.AuditOutcomeFailed) != 1 {
		t.Errorf("privileged login events wrong: ok=%d failed=%d", e.count(models.AuditLogin, models.AuditOutcomeSuccess), e.count(models.AuditLoginFailed, models.AuditOutcomeFailed))
	}

	// Non-privileged accounts and unknown emails are not audited.
	before := e.total()
	_ = login("fa@x.com", "password1") // pending farmer
	_ = login("fa@x.com", "nope")
	_ = login("ghost@x.com", "password1")
	if e.total() != before {
		t.Errorf("non-privileged/unknown logins wrote %d entries", e.total()-before)
	}

	// A suspended privileged account is a failed login.
	if err := e.users.UpdateStatus(e.ctx, e.staffA2.ID, models.StatusSuspended); err != nil {
		t.Fatal(err)
	}
	_ = login("sa2@x.com", "password1")
	if e.count(models.AuditLoginFailed, models.AuditOutcomeFailed) != 2 {
		t.Error("suspended staff login not logged as failed")
	}

	// Password change: logged for staff, not for farmers.
	cp := models.ChangePasswordRequest{CurrentPassword: "password1", NewPassword: "second long phrase"}
	if _, err := e.usrs.ChangePassword(e.ctx, e.staffA.ID.Hex(), cp); err != nil {
		t.Fatal(err)
	}
	if e.count(models.AuditPasswordChange, models.AuditOutcomeSuccess) != 1 {
		t.Error("staff password change not logged")
	}
	if _, err := e.usrs.ChangePassword(e.ctx, e.farmerA.ID.Hex(), cp); err != nil {
		t.Fatal(err)
	}
	if e.count(models.AuditPasswordChange, models.AuditOutcomeSuccess) != 1 {
		t.Error("farmer password change was logged")
	}
	// The log never contains passwords.
	raw, _ := e.db.Collection("audit_logs").Find(e.ctx, bson.M{})
	var docs []bson.M
	_ = raw.All(e.ctx, &docs)
	for _, d := range docs {
		for k, v := range d {
			if s, ok := v.(string); ok && (strings.Contains(s, "password1") || strings.Contains(s, "password2") || strings.Contains(s, "$2a$")) {
				t.Errorf("secret leaked in field %s: %q", k, s)
			}
		}
	}
}

func TestSeedAdminAudit(t *testing.T) {
	e := newAuditEnv(t)
	// a database with no Platform Admin yet
	if _, err := e.db.Collection("users").DeleteMany(e.ctx, bson.M{"role": models.RoleSuperAdmin}); err != nil {
		t.Fatal(err)
	}
	made, err := e.auth.SeedSuperAdmin(e.ctx, "boot@x.com", "BootPass123")
	if err != nil || !made {
		t.Fatalf("first seed: %v %v", made, err)
	}
	// seeding again, even with another e-mail and password, creates nothing and changes nothing
	for _, c := range [][2]string{{"boot@x.com", "SomethingElse1"}, {"other-boot@x.com", "BootPass123"}} {
		if made, err := e.auth.SeedSuperAdmin(e.ctx, c[0], c[1]); err != nil || made {
			t.Fatalf("second seed %v: %v %v", c, made, err)
		}
	}
	u, err := e.users.FindByEmail(e.ctx, "boot@x.com")
	if err != nil || !CheckPassword("BootPass123", u.Password) || !u.MustChangePassword || u.Role != models.RoleSuperAdmin {
		t.Fatalf("seeded account: %+v %v", u, err)
	}
	if _, err := e.users.FindByEmail(e.ctx, "other-boot@x.com"); err == nil {
		t.Error("a second Platform Admin was seeded")
	}
	got := e.list(u, models.AuditQuery{Action: models.AuditSeedAdmin})
	if len(got) != 1 || got[0].ActorName != "system" || got[0].TargetLabel != "boot@x.com" {
		t.Errorf("seed entries: %+v", got)
	}
}

func TestAuditLimitIsCapped(t *testing.T) {
	e := newAuditEnv(t)
	docs := make([]any, 0, 105)
	for i := 0; i < 105; i++ {
		docs = append(docs, models.AuditEntry{ID: bson.NewObjectID(), Timestamp: time.Now().UTC().Add(-time.Duration(i) * time.Second), Action: models.AuditPriceRecord, ActorName: "x", Outcome: models.AuditOutcomeSuccess, Region: region, Municipality: "Malaybalay"})
	}
	if _, err := e.db.Collection("audit_logs").InsertMany(e.ctx, docs); err != nil {
		t.Fatal(err)
	}
	page, err := e.audit.List(e.ctx, e.super.ID.Hex(), models.AuditQuery{Limit: 100000})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 100 || page.NextCursor == "" {
		t.Errorf("limit=100000 returned %d items, cursor %q; want 100 and a cursor", len(page.Items), page.NextCursor)
	}
	page, _ = e.audit.List(e.ctx, e.super.ID.Hex(), models.AuditQuery{})
	if len(page.Items) != 25 {
		t.Errorf("default page size = %d, want 25", len(page.Items))
	}
}

func newAnalyticsRepo(e *auditEnv) *repository.AnalyticsRepository {
	return repository.NewAnalyticsRepository(e.db)
}
func newCommunityRepo(e *auditEnv) *repository.CommunityRepository {
	return repository.NewCommunityRepository(e.db)
}

func TestReadingTheTrailIsRecorded(t *testing.T) {
	e := newAuditEnv(t)
	before := e.count(models.AuditView, models.AuditOutcomeSuccess)
	if _, err := e.audit.List(e.ctx, e.staffA.ID.Hex(), models.AuditQuery{Action: "price.*", From: "2026-01-01"}); err != nil {
		t.Fatal(err)
	}
	if got := e.count(models.AuditView, models.AuditOutcomeSuccess); got != before+1 {
		t.Fatalf("opening the trail wrote %d entries, want 1", got-before)
	}
	var v bson.M
	if err := e.db.Collection("audit_logs").FindOne(e.ctx, bson.M{"action": models.AuditView}).Decode(&v); err != nil {
		t.Fatal(err)
	}
	if v["note"] != "action=price.* from=2026-01-01" || v["actor_id"] != e.staffA.ID {
		t.Errorf("the view entry: %v", v)
	}
	// turning to the next page of the same reading is not a new reading
	page, _ := e.audit.List(e.ctx, e.staffA.ID.Hex(), models.AuditQuery{Limit: 1})
	n := e.count(models.AuditView, models.AuditOutcomeSuccess)
	if page.NextCursor != "" {
		if _, err := e.audit.List(e.ctx, e.staffA.ID.Hex(), models.AuditQuery{Limit: 1, Cursor: page.NextCursor}); err != nil {
			t.Fatal(err)
		}
		if e.count(models.AuditView, models.AuditOutcomeSuccess) != n {
			t.Error("a later page of the same reading was recorded again")
		}
	}
}
