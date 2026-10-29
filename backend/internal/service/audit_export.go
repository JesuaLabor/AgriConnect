package service

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	auditExportMaxRows = 50_000
	auditExportMaxDays = 366
)

var auditExportHeader = []string{
	"timestamp", "actor", "role", "position", "action", "outcome", "target_type", "target",
	"tenant", "region", "province", "municipality", "changes", "note", "ip", "request_id",
}

// csvSafe stops a spreadsheet from running a formula: names, notes and targets are typed by users and the file is
// opened in Excel by officials. A cell that starts with = + - @ tab or CR gets a leading apostrophe.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// AuditExport is a validated CSV export that has not been written yet. Nothing about the request can fail after
// PrepareExport returns, except the writing itself.
type AuditExport struct {
	Filename  string
	Rows      int  // entries that match (at most auditExportMaxRows)
	Truncated bool // more entries match than the row cap

	svc    *AuditService
	actor  *models.User
	filter bson.M
	note   string
}

// PrepareExport checks who may export and what, and counts the rows, so the HTTP handler can still answer with a clear
// error before it starts streaming. A date range is required and limited, and the export has its own audit entry.
func (s *AuditService) PrepareExport(ctx context.Context, requesterID string, q models.AuditQuery) (*AuditExport, error) {
	actor, err := s.requester(ctx, requesterID)
	if err != nil {
		return nil, err
	}
	conds, empty, err := s.filterConds(ctx, actor, q)
	if err != nil {
		if errors.Is(err, ErrAuditForbidden) {
			s.Log(ctx, actor, models.AuditEntry{Action: models.AuditExport, Outcome: models.AuditOutcomeDenied, TargetType: "audit", TargetLabel: "CSV export"})
		}
		return nil, err
	}
	if q.From == "" || q.To == "" {
		return nil, errors.New("choose a date range (from and to) to export")
	}
	from, err1 := time.ParseInLocation("2006-01-02", q.From, phtZone)
	to, err2 := time.ParseInLocation("2006-01-02", q.To, phtZone)
	if err1 != nil || err2 != nil {
		return nil, errors.New("invalid date (use YYYY-MM-DD)")
	}
	if to.Before(from) {
		return nil, errors.New("the end date is before the start date")
	}
	if to.Sub(from) > auditExportMaxDays*24*time.Hour {
		return nil, fmt.Errorf("choose a range of at most %d days", auditExportMaxDays)
	}

	e := &AuditExport{svc: s, actor: actor, note: describeExportQuery(q)}
	e.Filename = fmt.Sprintf("audit-%s-%s-to-%s.csv", exportScope(ctx, s, actor, q), q.From, q.To)
	if empty {
		return e, nil // fail closed: nothing visible, an empty file with the header
	}
	e.filter = bson.M{"$and": conds}
	n, err := s.repo.Count(ctx, e.filter, auditExportMaxRows+1)
	if err != nil {
		return nil, err
	}
	e.Rows, e.Truncated = int(n), n > auditExportMaxRows
	if e.Truncated {
		e.Rows = auditExportMaxRows
	}
	return e, nil
}

func describeExportQuery(q models.AuditQuery) string {
	parts := []string{fmt.Sprintf("%s to %s", q.From, q.To)}
	for _, kv := range [][2]string{{"action", q.Action}, {"outcome", q.Outcome}, {"role", q.Role}, {"actor", q.ActorID}, {"tenant", q.TenantID}, {"text", q.Q}} {
		if kv[1] != "" && kv[1] != "all" {
			parts = append(parts, kv[0]+"="+clip(kv[1], 40))
		}
	}
	return strings.Join(parts, ", ")
}

// exportScope names whose trail the file holds, for the file name.
func exportScope(ctx context.Context, s *AuditService, actor *models.User, q models.AuditQuery) string {
	if actor.Role == models.RoleSuperAdmin {
		if tid, err := bson.ObjectIDFromHex(q.TenantID); err == nil && s.tenants != nil {
			if t, err := s.tenants.FindByID(ctx, tid); err == nil {
				return fileSlug(t.Name)
			}
		}
		return "platform"
	}
	if s.tenants != nil && !actor.TenantID.IsZero() {
		if t, err := s.tenants.FindByID(ctx, actor.TenantID); err == nil {
			return fileSlug(t.Name)
		}
	}
	return "tenant"
}

func fileSlug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	if out := strings.Trim(b.String(), "-"); out != "" {
		return out
	}
	return "export"
}

func formatChanges(c map[string][2]string) string {
	keys := make([]string, 0, len(c))
	for k := range c {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s: %s -> %s", k, c[k][0], c[k][1])
	}
	return strings.Join(parts, "; ")
}

// Write streams the CSV (UTF-8 with BOM for Excel, CRLF line ends) and records the export in the audit trail with the
// number of rows written. It reads the entries oldest first from a cursor, so memory stays flat for any range.
func (e *AuditExport) Write(ctx context.Context, w io.Writer) (err error) {
	rows := 0
	defer func() {
		entry := models.AuditEntry{Action: models.AuditExport, TargetType: "audit", TargetLabel: "CSV export", Note: fmt.Sprintf("%s; %d rows", e.note, rows)}
		if e.Truncated {
			entry.Note += " (truncated at the row cap)"
		}
		if err != nil {
			entry.Outcome = models.AuditOutcomeFailed
		}
		e.svc.Log(ctx, e.actor, entry)
	}()

	if _, err = io.WriteString(w, "\xEF\xBB\xBF"); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	cw.UseCRLF = true
	if err = cw.Write(auditExportHeader); err != nil {
		return err
	}
	tenantNames := map[bson.ObjectID]string{}
	tenantName := func(id bson.ObjectID) string {
		if id.IsZero() || e.svc.tenants == nil {
			return ""
		}
		if n, ok := tenantNames[id]; ok {
			return n
		}
		n := ""
		if t, err := e.svc.tenants.FindByID(ctx, id); err == nil {
			n = t.Name
		}
		tenantNames[id] = n
		return n
	}
	if e.filter != nil {
		err = e.svc.repo.Stream(ctx, e.filter, auditExportMaxRows, func(a models.AuditEntry) error {
			rows++
			cells := []string{
				a.Timestamp.In(phtZone).Format(time.RFC3339), a.ActorName, a.ActorRole, a.ActorPosition, a.Action, a.Outcome,
				a.TargetType, a.TargetLabel, tenantName(a.TenantID), a.Region, a.Province, a.Municipality,
				formatChanges(a.Changes), a.Note, a.IP, a.RequestID,
			}
			for i := range cells {
				cells[i] = csvSafe(cells[i])
			}
			return cw.Write(cells)
		})
		if err != nil {
			return err
		}
	}
	if e.Truncated {
		// A normal-width row, so strict CSV readers accept the file.
		cells := make([]string, len(auditExportHeader))
		cells[4] = "TRUNCATED"
		cells[13] = fmt.Sprintf("More than %d entries match. Choose a shorter date range or add a filter.", auditExportMaxRows)
		if err = cw.Write(cells); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}
