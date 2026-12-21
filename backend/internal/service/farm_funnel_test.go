package service

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func (f *farmEnv) stamp(farm *models.Farm, status models.FarmStatus, submitted, decided time.Time) {
	f.t.Helper()
	if _, err := f.db.Collection("farms").UpdateOne(f.ctx, bson.M{"_id": farm.ID}, bson.M{"$set": bson.M{"status": status, "submitted_at": submitted, "decided_at": decided}}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *farmEnv) application(tenant *models.Tenant, withFarm bool) {
	f.t.Helper()
	doc := bson.M{"tenant_id": tenant.ID, "status": "pending"}
	if withFarm {
		doc["farm_id"] = bson.NewObjectID()
	}
	if _, err := f.db.Collection("program_applications").InsertOne(f.ctx, doc); err != nil {
		f.t.Fatal(err)
	}
}

func TestFarmFunnelCountsStayInTheirMunicipality(t *testing.T) {
	f := newFarmEnv(t)
	now := time.Now()
	f.create(f.farmer, "Secret Draft Farm", ringAt(0, 0, 100))
	f.sent(f.farmer, "Secret Waiting Farm", 300, 0)
	ver := f.sent(f.farmer, "Secret Verified Farm", 600, 0)
	rej := f.sent(f.farmer, "Secret Sent Back Farm", 900, 0)
	old := f.sent(f.farmer, "Secret Old Farm", 1200, 0)
	f.stamp(ver, models.FarmVerified, now.Add(-10*time.Hour), now.Add(-6*time.Hour))    // 4 h
	f.stamp(rej, models.FarmRejected, now.Add(-5*time.Hour), now.Add(-3*time.Hour))     // 2 h
	f.stamp(old, models.FarmVerified, now.Add(-900*time.Hour), now.Add(-800*time.Hour)) // decided over 30 days ago: not in the median
	f.application(f.tenantA, true)
	f.application(f.tenantA, false)
	f.application(f.tenantA, false)
	// municipality B has farms and applications of its own that must never reach A
	f.sent(f.farmB, "Other Town Farm", 0, 0)
	f.application(f.tenantB, true)

	st, err := f.svc.TeamStats(f.ctx, f.staffA.ID.Hex())
	if err != nil {
		t.Fatal(err)
	}
	fn := st.Funnel
	if fn == nil || fn.Submitted != 1 || fn.Verified != 2 || fn.SentBack != 1 || fn.Applications != 3 || fn.ApplicationsWithFarm != 1 || fn.Decided30d != 2 {
		t.Fatalf("A's funnel: %+v", fn)
	}
	if fn.MedianDecisionHours == nil || *fn.MedianDecisionHours != 3 {
		t.Errorf("median of 4 h and 2 h should be 3: %v", fn.MedianDecisionHours)
	}
	stB, err := f.svc.TeamStats(f.ctx, f.staffB.ID.Hex())
	if err != nil || stB.Funnel.Submitted != 1 || stB.Funnel.Applications != 1 || stB.Funnel.Verified != 0 || stB.Funnel.MedianDecisionHours != nil {
		t.Fatalf("B's funnel: %+v %v", stB.Funnel, err)
	}

	if m, err := f.repo.Funnel(f.ctx, repository.TenantScope(f.tenantA.ID), now.AddDate(0, 0, -30)); err != nil || len(m) != 1 || m[f.tenantA.ID] == nil {
		t.Errorf("a tenant scope must see only its own municipality: %v %v", m, err)
	}

	// the Platform Admin's overview carries the same numbers per municipality, cached, with no farm name, person or coordinate
	o := newOverviewSvc(f.auditEnv)
	o.SetFarms(f.repo)
	got, err := o.Overview(f.ctx, f.super.ID.Hex())
	if err != nil {
		t.Fatal(err)
	}
	byTenant := map[string]*models.FarmFunnel{}
	for _, a := range got.Adoption {
		byTenant[a.TenantID] = a.Farms
	}
	if a := byTenant[f.tenantA.ID.Hex()]; a == nil || *a.MedianDecisionHours != 3 || a.Verified != 2 || a.Applications != 3 {
		t.Errorf("overview A: %+v", a)
	}
	if b := byTenant[f.tenantB.ID.Hex()]; b == nil || b.Submitted != 1 || b.Applications != 1 || b.Verified != 0 {
		t.Errorf("overview B: %+v", b)
	}
	f.sent(f.farmer, "Added After The First Read", 1500, 0)
	again, _ := o.Overview(f.ctx, f.super.ID.Hex())
	if again != got {
		t.Error("the overview should be served from its cache")
	}

	for name, v := range map[string]any{"overview": got, "stats": st} {
		raw, _ := json.Marshal(v)
		s := string(raw)
		for _, bad := range []string{"Secret", "Other Town", f.farmer.FirstName, f.farmB.FirstName, f.farmer.Email, "125.13", "8.15", "ring", "farmerId", "drafts"} {
			if bad != "" && strings.Contains(s, bad) {
				t.Errorf("%s leaks %q: %s", name, bad, s)
			}
		}
	}
}
