package repository_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/testdb"
	"go.mongodb.org/mongo-driver/v2/bson"
)

var (
	tenA   = bson.NewObjectID()
	tenB   = bson.NewObjectID()
	staffA = &models.User{Role: models.RoleLGUStaff, Status: models.StatusApproved, TenantID: tenA}
	staffB = &models.User{Role: models.RoleLGUStaff, Status: models.StatusApproved, TenantID: tenB}
	admin  = &models.User{Role: models.RoleSuperAdmin, Status: models.StatusApproved}
	member = &models.User{Role: models.RoleFarmer, Status: models.StatusApproved, TenantID: tenA}
)

func TestScopeOf(t *testing.T) {
	if !repository.ScopeOf(admin).Platform() {
		t.Error("the Platform Admin must reach every tenant")
	}
	for name, u := range map[string]*models.User{
		"member":               member,
		"nil":                  nil,
		"suspended staff":      {Role: models.RoleLGUStaff, Status: models.StatusSuspended, TenantID: tenA},
		"staff with no tenant": {Role: models.RoleLGUStaff, Status: models.StatusApproved},
	} {
		s := repository.ScopeOf(u)
		if s.Platform() || s.Filter(bson.M{})["tenant_id"] == nil {
			t.Errorf("%s: scope reaches something", name)
		}
		if f := s.Filter(bson.M{"x": 1}); f["tenant_id"].(bson.M)["$in"] == nil {
			t.Errorf("%s: filter %v does not match nothing", name, f)
		}
	}
	if f := repository.ScopeOf(staffA).Filter(bson.M{"_id": 1}); f["tenant_id"] != tenA || f["_id"] != 1 {
		t.Errorf("staff filter %v", f)
	}
	if repository.TenantScope(bson.ObjectID{}).Platform() || repository.SystemScope("").Platform() {
		t.Error("a zero tenant id or an unnamed system scope reaches everything")
	}
	if f := repository.PublicScope().Filter(bson.M{"a": 1}); len(f) != 1 {
		t.Errorf("public filter %v", f)
	}
}

func TestProgramsAreScoped(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewProgramRepository(testdb.New(t))
	pa := &models.Program{Title: "A", TenantID: tenA, Status: models.ProgramStatusOpen}
	pb := &models.Program{Title: "B", TenantID: tenB, Status: models.ProgramStatusOpen}
	plat := &models.Program{Title: "Platform", Status: models.ProgramStatusOpen}
	for _, p := range []*models.Program{pa, pb, plat} {
		if err := repo.CreateProgram(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	status := func(id bson.ObjectID) models.ProgramStatus {
		p, err := repo.GetProgramByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return p.Status
	}

	// another tenant's staff, a member, and tenant staff on a platform-level program: nothing matches, nothing changes
	for name, c := range map[string]struct {
		who *models.User
		id  bson.ObjectID
	}{"staff B on A": {staffB, pa.ID}, "staff A on B": {staffA, pb.ID}, "member on A": {member, pa.ID}, "staff A on platform": {staffA, plat.ID}} {
		if err := repo.UpdateProgramStatus(ctx, repository.ScopeOf(c.who), c.id, models.ProgramStatusClosed); !errors.Is(err, repository.ErrProgramNotFound) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := repo.ReplaceList(ctx, repository.ScopeOf(c.who), c.id, &models.ProgramList{FileName: "x.pdf"}); !errors.Is(err, repository.ErrProgramNotFound) {
			t.Errorf("%s replace list: %v", name, err)
		}
		if _, err := repo.ClearList(ctx, repository.ScopeOf(c.who), c.id); !errors.Is(err, repository.ErrProgramNotFound) {
			t.Errorf("%s clear list: %v", name, err)
		}
	}
	for _, id := range []bson.ObjectID{pa.ID, pb.ID, plat.ID} {
		if status(id) != models.ProgramStatusOpen {
			t.Fatal("a refused call changed a program")
		}
	}
	// the owner and the Platform Admin can
	if err := repo.UpdateProgramStatus(ctx, repository.ScopeOf(staffA), pa.ID, models.ProgramStatusClosed); err != nil || status(pa.ID) != models.ProgramStatusClosed {
		t.Errorf("owner: %v", err)
	}
	if err := repo.UpdateProgramStatus(ctx, repository.ScopeOf(admin), plat.ID, models.ProgramStatusClosed); err != nil || status(plat.ID) != models.ProgramStatusClosed {
		t.Errorf("Platform Admin: %v", err)
	}

	// applications
	app := &models.ProgramApplication{ProgramID: pa.ID, FarmerID: bson.NewObjectID(), TenantID: tenA, Status: models.ApplicationStatusSubmitted}
	if err := repo.CreateApplication(ctx, app); err != nil {
		t.Fatal(err)
	}
	if list, _ := repo.ListApplicationsByProgram(ctx, repository.ScopeOf(staffB), pa.ID, repository.Page{}); len(list) != 0 {
		t.Error("tenant B's staff listed tenant A's applications")
	}
	if list, _ := repo.ListApplicationsByProgram(ctx, repository.ScopeOf(staffA), pa.ID, repository.Page{}); len(list) != 1 {
		t.Error("the owner cannot list its applications")
	}
	if _, err := repo.GetApplicationByID(ctx, repository.ScopeOf(staffB), app.ID); !errors.Is(err, repository.ErrApplicationNotFound) {
		t.Errorf("get application: %v", err)
	}
	if err := repo.UpdateApplicationStatus(ctx, repository.ScopeOf(staffB), app.ID, models.ApplicationStatusApproved, "x", bson.NewObjectID()); !errors.Is(err, repository.ErrApplicationNotFound) {
		t.Errorf("update application: %v", err)
	}
	if got, _ := repo.GetApplicationByID(ctx, repository.PublicScope(), app.ID); got.Status != models.ApplicationStatusSubmitted {
		t.Error("a refused review changed the application")
	}
	if err := repo.UpdateApplicationStatus(ctx, repository.ScopeOf(staffA), app.ID, models.ApplicationStatusApproved, "ok", bson.NewObjectID()); err != nil {
		t.Errorf("owner review: %v", err)
	}
}

func TestBeneficiaryListFilesBelongToOneTenant(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewProgramRepository(testdb.New(t))
	fileA, filePlat := bson.NewObjectID(), bson.NewObjectID()
	if err := repo.UploadListFile(ctx, tenA, fileA, "a.pdf", bytes.NewReader([]byte("%PDF A")), nil); err != nil {
		t.Fatal(err)
	}
	_ = repo.UploadListFile(ctx, bson.ObjectID{}, filePlat, "p.pdf", bytes.NewReader([]byte("%PDF P")), nil)

	rc, _, err := repo.OpenListFile(ctx, tenA, fileA)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(rc); string(b) != "%PDF A" {
		t.Errorf("content %q", b)
	}
	rc.Close()
	for name, c := range map[string]struct{ tenant, file bson.ObjectID }{
		"tenant B opens A's file":       {tenB, fileA},
		"no tenant opens A's file":      {bson.ObjectID{}, fileA},
		"tenant A opens a platform one": {tenA, filePlat},
	} {
		if rc, _, err := repo.OpenListFile(ctx, c.tenant, c.file); !errors.Is(err, repository.ErrListFileForeign) {
			if rc != nil {
				rc.Close()
			}
			t.Errorf("%s: %v", name, err)
		}
	}
	if rc, _, err := repo.OpenListFile(ctx, bson.ObjectID{}, filePlat); err != nil {
		t.Errorf("platform file: %v", err)
	} else {
		rc.Close()
	}
}

func TestPricesAreScoped(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewPriceRepository(testdb.New(t))
	pa := &models.MarketPrice{CropName: "Rice", Unit: "kg", Price: 20, TenantID: tenA, RecordedAt: time.Now()}
	if err := repo.Create(ctx, pa); err != nil {
		t.Fatal(err)
	}
	price := func() float64 { p, _ := repo.FindByID(ctx, pa.ID); return p.Price }

	for name, who := range map[string]*models.User{"staff B": staffB, "member": member} {
		if err := repo.UpdateWith(ctx, repository.ScopeOf(who), pa.ID, bson.M{"price": 1.0}, nil); !errors.Is(err, repository.ErrPriceDeleted) {
			t.Errorf("%s update: %v", name, err)
		}
		if err := repo.SoftDelete(ctx, repository.ScopeOf(who), pa.ID, bson.NewObjectID(), "x"); !errors.Is(err, repository.ErrPriceDeleted) {
			t.Errorf("%s delete: %v", name, err)
		}
	}
	if price() != 20 {
		t.Fatal("a refused call changed the price")
	}
	if err := repo.UpdateWith(ctx, repository.ScopeOf(staffA), pa.ID, bson.M{"price": 25.0}, bson.M{"edit_count": 1}); err != nil || price() != 25 {
		t.Errorf("owner update: %v", err)
	}
	if err := repo.SoftDelete(ctx, repository.ScopeOf(admin), pa.ID, bson.NewObjectID(), "wrong"); err != nil {
		t.Errorf("Platform Admin hides: %v", err)
	}
}

func TestGuidesAreScoped(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewGuideRepository(testdb.New(t))
	ga := &models.Guide{Scope: models.GuideScopeMunicipality, TenantID: tenA, Title: "A", Status: models.GuideDraft}
	plat := &models.Guide{Scope: models.GuideScopePlatform, Title: "P", Status: models.GuideDraft}
	for _, g := range []*models.Guide{ga, plat} {
		if err := repo.Create(ctx, g); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	for name, c := range map[string]struct {
		who *models.User
		id  bson.ObjectID
	}{"staff B on A": {staffB, ga.ID}, "member on A": {member, ga.ID}, "staff A on platform": {staffA, plat.ID}} {
		if err := repo.SetStatus(ctx, repository.ScopeOf(c.who), c.id, models.GuideDraft, models.GuidePublished, now, bson.NewObjectID(), "x", ""); !errors.Is(err, repository.ErrGuideNotFound) {
			t.Errorf("%s publish: %v", name, err)
		}
		g := &models.Guide{ID: c.id, Title: "hijacked", UpdatedAt: now}
		if err := repo.SaveContent(ctx, repository.ScopeOf(c.who), g); !errors.Is(err, repository.ErrGuideNotFound) {
			t.Errorf("%s save: %v", name, err)
		}
	}
	for _, id := range []bson.ObjectID{ga.ID, plat.ID} {
		if g, _ := repo.Get(ctx, id); g.Status != models.GuideDraft || g.Title == "hijacked" {
			t.Fatalf("a refused call changed %q", g.Title)
		}
	}
	if err := repo.SetStatus(ctx, repository.ScopeOf(staffA), ga.ID, models.GuideDraft, models.GuidePublished, now, bson.NewObjectID(), "x", ""); err != nil {
		t.Errorf("owner publish: %v", err)
	}
	if err := repo.SetStatus(ctx, repository.ScopeOf(admin), plat.ID, models.GuideDraft, models.GuidePublished, now, bson.NewObjectID(), "x", ""); err != nil {
		t.Errorf("Platform Admin publish: %v", err)
	}
}

func TestSearchTextIsLiteralAndShort(t *testing.T) {
	if got := repository.QuoteSearch("a.*(b)+"); got != `a\.\*\(b\)\+` {
		t.Errorf("operators were not made literal: %q", got)
	}
	long := strings.Repeat("é", 500)
	if got := repository.QuoteSearch(long); len([]rune(got)) != repository.MaxSearchRunes {
		t.Errorf("a %d-character search was not cut to %d: %d", 500, repository.MaxSearchRunes, len([]rune(got)))
	}
}

func TestFarmsAreScoped(t *testing.T) {
	ctx := context.Background()
	r := repository.NewFarmRepository(testdb.New(t))
	f := newFarm(bson.NewObjectID(), tenA, models.FarmSubmitted, [4]float64{125, 8, 125.1, 8.1})
	if err := r.Create(ctx, f); err != nil {
		t.Fatal(err)
	}
	// the Platform Admin's scope reaches it by design, but the service never uses that scope for farms; a member's scope reaches nothing
	for name, u := range map[string]*models.User{"another municipality's staff": staffB, "a member": member} {
		s := repository.ScopeOf(u)
		if name == "a member" {
			s = repository.ScopeOf(&models.User{Role: models.RoleFarmer, Status: models.StatusApproved})
		}
		if _, err := r.GetScoped(ctx, s, f.ID); !errors.Is(err, repository.ErrFarmNotFound) {
			t.Errorf("%s: get %v", name, err)
		}
		if l, _ := r.ListScoped(ctx, s, repository.FarmFilter{}); len(l) != 0 {
			t.Errorf("%s: list %v", name, l)
		}
		if _, err := r.Decide(ctx, s, f.ID, f.Version, models.FarmSubmitted, models.FarmVerified, bson.NewObjectID(), "", time.Now(), nil); !errors.Is(err, repository.ErrFarmNotFound) {
			t.Errorf("%s: decide %v", name, err)
		}
		if c, _ := r.OverlapCandidates(ctx, s, [4]float64{124, 7, 126, 9}, bson.NewObjectID()); len(c) != 0 {
			t.Errorf("%s: overlap candidates %v", name, c)
		}
		if n, _ := r.CountScoped(ctx, s, models.FarmSubmitted); n != 0 {
			t.Errorf("%s: count %d", name, n)
		}
	}
	if n, _ := r.CountScoped(ctx, repository.ScopeOf(staffA), models.FarmSubmitted); n != 1 {
		t.Errorf("own municipality: count %d", n)
	}
}

func TestAssistedFarmsAreScoped(t *testing.T) {
	ctx := context.Background()
	sa := bson.NewObjectID()
	r := repository.NewFarmRepository(testdb.New(t))
	f := newFarm(bson.NewObjectID(), tenA, models.FarmDraft, [4]float64{125, 8, 125.1, 8.1})
	f.AssistedBy = sa
	if err := r.Create(ctx, f); err != nil {
		t.Fatal(err)
	}
	set := func() bson.M { return bson.M{"name": "changed"} }
	for name, c := range map[string]struct {
		s     repository.Scope
		staff bson.ObjectID
	}{
		"another municipality's staff (even with the right staff id)": {repository.ScopeOf(staffB), sa},
		"a colleague of the same municipality":                        {repository.ScopeOf(staffA), bson.NewObjectID()},
		"a member":                                                    {repository.ScopeOf(&models.User{Role: models.RoleFarmer, Status: models.StatusApproved}), sa},
	} {
		if _, err := r.UpdateAssisted(ctx, c.s, c.staff, f.ID, 1, set()); !errors.Is(err, repository.ErrFarmNotFound) {
			t.Errorf("%s: update %v", name, err)
		}
		if _, err := r.DeleteAssisted(ctx, c.s, c.staff, f.ID); !errors.Is(err, repository.ErrFarmNotFound) {
			t.Errorf("%s: delete %v", name, err)
		}
		if l, _ := r.ListAssisted(ctx, c.s, c.staff); len(l) != 0 {
			t.Errorf("%s: list %v", name, l)
		}
	}
	if l, _ := r.ListAssisted(ctx, repository.ScopeOf(staffA), sa); len(l) != 1 {
		t.Errorf("owner list: %v", l)
	}
}
