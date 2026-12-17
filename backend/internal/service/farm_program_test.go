package service

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func (f *farmEnv) program(requireVerified bool) *models.Program {
	f.t.Helper()
	f.prog.SetFarms(f.repo)
	p, err := f.prog.CreateProgram(f.ctx, f.staffA.ID.Hex(), models.CreateProgramRequest{Title: "Seed Support", Description: "Free seeds", RequireVerifiedFarm: requireVerified})
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

func TestApplyingWithAFarmUsesTheFarmsSizeAndCropsAndIsCheckedForOwnerMunicipalityAndStatus(t *testing.T) {
	f := newFarmEnv(t)
	p := f.program(false)
	farm, err := f.svc.Create(f.ctx, f.farmer.ID.Hex(), models.FarmRequest{Name: "Plot", Ring: ringAt(0, 0, 100), Crops: []string{"Rice", "Corn"}})
	if err != nil {
		t.Fatal(err)
	}
	apply := func(who *models.User, id string) (*models.ProgramApplication, error) {
		return f.prog.SubmitApplication(f.ctx, who.ID.Hex(), p.ID.Hex(), models.SubmitApplicationRequest{FarmSizeHectares: 99, CropsGrown: []string{"typed"}, FarmID: id})
	}
	// a draft is private to the farmer: it cannot be used
	if _, err := apply(f.farmer, farm.ID.Hex()); !errors.Is(err, ErrApplicationFarm) {
		t.Errorf("a draft farm: %v", err)
	}
	farm = f.submit(f.farmer, farm)
	for name, c := range map[string]struct {
		who *models.User
		id  string
	}{
		"another farmer's farm":         {f.other, farm.ID.Hex()},
		"a malformed id":                {f.farmer, "not-an-id"},
		"an id that does not exist":     {f.farmer, bson.NewObjectID().Hex()},
		"another municipality's farmer": {f.farmB, farm.ID.Hex()},
	} {
		if _, err := apply(c.who, c.id); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	app, err := apply(f.farmer, farm.ID.Hex())
	if err != nil {
		t.Fatal(err)
	}
	if app.FarmSizeHectares != farm.AreaHa || len(app.CropsGrown) != 2 || app.CropsGrown[0] != "Rice" || app.FarmID == nil || *app.FarmID != farm.ID || app.FarmVerifiedAtApply {
		t.Errorf("the farm's numbers must replace the typed ones: %+v", app)
	}
	// without a farm the typed numbers stand, as before
	if plain, err := f.prog.SubmitApplication(f.ctx, f.other.ID.Hex(), p.ID.Hex(), models.SubmitApplicationRequest{FarmSizeHectares: 3, CropsGrown: []string{"typed"}}); err != nil || plain.FarmSizeHectares != 3 || plain.FarmID != nil {
		t.Errorf("no farm: %+v %v", plain, err)
	}
	// a sent-back farm cannot be used
	f.decide(farm, models.FarmRejected, f.staffA)
	if _, err := apply(f.farmer, farm.ID.Hex()); !errors.Is(err, ErrApplicationFarm) {
		t.Errorf("a sent-back farm: %v", err)
	}
}

func TestAProgramThatNeedsAVerifiedFarmRefusesEverythingElse(t *testing.T) {
	f := newFarmEnv(t)
	p := f.program(true)
	if !p.RequireVerifiedFarm {
		t.Fatal("the program must keep the flag")
	}
	farm := f.sent(f.farmer, "Plot", 0, 0)
	apply := func(id string) (*models.ProgramApplication, error) {
		return f.prog.SubmitApplication(f.ctx, f.farmer.ID.Hex(), p.ID.Hex(), models.SubmitApplicationRequest{FarmSizeHectares: 1, FarmID: id})
	}
	if _, err := apply(""); !errors.Is(err, ErrFarmNotVerified) {
		t.Errorf("no farm: %v", err)
	}
	if _, err := apply(farm.ID.Hex()); !errors.Is(err, ErrFarmNotVerified) {
		t.Errorf("a farm that is only sent: %v", err)
	}
	f.decide(farm, models.FarmVerified, f.staffA)
	app, err := apply(farm.ID.Hex())
	if err != nil || !app.FarmVerifiedAtApply {
		t.Fatalf("a verified farm: %+v %v", app, err)
	}
	// a beneficiary-list program never asks for one
	list, err := f.prog.CreateProgram(f.ctx, f.staffA.ID.Hex(), models.CreateProgramRequest{Title: "List", Description: "d", Type: "beneficiary_list", RequireVerifiedFarm: true})
	if err != nil || list.RequireVerifiedFarm {
		t.Errorf("a list program: %+v %v", list, err)
	}
}

func TestReviewersSeeTheLinkedFarmAsItIsNowAndNeverItsOutline(t *testing.T) {
	f := newFarmEnv(t)
	p := f.program(false)
	farm := f.sent(f.farmer, "Linked plot", 0, 0)
	f.decide(farm, models.FarmVerified, f.staffA)
	if _, err := f.prog.SubmitApplication(f.ctx, f.farmer.ID.Hex(), p.ID.Hex(), models.SubmitApplicationRequest{FarmID: farm.ID.Hex()}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.prog.SubmitApplication(f.ctx, f.other.ID.Hex(), p.ID.Hex(), models.SubmitApplicationRequest{FarmSizeHectares: 2}); err != nil {
		t.Fatal(err)
	}
	list := func(who *models.User) []models.ProgramApplication {
		apps, err := f.prog.ListApplicationsByProgram(f.ctx, who.ID.Hex(), p.ID.Hex())
		if err != nil {
			t.Fatal(err)
		}
		return apps
	}
	apps := list(f.staffA)
	var linked, plain *models.ProgramApplication
	for i := range apps {
		if apps[i].FarmerID == f.farmer.ID {
			linked = &apps[i]
		} else {
			plain = &apps[i]
		}
	}
	if linked == nil || plain == nil || linked.Farm == nil || !linked.Farm.Verified || linked.Farm.Name != "Linked plot" || plain.Farm != nil || !linked.FarmVerifiedAtApply {
		t.Fatalf("%+v", apps)
	}
	blob, _ := json.Marshal(apps)
	for _, leak := range []string{"137421", "151357", `"ring"`, "centroid", `"farmId"`} {
		if strings.Contains(string(blob), leak) {
			t.Errorf("a reviewer's answer contains %q: %s", leak, blob)
		}
	}
	// withdrawn later: still linked, no longer verified (while "verified when applied" stays as it was)
	if _, err := f.svc.Revoke(f.ctx, f.staffA.ID.Hex(), farm.ID.Hex(), farm.Version, "Not enough proof"); err != nil {
		t.Fatal(err)
	}
	for _, a := range list(f.staffA) {
		if a.FarmerID == f.farmer.ID && (a.Farm == nil || a.Farm.Verified || !a.FarmVerifiedAtApply) {
			t.Errorf("after a withdrawal: %+v", a)
		}
	}
	// the farmer deletes the sent-back farm: the link stays, the summary goes
	if err := f.svc.Delete(f.ctx, f.farmer.ID.Hex(), farm.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	for _, a := range list(f.staffA) {
		if a.Farm != nil {
			t.Errorf("a deleted farm still shows: %+v", a.Farm)
		}
	}
	// another municipality's team cannot list this program's applications at all
	if _, err := f.prog.ListApplicationsByProgram(f.ctx, f.staffB.ID.Hex(), p.ID.Hex()); err == nil {
		t.Error("another municipality's team listed the applications")
	}
}

func TestVerifiedFarmStatisticsAreNumbersForTheOwnMunicipalityOnly(t *testing.T) {
	f := newFarmEnv(t)
	mk := func(who *models.User, name string, east float64, crops ...string) *models.Farm {
		farm, err := f.svc.Create(f.ctx, who.ID.Hex(), models.FarmRequest{Name: name, Ring: ringAt(east, 0, 100), Crops: crops})
		if err != nil {
			f.t.Fatal(err)
		}
		return f.submit(who, farm)
	}
	a, b := mk(f.farmer, "A one", 0, "Rice", "Corn"), mk(f.other, "A two", 300, "Rice")
	mk(f.farmer, "Not verified", 600, "Banana")
	f.decide(a, models.FarmVerified, f.staffA)
	f.decide(b, models.FarmVerified, f.staffA)
	bf := mk(f.farmB, "Other town", 0, "Rice")
	f.decide(bf, models.FarmVerified, f.staffB)

	st, err := f.svc.TeamStats(f.ctx, f.staffA.ID.Hex())
	if err != nil {
		t.Fatal(err)
	}
	crops := map[string]int{}
	for _, c := range st.ByCrop {
		crops[c.Crop] = c.Farms
	}
	if st.Farms != 2 || crops["Rice"] != 2 || crops["Corn"] != 1 || crops["Banana"] != 0 || st.AreaHa <= 0 {
		t.Errorf("%+v", st)
	}
	blob, _ := json.Marshal(st)
	if strings.Contains(string(blob), "A one") || strings.Contains(string(blob), "Other town") || strings.Contains(string(blob), "137421") {
		t.Errorf("a name or coordinate in the statistics: %s", blob)
	}
	if stB, _ := f.svc.TeamStats(f.ctx, f.staffB.ID.Hex()); stB.Farms != 1 {
		t.Errorf("municipality B: %+v", stB)
	}
	noPerm := f.staffWith("nostats@x.com", []string{models.PermProgramsManage})
	if _, err := f.svc.TeamStats(f.ctx, noPerm.ID.Hex()); !errors.Is(err, ErrForbidden) {
		t.Errorf("no permission: %v", err)
	}
	if _, err := f.svc.TeamStats(f.ctx, f.farmer.ID.Hex()); !errors.Is(err, ErrForbidden) {
		t.Errorf("a farmer: %v", err)
	}
	if _, err := f.svc.TeamStats(f.ctx, f.super.ID.Hex()); !errors.Is(err, ErrForbidden) {
		t.Errorf("the Platform Admin: %v", err)
	}
}

// The Platform Admin has no farm access, so a reviewer's farm summary is for a municipality's own team only, even for a Platform Admin
// who somehow holds a tenant.
func TestThePlatformAdminGetsNoFarmSummaryWithApplications(t *testing.T) {
	f := newFarmEnv(t)
	p := f.program(false)
	farm := f.sent(f.farmer, "Private plot", 0, 0)
	if _, err := f.prog.SubmitApplication(f.ctx, f.farmer.ID.Hex(), p.ID.Hex(), models.SubmitApplicationRequest{FarmID: farm.ID.Hex()}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Collection("users").UpdateByID(f.ctx, f.super.ID, bson.M{"$set": bson.M{"tenant_id": f.tenantA.ID}}); err != nil {
		t.Fatal(err)
	}
	apps, err := f.prog.ListApplicationsByProgram(f.ctx, f.super.ID.Hex(), p.ID.Hex())
	if err != nil {
		t.Skipf("the Platform Admin may not list these applications at all (%v)", err)
	}
	for _, a := range apps {
		if a.Farm != nil {
			t.Errorf("the Platform Admin received a farm summary: %+v", a.Farm)
		}
	}
}
