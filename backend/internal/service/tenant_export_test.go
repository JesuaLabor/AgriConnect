package service

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func (b *billingEnv) exporter() *ExportService {
	return NewExportService(b.tsvc, repository.NewExportRepository(b.db), repository.NewInvoiceRepository(b.db), b.audit)
}

// unzip returns the files of an export with their text.
func unzip(t *testing.T, data []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		out[f.Name] = string(b)
	}
	return out
}

func rowsOf(t *testing.T, file string) [][]string {
	t.Helper()
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(file, "\xEF\xBB\xBF"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func (b *billingEnv) export(actor *models.User, tenant *models.Tenant) (map[string]string, error) {
	b.t.Helper()
	x, err := b.exporter().PrepareTenantExport(b.ctx, actor.ID.Hex(), tenant.ID.Hex())
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := x.Write(b.ctx, &buf); err != nil {
		b.t.Fatal(err)
	}
	return unzip(b.t, buf.Bytes()), nil
}

func TestTenantExportIsScopedSafeAndAudited(t *testing.T) {
	b := newBillingEnv(t, true)
	adminA := b.adminOf(b.tenantA, "ta@x.com")
	b.adminOf(b.tenantB, "tb@x.com")
	now := time.Now()
	insert := func(coll string, doc bson.M) {
		doc["created_at"] = now
		if _, err := b.db.Collection(coll).InsertOne(b.ctx, doc); err != nil {
			t.Fatal(err)
		}
	}
	insert("government_programs", bson.M{"title": "=HYPERLINK(\"http://evil\")", "tenant_id": b.tenantA.ID, "status": "open", "deadline": now})
	insert("government_programs", bson.M{"title": "Program of B", "tenant_id": b.tenantB.ID, "status": "open", "deadline": now})
	insert("market_prices", bson.M{"crop_name": "Rice A", "price": 41.5, "tenant_id": b.tenantA.ID, "recorded_at": now, "deleted_at": now, "delete_reason": "typo"})
	insert("market_prices", bson.M{"crop_name": "Rice B", "price": 55.0, "tenant_id": b.tenantB.ID, "recorded_at": now})
	insert("program_applications", bson.M{"farmer_name": "Applicant A", "tenant_id": b.tenantA.ID, "status": "submitted", "submitted_at": now})
	b.assign(b.tenantA, "standard", "monthly")
	draft, _ := b.bs.CreateInvoice(b.ctx, b.sup(), b.tenantA.ID.Hex(), models.InvoiceRequest{})
	if _, err := b.bs.CreateInvoice(b.ctx, b.sup(), b.tenantA.ID.Hex(), models.InvoiceRequest{}); err != nil {
		t.Fatal(err)
	}
	issued, _ := b.bs.IssueInvoice(b.ctx, b.sup(), draft.ID.Hex())

	// who may
	for who, u := range map[string]*models.User{"staff": b.staffA, "full-permission staff": b.staffA2, "farmer": b.farmerA, "tenant-less staff": b.noRegion} {
		if _, err := b.exporter().PrepareTenantExport(b.ctx, u.ID.Hex(), b.tenantA.ID.Hex()); err == nil || !strings.HasPrefix(err.Error(), "unauthorized to ") {
			t.Errorf("%s: %v", who, err)
		}
	}
	if b.count(models.AuditTenantExport, models.AuditOutcomeDenied) != 2 /* both staff; the pending farmer and the tenant-less staff fail earlier */ {
		t.Error("refused exports not audited")
	}

	// a tenant admin gets their own tenant, whatever tenant they name
	files, err := b.export(adminA, b.tenantB)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"users.csv", "programs.csv", "applications.csv", "prices.csv", "audit.csv", "subscription.csv", "invoices.csv", "README.txt"} {
		if _, ok := files[name]; !ok {
			t.Errorf("%s missing", name)
		}
	}
	all := strings.Join([]string{files["users.csv"], files["programs.csv"], files["prices.csv"], files["applications.csv"]}, "\n")
	for _, other := range []string{"fb@x.com", "sb@x.com", "Program of B", "Rice B"} {
		if strings.Contains(all, other) {
			t.Errorf("the export of A contains %q of B", other)
		}
	}
	users := rowsOf(t, files["users.csv"])
	emails := map[string]bool{}
	for _, r := range users[1:] {
		emails[r[0]] = true
	}
	if !emails["sa@x.com"] || !emails["sa2@x.com"] || !emails["fa@x.com"] || !emails["ta@x.com"] || len(emails) != 4 {
		t.Errorf("users: %v", emails)
	}
	if strings.Contains(files["users.csv"], "password") || strings.Contains(files["users.csv"], "$2") {
		t.Error("users.csv leaks password data")
	}
	if !strings.HasPrefix(files["users.csv"], "\xEF\xBB\xBF") {
		t.Error("no BOM")
	}
	if p := rowsOf(t, files["programs.csv"]); len(p) != 2 || !strings.HasPrefix(p[1][0], "'=") {
		t.Errorf("programs (formula must be neutralised): %v", p)
	}
	if p := rowsOf(t, files["prices.csv"]); len(p) != 2 || p[1][0] != "Rice A" || p[1][10] != "true" || p[1][11] != "typo" {
		t.Errorf("prices: %v", p)
	}
	if a := rowsOf(t, files["applications.csv"]); len(a) != 2 || a[1][1] != "Applicant A" {
		t.Errorf("applications: %v", a)
	}
	if s := rowsOf(t, files["subscription.csv"]); len(s) != 2 || s[1][1] != "standard" {
		t.Errorf("subscription: %v", s)
	}
	inv := rowsOf(t, files["invoices.csv"])
	if len(inv) != 2 || inv[1][0] != issued.Number || inv[1][8] != "5000.00" { // the second invoice is still a draft: not exported
		t.Errorf("invoices: %v", inv)
	}
	if !strings.Contains(files["README.txt"], b.tenantA.Name) || !strings.Contains(files["README.txt"], "ta@x.com") {
		t.Errorf("README: %s", files["README.txt"])
	}
	if got := b.count(models.AuditTenantExport, models.AuditOutcomeSuccess); got != 1 {
		t.Errorf("tenant.export audited %d times", got)
	}
	var last models.AuditEntry
	if err := b.db.Collection("audit_logs").FindOne(b.ctx, bson.M{"action": models.AuditTenantExport, "outcome": "success"}).Decode(&last); err != nil || last.TenantID != b.tenantA.ID || !strings.Contains(last.Note, "4 users") {
		t.Errorf("audit entry: %+v %v", last, err)
	}

	// the Platform Admin exports any tenant by ID; an unknown tenant is not found
	if f, err := b.export(b.super, b.tenantB); err != nil || !strings.Contains(f["users.csv"], "fb@x.com") || strings.Contains(f["users.csv"], "fa@x.com") {
		t.Errorf("platform export of B: %v", err)
	}
	if _, err := b.exporter().PrepareTenantExport(b.ctx, b.sup(), "not-an-id"); err == nil {
		t.Error("export of an invalid tenant")
	}
	// the other tenant's admin cannot reach A by naming it
	adminB, _ := b.users.FindByEmail(b.ctx, "tb@x.com")
	if f, _ := b.export(adminB, b.tenantA); strings.Contains(f["users.csv"], "fa@x.com") || strings.Contains(f["users.csv"], "sa@x.com") {
		t.Error("B's admin exported A")
	}

	// after cancellation the window is 30 days
	ex := b.exporter()
	if _, err := b.tsvc.SetTenantStatus(b.ctx, b.sup(), b.tenantB.ID.Hex(), models.TenantStatusRequest{Status: models.TenantCancelled}); err != nil {
		t.Fatal(err)
	}
	if _, err := ex.PrepareTenantExport(b.ctx, b.sup(), b.tenantB.ID.Hex()); err != nil {
		t.Errorf("inside the window: %v", err)
	}
	b.setTenant(b.tenantB, bson.M{"suspended_at": now.AddDate(0, 0, -31)})
	if _, err := ex.PrepareTenantExport(b.ctx, b.sup(), b.tenantB.ID.Hex()); err == nil {
		t.Error("export after the window")
	}
}

func TestBillingAndExportPermissionsAreAdminOnly(t *testing.T) {
	for _, p := range []string{models.PermBillingView, models.PermDataExport} {
		if _, ok := models.NormalizePermissions([]string{p}); ok {
			t.Errorf("%s can be assigned to staff", p)
		}
		for name, preset := range models.PermissionPresets {
			for _, q := range preset {
				if q == p {
					t.Errorf("preset %s grants %s", name, p)
				}
			}
		}
	}
}
