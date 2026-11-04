package service

import (
	"strings"
	"sync"
	"testing"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func (e *auditEnv) logN(tenant *models.Tenant, n int, label string) {
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			e.audit.Log(e.ctx, nil, models.AuditEntry{Action: models.AuditJobRun, ActorName: "System", ActorRole: "system", TenantID: tenant.ID, TargetLabel: label, Note: "n"})
		}(i)
	}
	wg.Wait()
}

func reportOf(t *testing.T, e *auditEnv, chain string) models.ChainReport {
	t.Helper()
	reps, _, err := e.audit.VerifyChains(e.ctx, chain)
	if err != nil || len(reps) != 1 {
		t.Fatalf("verify %s: %v %v", chain, reps, err)
	}
	return reps[0]
}

func TestAuditChainSurvivesConcurrentWritersAndStaysPerMunicipality(t *testing.T) {
	e := newAuditEnv(t)
	e.logN(e.tenantA, 25, "a")
	e.logN(e.tenantB, 10, "b")
	e.audit.Log(e.ctx, nil, models.AuditEntry{Action: models.AuditJobRun, ActorName: "System", ActorRole: "system", Note: "platform"})
	a := reportOf(t, e, e.tenantA.ID.Hex())
	if len(a.Problems) != 0 || a.Checked < 25 || a.LastSeq-a.FirstSeq+1 != int64(a.Checked) {
		t.Errorf("tenant A chain: %+v", a)
	}
	if b := reportOf(t, e, e.tenantB.ID.Hex()); len(b.Problems) != 0 || b.Checked < 10 {
		t.Errorf("tenant B chain: %+v", b)
	}
	if p := reportOf(t, e, models.PlatformChain); len(p.Problems) != 0 || p.Checked < 1 {
		t.Errorf("platform chain: %+v", p)
	}
	// every entry of tenant A carries A's chain, no matter which writer wrote it
	if n := e.countIn("audit_logs", bson.M{"tenant_id": e.tenantA.ID, "chain": bson.M{"$ne": e.tenantA.ID.Hex()}}); n != 0 {
		t.Errorf("%d entries of tenant A sit in another chain", n)
	}
}

func TestAuditChainDetectsChangedAndRemovedEntries(t *testing.T) {
	e := newAuditEnv(t)
	e.logN(e.tenantA, 3, "x") // some entries may exist already from the fixtures
	chain := e.tenantA.ID.Hex()
	base := reportOf(t, e, chain)
	if len(base.Problems) != 0 {
		t.Fatalf("a fresh chain is broken: %+v", base)
	}
	e.logN(e.tenantA, 8, "y")
	rep := reportOf(t, e, chain)
	mid := rep.LastSeq - 4

	// 1. someone edits the note of an entry directly in the database
	if _, err := e.db.Collection("audit_logs").UpdateOne(e.ctx, bson.M{"chain": chain, "seq": mid}, bson.M{"$set": bson.M{"note": "innocent"}}); err != nil {
		t.Fatal(err)
	}
	r := reportOf(t, e, chain)
	if len(r.Problems) == 0 || !strings.Contains(strings.Join(r.Problems, " "), "was changed") {
		t.Errorf("an edited entry went unnoticed: %+v", r)
	}
	// put it back: the chain is whole again (the hash covers the original note)
	if _, err := e.db.Collection("audit_logs").UpdateOne(e.ctx, bson.M{"chain": chain, "seq": mid}, bson.M{"$set": bson.M{"note": "n"}}); err != nil {
		t.Fatal(err)
	}
	if r := reportOf(t, e, chain); len(r.Problems) != 0 {
		t.Fatalf("restoring the note did not heal the chain: %+v", r)
	}

	// 2. an entry in the middle is deleted
	if _, err := e.db.Collection("audit_logs").DeleteOne(e.ctx, bson.M{"chain": chain, "seq": mid}); err != nil {
		t.Fatal(err)
	}
	if r := reportOf(t, e, chain); len(r.Problems) == 0 || !strings.Contains(strings.Join(r.Problems, " "), "missing") {
		t.Errorf("a deleted entry went unnoticed: %+v", r)
	}

	// 3. the oldest entries expiring (retention) is NOT a break
	e2 := newAuditEnv(t)
	e2.logN(e2.tenantA, 6, "z")
	first := reportOf(t, e2, e2.tenantA.ID.Hex()).FirstSeq
	if _, err := e2.db.Collection("audit_logs").DeleteMany(e2.ctx, bson.M{"chain": e2.tenantA.ID.Hex(), "seq": bson.M{"$lt": first + 3}}); err != nil {
		t.Fatal(err)
	}
	if r := reportOf(t, e2, e2.tenantA.ID.Hex()); len(r.Problems) != 0 {
		t.Errorf("expiry of the oldest entries was reported as tampering: %+v", r)
	}
	// 4. the newest entry removed is invisible to the chain itself, but a later write continues from the surviving end without a gap
	// (what was removed is still gone: that is why the audit repository has no delete and the database user should not be allowed one)
}

func TestEveryAuditActionUsedIsDeclared(t *testing.T) {
	e := newAuditEnv(t)
	e.logN(e.tenantA, 1, "q")
	var rows []bson.M
	cur, err := e.db.Collection("audit_logs").Find(e.ctx, bson.M{})
	if err != nil {
		t.Fatal(err)
	}
	if err := cur.All(e.ctx, &rows); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if a, _ := r["action"].(string); !models.AuditActions[a] {
			t.Errorf("the trail holds an action that is not declared in models.AuditActions: %q", a)
		}
	}
}
