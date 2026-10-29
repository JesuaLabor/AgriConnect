package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func exportQuery() models.AuditQuery {
	d := time.Now().In(phtZone)
	return models.AuditQuery{From: d.AddDate(0, 0, -1).Format("2006-01-02"), To: d.AddDate(0, 0, 1).Format("2006-01-02")}
}

// export runs a full export as u and returns the parsed rows (header first).
func (e *auditEnv) export(u *models.User, q models.AuditQuery) ([][]string, *AuditExport, string) {
	e.t.Helper()
	exp, err := e.audit.PrepareExport(e.ctx, u.ID.Hex(), q)
	if err != nil {
		e.t.Fatalf("prepare export as %s: %v", u.Email, err)
	}
	var buf bytes.Buffer
	if err := exp.Write(e.ctx, &buf); err != nil {
		e.t.Fatal(err)
	}
	raw := buf.String()
	if !strings.HasPrefix(raw, "\xEF\xBB\xBF") {
		e.t.Fatal("missing BOM")
	}
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(raw, "\xEF\xBB\xBF"))).ReadAll()
	if err != nil {
		e.t.Fatalf("not valid CSV: %v\n%s", err, raw)
	}
	return rows, exp, raw
}

func column(rows [][]string, name string) int {
	for i, h := range rows[0] {
		if h == name {
			return i
		}
	}
	return -1
}

func TestAuditExportAuthorizationAndRange(t *testing.T) {
	e := newAuditEnv(t)
	q := exportQuery()
	noView := e.staffWith(e.tenantA, "nv@x.com", models.PermPricesRecord)
	for _, u := range []*models.User{noView, e.farmerA, e.noRegion} {
		_, err := e.audit.PrepareExport(e.ctx, u.ID.Hex(), q)
		if u == e.noRegion {
			// staff with every permission but no tenant: nothing to export, and nothing leaks
			if err != nil {
				t.Errorf("tenantless staff: %v", err)
			}
			rows, _, _ := e.export(u, q)
			if len(rows) != 1 {
				t.Errorf("tenantless staff exported %d rows", len(rows)-1)
			}
			continue
		}
		if !errors.Is(err, ErrAuditForbidden) {
			t.Errorf("%s: err = %v, want forbidden", u.Email, err)
		}
	}
	if e.count(models.AuditExport, models.AuditOutcomeDenied) != 2 {
		t.Errorf("denied exports logged = %d, want 2", e.count(models.AuditExport, models.AuditOutcomeDenied))
	}

	for name, bad := range map[string]models.AuditQuery{
		"no dates":      {},
		"no from":       {To: q.To},
		"no to":         {From: q.From},
		"garbage":       {From: "yesterday", To: q.To},
		"reversed":      {From: q.To, To: q.From},
		"too long":      {From: "2025-01-01", To: "2026-06-01"},
		"bad action":    {From: q.From, To: q.To, Action: "x;y"},
		"bad tenant id": {From: q.From, To: q.To, TenantID: "zzz"},
	} {
		if _, err := e.audit.PrepareExport(e.ctx, e.super.ID.Hex(), bad); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := e.audit.PrepareExport(e.ctx, e.super.ID.Hex(), models.AuditQuery{From: "2025-01-01", To: "2026-01-01"}); err != nil {
		t.Errorf("exactly one year refused: %v", err)
	}
}

func TestAuditExportIsTenantScoped(t *testing.T) {
	e := newAuditEnv(t)
	e.audit.Log(e.ctx, e.staffA, models.AuditEntry{Action: models.AuditProgramCreate, TargetLabel: "A-event"})
	e.audit.Log(e.ctx, e.staffB, models.AuditEntry{Action: models.AuditProgramCreate, TargetLabel: "B-event"})
	e.audit.Log(e.ctx, e.super, models.AuditEntry{Action: models.AuditTenantStatus, TargetLabel: "platform-event"})

	rows, exp, _ := e.export(e.staffA, exportQuery())
	all := fmt.Sprint(rows)
	if !strings.Contains(all, "A-event") || strings.Contains(all, "B-event") || strings.Contains(all, "platform-event") {
		t.Errorf("tenant A export: %v", rows)
	}
	if exp.Rows != len(rows)-1 || !strings.Contains(exp.Filename, "malaybalay-city") {
		t.Errorf("rows %d vs %d, filename %q", exp.Rows, len(rows)-1, exp.Filename)
	}
	rows, _, _ = e.export(e.super, exportQuery())
	all = fmt.Sprint(rows)
	if !strings.Contains(all, "A-event") || !strings.Contains(all, "B-event") || !strings.Contains(all, "platform-event") {
		t.Errorf("platform admin export lacks entries: %v", rows)
	}
	// The platform admin can narrow to one tenant; a tenant cannot widen its own scope with filters.
	q := exportQuery()
	q.TenantID = e.tenantB.ID.Hex()
	if all = fmt.Sprint(func() [][]string { r, _, _ := e.export(e.super, q); return r }()); strings.Contains(all, "A-event") || !strings.Contains(all, "B-event") {
		t.Errorf("tenant filter: %s", all)
	}
	q = exportQuery()
	q.TenantID, q.Municipality = e.tenantB.ID.Hex(), "Valencia"
	rows, _, _ = e.export(e.staffA, q)
	if strings.Contains(fmt.Sprint(rows), "B-event") {
		t.Error("a tenant widened its scope with filters")
	}
}

func TestAuditExportCSVFormat(t *testing.T) {
	e := newAuditEnv(t)
	for _, evil := range []string{"=HYPERLINK(\"http://x\")", "+1+1", "-2+3", "@SUM(A1)", "\t=1", "\r=1"} {
		e.audit.Log(e.ctx, e.staffA, models.AuditEntry{Action: models.AuditProgramCreate, TargetLabel: evil, Note: "line one\nline two, with \"quotes\""})
	}
	e.audit.Log(e.ctx, e.staffA, models.AuditEntry{Action: models.AuditPriceUpdate, TargetLabel: "ok", Changes: map[string][2]string{"price": {"20.00", "25.00"}, "unit": {"kg", "sack"}}})
	rows, _, raw := e.export(e.staffA, exportQuery())
	if !strings.Contains(raw, "\r\n") || strings.Contains(strings.ReplaceAll(raw, "\r\n", ""), "\r\n") {
		t.Error("line ends are not CRLF")
	}
	if strings.Join(rows[0], ",") != strings.Join(auditExportHeader, ",") {
		t.Errorf("header: %v", rows[0])
	}
	target, note, changes, ts := column(rows, "target"), column(rows, "note"), column(rows, "changes"), column(rows, "timestamp")
	safe := 0
	for _, r := range rows[1:] {
		if strings.ContainsAny(r[target][:1], "=+-@\t\r") {
			t.Errorf("unprotected cell %q", r[target])
		}
		if strings.HasPrefix(r[target], "'") {
			safe++
		}
		if r[target] != "ok" && r[note] != "line one\nline two, with \"quotes\"" && r[note] != "" {
			t.Errorf("note not preserved: %q", r[note])
		}
		if r[changes] != "" && r[changes] != "price: 20.00 -> 25.00; unit: kg -> sack" {
			t.Errorf("changes: %q", r[changes])
		}
		if !strings.HasSuffix(r[ts], "+08:00") {
			t.Errorf("timestamp not in Philippine time: %q", r[ts])
		}
	}
	if safe != 6 {
		t.Errorf("%d protected cells, want 6", safe)
	}
	for _, in := range []string{"=a", "+a", "-a", "@a", "\ta", "\ra"} {
		if got := csvSafe(in); got != "'"+in {
			t.Errorf("csvSafe(%q) = %q", in, got)
		}
	}
	for _, in := range []string{"", "a", "a=b", "12", "x-y"} {
		if csvSafe(in) != in {
			t.Errorf("csvSafe changed %q", in)
		}
	}
}

type failWriter struct{ n int }

func (f *failWriter) Write(p []byte) (int, error) {
	if f.n <= 0 {
		return 0, errors.New("client went away")
	}
	f.n--
	return len(p), nil
}

func TestAuditExportIsAudited(t *testing.T) {
	e := newAuditEnv(t)
	e.audit.Log(e.ctx, e.staffA, models.AuditEntry{Action: models.AuditProgramCreate, TargetLabel: "one"})
	q := exportQuery()
	q.Action = "program.*"
	_, exp, _ := e.export(e.staffA, q)
	got := e.list(e.staffA, models.AuditQuery{Action: models.AuditExport})
	if len(got) != 1 || !strings.Contains(got[0].Note, "1 rows") || !strings.Contains(got[0].Note, "action=program.*") || got[0].ActorID != e.staffA.ID {
		t.Errorf("export audit entry: %+v (exp rows %d)", got, exp.Rows)
	}
	// A write that fails midway is recorded as failed.
	exp2, err := e.audit.PrepareExport(e.ctx, e.staffA.ID.Hex(), exportQuery())
	if err != nil {
		t.Fatal(err)
	}
	if err := exp2.Write(e.ctx, &failWriter{n: 1}); err == nil {
		t.Error("write error swallowed")
	}
	if e.count(models.AuditExport, models.AuditOutcomeFailed) != 1 {
		t.Error("failed export not recorded")
	}
	// Another tenant never sees the export event of tenant A.
	if got := e.list(e.staffB, models.AuditQuery{Action: models.AuditExport}); len(got) != 0 {
		t.Errorf("tenant B sees tenant A's export entries: %+v", got)
	}
}

func TestAuditExportRowCap(t *testing.T) {
	e := newAuditEnv(t)
	docs := make([]interface{}, auditExportMaxRows+1)
	now := time.Now().UTC()
	for i := range docs {
		docs[i] = bson.M{"ts": now.Add(time.Duration(i) * time.Millisecond), "actor_name": "bulk", "actor_role": "lgu_staff", "action": "program.create", "outcome": "success", "tenant_id": e.tenantA.ID, "target_label": "cap"}
	}
	if _, err := e.db.Collection("audit_logs").InsertMany(e.ctx, docs); err != nil {
		t.Fatal(err)
	}
	rows, exp, _ := e.export(e.staffA, exportQuery())
	if !exp.Truncated || exp.Rows != auditExportMaxRows || len(rows) != 1+auditExportMaxRows+1 {
		t.Fatalf("truncated=%v rows=%d csv rows=%d", exp.Truncated, exp.Rows, len(rows))
	}
	if last := rows[len(rows)-1]; last[column(rows, "action")] != "TRUNCATED" || !strings.Contains(last[column(rows, "note")], "shorter date range") {
		t.Errorf("last row: %v", last)
	}
	// Oldest first.
	if rows[1][column(rows, "timestamp")] > rows[2][column(rows, "timestamp")] {
		t.Error("rows are not oldest first")
	}
}

func TestAuditRetentionIndexFollowsConfig(t *testing.T) {
	e := newAuditEnv(t)
	ttl := func() (int32, bool) {
		specs, err := e.db.Collection("audit_logs").Indexes().ListSpecifications(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, sp := range specs {
			if sp.Name == "ts_ttl" {
				if sp.ExpireAfterSeconds == nil {
					t.Fatal("ttl index without expiry")
				}
				return *sp.ExpireAfterSeconds, true
			}
		}
		return 0, false
	}
	if _, ok := ttl(); ok {
		t.Fatal("retention 0 must not create a TTL index")
	}
	repository.NewAuditRepository(e.db, 30)
	if s, ok := ttl(); !ok || s != 30*86400 {
		t.Errorf("30 days: %d %v", s, ok)
	}
	repository.NewAuditRepository(e.db, 90) // a changed value must apply, not be ignored
	if s, ok := ttl(); !ok || s != 90*86400 {
		t.Errorf("changed to 90 days: %d %v", s, ok)
	}
	if r := repository.NewAuditRepository(e.db, 90); r.RetentionDays() != 90 {
		t.Error("RetentionDays")
	}
	repository.NewAuditRepository(e.db, 0)
	if _, ok := ttl(); ok {
		t.Error("retention 0 must remove the TTL index (keep forever)")
	}
	// The list tells the page how long entries are kept.
	repo := repository.NewAuditRepository(e.db, 45)
	svc := NewAuditService(repo, e.users)
	page, err := svc.List(e.ctx, e.super.ID.Hex(), models.AuditQuery{})
	if err != nil || page.RetentionDays != 45 {
		t.Errorf("list retention: %+v %v", page, err)
	}
	repository.NewAuditRepository(e.db, 0)
}
