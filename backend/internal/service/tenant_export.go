package service

import (
	"archive/zip"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	tenantExportMaxRows = 50_000
	// exportWindowAfterCancel is how long the Platform Admin may still export a cancelled tenant's data.
	exportWindowAfterCancel = 30 * 24 * time.Hour
)

// ExportService builds a tenant's data export: a zip of CSV files.
type ExportService struct {
	ts      *TenantService
	repo    *repository.ExportRepository
	invoice *repository.InvoiceRepository
	audit   *AuditService
	now     func() time.Time
}

// NewExportService creates an ExportService.
func NewExportService(ts *TenantService, repo *repository.ExportRepository, invoices *repository.InvoiceRepository, audit *AuditService) *ExportService {
	return &ExportService{ts: ts, repo: repo, invoice: invoices, audit: audit, now: time.Now}
}

// TenantExport is a validated export that has not been written yet.
type TenantExport struct {
	Filename string

	svc    *ExportService
	actor  *models.User
	tenant *models.Tenant
}

// PrepareTenantExport checks who may export which tenant. A Municipal/City Admin exports their own tenant (tenantID is
// ignored); the Platform Admin names the tenant, also for 30 days after it was cancelled. Staff and members never can.
// A refused attempt is audited.
func (s *ExportService) PrepareTenantExport(ctx context.Context, actorID, tenantID string) (*TenantExport, error) {
	actor, err := s.ts.loadActor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	var t *models.Tenant
	if actor.Role == models.RoleSuperAdmin {
		if t, err = s.ts.tenantByID(ctx, tenantID); err != nil {
			return nil, err
		}
	} else {
		if actor.TenantID.IsZero() {
			return nil, ErrForbidden
		}
		if t, err = s.ts.tenants.FindByID(ctx, actor.TenantID); err != nil {
			return nil, err
		}
	}
	if err := authorize(actor, t.ID, models.PermDataExport); err != nil {
		e := s.ts.tenantAudit(t, models.AuditTenantExport)
		e.Outcome = models.AuditOutcomeDenied
		s.audit.Log(ctx, actor, e)
		return nil, err
	}
	if t.Status == models.TenantCancelled && t.SuspendedAt != nil && s.now().After(t.SuspendedAt.Add(exportWindowAfterCancel)) {
		return nil, errors.New("the 30 days after cancellation, during which the data can be exported, have passed")
	}
	return &TenantExport{Filename: fmt.Sprintf("%s-data-%s.zip", fileSlug(t.Name), s.now().In(phtZone).Format("2006-01-02")), svc: s, actor: actor, tenant: t}, nil
}

type csvFile struct {
	name   string
	header []string
}

// Write streams the zip: one CSV per kind of record (UTF-8 with BOM for Excel, formula-safe cells), a README, and records the
// export in the audit trail with the row counts. Nothing is held in memory beyond one row.
func (e *TenantExport) Write(ctx context.Context, w io.Writer) (err error) {
	counts := map[string]int{}
	truncated := []string{}
	defer func() {
		note := fmt.Sprintf("%d users, %d programs, %d applications, %d prices, %d audit entries, %d invoices", counts["users"], counts["programs"], counts["applications"], counts["prices"], counts["audit"], counts["invoices"])
		entry := e.svc.ts.tenantAudit(e.tenant, models.AuditTenantExport)
		entry.Note = note
		if len(truncated) > 0 {
			entry.Note += "; truncated at the row cap: " + strings.Join(truncated, ", ")
		}
		if err != nil {
			entry.Outcome = models.AuditOutcomeFailed
		}
		e.svc.audit.Log(ctx, e.actor, entry)
	}()

	zw := zip.NewWriter(w)
	// file starts a CSV inside the zip and returns its writer.
	file := func(f csvFile) (*csv.Writer, error) {
		fw, err := zw.Create(f.name)
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(fw, "\xEF\xBB\xBF"); err != nil {
			return nil, err
		}
		cw := csv.NewWriter(fw)
		cw.UseCRLF = true
		return cw, cw.Write(f.header)
	}
	row := func(cw *csv.Writer, cells ...string) error {
		for i := range cells {
			cells[i] = csvSafe(cells[i])
		}
		return cw.Write(cells)
	}
	finish := func(cw *csv.Writer, key string) error {
		if counts[key] >= tenantExportMaxRows {
			truncated = append(truncated, key)
		}
		cw.Flush()
		return cw.Error()
	}
	day := func(t time.Time) string { return t.In(phtZone).Format("2006-01-02 15:04") }
	tid := e.tenant.ID

	// users
	cw, err := file(csvFile{"users.csv", []string{"email", "first_name", "last_name", "role", "status", "position", "phone", "region", "province", "municipality", "barangay", "invite_pending", "created_at"}})
	if err != nil {
		return err
	}
	if err = e.svc.repo.Users(ctx, tid, tenantExportMaxRows, func(u models.User) error {
		counts["users"]++
		return row(cw, u.Email, u.FirstName, u.LastName, string(u.Role), u.Status, u.Position, u.Phone, u.Region, u.Province, u.Municipality, u.Barangay, strconv.FormatBool(u.MustSetPassword), day(u.CreatedAt))
	}); err != nil {
		return err
	}
	if err = finish(cw, "users"); err != nil {
		return err
	}

	// programs
	if cw, err = file(csvFile{"programs.csv", []string{"title", "type", "status", "agency", "region", "province", "municipality", "deadline", "list_file", "created_at"}}); err != nil {
		return err
	}
	titles := map[bson.ObjectID]string{}
	if err = e.svc.repo.Programs(ctx, tid, tenantExportMaxRows, func(p models.Program) error {
		counts["programs"]++
		titles[p.ID] = p.Title
		list := ""
		if p.ListFile != nil {
			list = p.ListFile.FileName
		}
		return row(cw, p.Title, string(p.Type), string(p.Status), p.Agency, p.Region, p.Province, p.Municipality, p.Deadline.In(phtZone).Format("2006-01-02"), list, day(p.CreatedAt))
	}); err != nil {
		return err
	}
	if err = finish(cw, "programs"); err != nil {
		return err
	}

	// applications (metadata only: the uploaded documents are not part of the export)
	if cw, err = file(csvFile{"applications.csv", []string{"program", "applicant", "phone", "region", "province", "municipality", "farm_size_hectares", "crops", "rsbsa_number", "status", "remarks", "submitted_at"}}); err != nil {
		return err
	}
	if err = e.svc.repo.Applications(ctx, tid, tenantExportMaxRows, func(a models.ProgramApplication) error {
		counts["applications"]++
		return row(cw, titles[a.ProgramID], a.FarmerName, a.FarmerPhone, a.FarmerRegion, a.FarmerProvince, a.FarmerMunicipality,
			strconv.FormatFloat(a.FarmSizeHectares, 'f', -1, 64), strings.Join(a.CropsGrown, "; "), a.RSBSANumber, string(a.Status), a.Remarks, day(a.SubmittedAt))
	}); err != nil {
		return err
	}
	if err = finish(cw, "applications"); err != nil {
		return err
	}

	// prices
	if cw, err = file(csvFile{"prices.csv", []string{"crop", "category", "unit", "price", "region", "market", "source", "recorded_at", "edited", "original_price", "deleted", "delete_reason"}}); err != nil {
		return err
	}
	if err = e.svc.repo.Prices(ctx, tid, tenantExportMaxRows, func(p models.MarketPrice) error {
		counts["prices"]++
		orig := ""
		if p.OriginalPrice != nil {
			orig = strconv.FormatFloat(*p.OriginalPrice, 'f', -1, 64)
		}
		return row(cw, p.CropName, p.Category, p.Unit, strconv.FormatFloat(p.Price, 'f', -1, 64), p.Region, p.MarketLocation, p.Source, day(p.RecordedAt),
			strconv.FormatBool(p.Edited), orig, strconv.FormatBool(p.DeletedAt != nil), p.DeleteReason)
	}); err != nil {
		return err
	}
	if err = finish(cw, "prices"); err != nil {
		return err
	}

	// audit trail (the entries that carry this tenant's ID)
	if cw, err = file(csvFile{"audit.csv", auditExportHeader}); err != nil {
		return err
	}
	if err = e.svc.audit.repo.Stream(ctx, bson.M{"tenant_id": tid}, tenantExportMaxRows, func(a models.AuditEntry) error {
		counts["audit"]++
		return row(cw, a.Timestamp.In(phtZone).Format(time.RFC3339), a.ActorName, a.ActorRole, a.ActorPosition, a.Action, a.Outcome,
			a.TargetType, a.TargetLabel, e.tenant.Name, a.Region, a.Province, a.Municipality, formatChanges(a.Changes), a.Note, a.IP, a.RequestID)
	}); err != nil {
		return err
	}
	if err = finish(cw, "audit"); err != nil {
		return err
	}

	// subscription and invoices (drafts are the platform's, not the tenant's)
	if cw, err = file(csvFile{"subscription.csv", []string{"plan", "plan_code", "billing_cycle", "status", "seat_limit", "current_period_end", "trial_ends_at"}}); err != nil {
		return err
	}
	s := e.tenant
	end, trial := "", ""
	if s.CurrentPeriodEnd != nil {
		end = day(*s.CurrentPeriodEnd)
	}
	if s.TrialEndsAt != nil {
		trial = day(*s.TrialEndsAt)
	}
	if err = row(cw, s.Plan, s.PlanCode, s.BillingCycle, s.Status, strconv.Itoa(s.SeatLimit), end, trial); err != nil {
		return err
	}
	if err = finish(cw, "subscription"); err != nil {
		return err
	}
	if cw, err = file(csvFile{"invoices.csv", []string{"number", "status", "plan", "cycle", "period_start", "period_end", "subtotal_php", "tax_php", "total_php", "po_number", "issued_at", "due_at", "paid_at", "payment_method", "payment_reference"}}); err != nil {
		return err
	}
	invs, err := e.svc.invoice.List(ctx, bson.M{"tenant_id": tid, "status": bson.M{"$ne": models.InvoiceDraft}}, tenantExportMaxRows)
	if err != nil {
		return err
	}
	peso := func(c int64) string { return fmt.Sprintf("%d.%02d", c/100, c%100) }
	opt := func(t *time.Time) string {
		if t == nil {
			return ""
		}
		return day(*t)
	}
	for _, inv := range invs {
		counts["invoices"]++
		method, ref := "", ""
		if inv.Payment != nil {
			method, ref = inv.Payment.Method, inv.Payment.Reference
		}
		if err = row(cw, inv.Number, inv.Status, inv.PlanName, inv.Cycle, day(inv.PeriodStart), day(inv.PeriodEnd), peso(inv.Subtotal), peso(inv.Tax), peso(inv.Total),
			inv.PONumber, opt(inv.IssuedAt), opt(inv.DueAt), opt(inv.PaidAt), method, ref); err != nil {
			return err
		}
	}
	if err = finish(cw, "invoices"); err != nil {
		return err
	}

	// README
	fw, err := zw.Create("README.txt")
	if err != nil {
		return err
	}
	readme := fmt.Sprintf(`Data export of %s
Exported on %s by %s.

Files (CSV, UTF-8 with a byte-order mark so Excel opens the accents correctly):
  users.csv          staff and members of this municipality or city (no passwords, no payment accounts)
  programs.csv       government programs published by this tenant
  applications.csv   applications reviewed by this tenant (details only; uploaded documents and beneficiary PDFs are not included)
  prices.csv         market prices recorded by this tenant's staff, deleted records marked
  audit.csv          the audit trail entries of this tenant
  subscription.csv   the plan and dates
  invoices.csv       billing statements (not official receipts), amounts in PHP

Times are Philippine time. Each file holds at most %d rows (the oldest first)%s.
`, e.tenant.Name, day(e.svc.now()), e.actor.Email, tenantExportMaxRows, truncationNote(truncated))
	if _, err = io.WriteString(fw, readme); err != nil {
		return err
	}
	return zw.Close()
}

func truncationNote(files []string) string {
	if len(files) == 0 {
		return ""
	}
	return "; these files reached the cap and are incomplete: " + strings.Join(files, ", ")
}
