package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	farmReasonMin, farmReasonMax = 3, 300
)

// farmExportMaxRows is the most farms one export holds (a variable so a test can lower it).
var farmExportMaxRows = 20000

// TeamFarm is what the municipality's verifiers see of a submitted farm. Only they (and the tenant admin) ever get this shape: it carries the
// outline, the automatic checks and the farmer's name.
type TeamFarm struct {
	ID           string                `json:"id"`
	FarmerID     string                `json:"farmerId"`
	FarmerName   string                `json:"farmerName"`
	Name         string                `json:"name"`
	Ring         [][2]float64          `json:"ring"`
	Centroid     [2]float64            `json:"centroid"` // [longitude, latitude]
	AreaHa       float64               `json:"areaHa"`
	Barangay     string                `json:"barangay,omitempty"`
	Crops        []string              `json:"crops,omitempty"`
	Status       models.FarmStatus     `json:"status"`
	Version      int                   `json:"version"`
	SubmittedAt  *time.Time            `json:"submittedAt,omitempty"`
	DecidedAt    *time.Time            `json:"decidedAt,omitempty"`
	DecisionNote string                `json:"decisionNote,omitempty"`
	Visited      *time.Time            `json:"visited,omitempty"`
	Checks       []models.FarmCheck    `json:"checks"`
	Evidence     []models.EvidenceFile `json:"evidence,omitempty"` // links are signed: only the verifiers receive this shape
}

// FarmListQuery narrows the team's list.
type FarmListQuery struct {
	Status       string
	BarangayCode string
	Before       string
	Limit        int
}

// teamActor is the signed-in verifier: a Municipal/City Admin or staff holding farms.verify. The Platform Admin has no farm access at all.
func (s *FarmService) teamActor(ctx context.Context, id string) (*models.User, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, ErrForbidden
	}
	u, err := s.users.FindByID(ctx, oid)
	if err != nil {
		return nil, ErrForbidden
	}
	if (u.Role != models.RoleTenantAdmin && u.Role != models.RoleLGUStaff) || u.TenantID.IsZero() {
		return nil, ErrForbidden
	}
	if err := authorize(u, u.TenantID, models.PermFarmsVerify); err != nil {
		return nil, err
	}
	return u, nil
}

func centroid(ring [][2]float64) [2]float64 {
	var x, y float64
	for _, p := range ring {
		x += p[0]
		y += p[1]
	}
	n := float64(len(ring))
	return [2]float64{round(x/n, 6), round(y/n, 6)}
}

// teamFarms adds the farmers' names with one lookup for the whole page.
func (s *FarmService) teamFarms(ctx context.Context, farms []models.Farm) []TeamFarm {
	ids := make([]bson.ObjectID, 0, len(farms))
	for _, f := range farms {
		ids = append(ids, f.FarmerID)
	}
	names := map[bson.ObjectID]string{}
	if len(ids) > 0 {
		if users, err := s.users.FindByIDs(ctx, ids); err == nil {
			for _, u := range users {
				names[u.ID] = strings.TrimSpace(u.FirstName + " " + u.LastName)
			}
		} else {
			log.Printf("⚠️  farm list: could not read farmer names: %v", err)
		}
	}
	out := make([]TeamFarm, 0, len(farms))
	for _, f := range farms {
		checks := f.Checks
		if checks == nil {
			checks = []models.FarmCheck{}
		}
		out = append(out, TeamFarm{ID: f.ID.Hex(), FarmerID: f.FarmerID.Hex(), FarmerName: names[f.FarmerID], Name: f.Name, Ring: f.Ring, Centroid: centroid(f.Ring),
			AreaHa: f.AreaHa, Barangay: f.Barangay, Crops: f.Crops, Status: f.Status, Version: f.Version, SubmittedAt: f.SubmittedAt, DecidedAt: f.DecidedAt,
			DecisionNote: f.DecisionNote, Visited: f.Visited, Checks: checks, Evidence: models.SignedEvidence(f.Evidence)})
	}
	return out
}

func farmStatusFilter(s string) (models.FarmStatus, error) {
	switch st := models.FarmStatus(s); st {
	case "", models.FarmSubmitted, models.FarmVerified, models.FarmRejected:
		return st, nil
	}
	return "", FarmInvalid("status must be submitted, verified or rejected")
}

// TeamList is the municipality's submitted, verified and sent-back farms, newest first. Opening the first page is audited (without outlines).
func (s *FarmService) TeamList(ctx context.Context, actorID string, q FarmListQuery) ([]TeamFarm, error) {
	u, err := s.teamActor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	st, err := farmStatusFilter(q.Status)
	if err != nil {
		return nil, err
	}
	f := repository.FarmFilter{Status: st, BarangayCode: q.BarangayCode, Limit: q.Limit}
	if q.Before != "" {
		if f.Before, err = bson.ObjectIDFromHex(q.Before); err != nil {
			return nil, FarmInvalid("before is not a farm id")
		}
	}
	farms, err := s.repo.ListScoped(ctx, repository.TenantScope(u.TenantID), f)
	if err != nil {
		return nil, err
	}
	if q.Before == "" {
		s.audit.Log(ctx, u, models.AuditEntry{Action: models.AuditFarmListView, TenantID: u.TenantID, TargetType: "farm", TargetLabel: "farm list", Outcome: models.AuditOutcomeSuccess,
			Note: fmt.Sprintf("%d farms on the first page", len(farms))})
	}
	return s.teamFarms(ctx, farms), nil
}

// PendingCount is how many farms wait for a decision.
func (s *FarmService) PendingCount(ctx context.Context, actorID string) (int64, error) {
	u, err := s.teamActor(ctx, actorID)
	if err != nil {
		return 0, err
	}
	return s.repo.CountScoped(ctx, repository.TenantScope(u.TenantID), models.FarmSubmitted)
}

// TeamGet is one submitted, verified or sent-back farm of the verifier's municipality; anything else (a draft, another municipality's farm) is not found.
func (s *FarmService) TeamGet(ctx context.Context, actorID, id string) (*TeamFarm, error) {
	u, err := s.teamActor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	farm, err := s.teamFarm(ctx, u, id)
	if err != nil {
		return nil, err
	}
	return &s.teamFarms(ctx, []models.Farm{*farm})[0], nil
}

func (s *FarmService) teamFarm(ctx context.Context, u *models.User, id string) (*models.Farm, error) {
	fid, err := farmID(id)
	if err != nil {
		return nil, err
	}
	farm, err := s.repo.GetScoped(ctx, repository.TenantScope(u.TenantID), fid)
	if err != nil {
		return nil, err
	}
	if farm.Status == models.FarmDraft {
		return nil, ErrFarmNotFound
	}
	return farm, nil
}

// Verify records that the team checked a submitted farm. version is the one the verifier looked at: if the farmer changed the outline meanwhile,
// or somebody else decided first, ErrFarmChanged. visited is the optional day a person saw the farm on site (YYYY-MM-DD).
func (s *FarmService) Verify(ctx context.Context, actorID, id string, version int, visited string) (*TeamFarm, error) {
	u, farm, err := s.teamTarget(ctx, actorID, id) // who may, and does it exist, before anything about the request is judged
	if err != nil {
		return nil, err
	}
	var day *time.Time
	if visited != "" {
		d, perr := time.Parse("2006-01-02", visited)
		if perr != nil || d.After(s.now().Add(24*time.Hour)) || d.Year() < 2000 {
			return nil, FarmInvalid("the visit date must be a real day that is not in the future")
		}
		day = &d
	}
	return s.decide(ctx, u, farm, version, models.FarmSubmitted, models.FarmVerified, "", day)
}

// Reject sends a submitted farm back to the farmer with a reason they can read.
func (s *FarmService) Reject(ctx context.Context, actorID, id string, version int, reason string) (*TeamFarm, error) {
	u, farm, err := s.teamTarget(ctx, actorID, id)
	if err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n < farmReasonMin || n > farmReasonMax {
		return nil, FarmInvalid(fmt.Sprintf("give the farmer a reason of %d to %d characters", farmReasonMin, farmReasonMax))
	}
	return s.decide(ctx, u, farm, version, models.FarmSubmitted, models.FarmRejected, reason, nil)
}

// Revoke withdraws a verification: a verified farm goes back to the farmer as "sent back" with a reason. Nothing is deleted.
func (s *FarmService) Revoke(ctx context.Context, actorID, id string, version int, reason string) (*TeamFarm, error) {
	u, farm, err := s.teamTarget(ctx, actorID, id)
	if err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n < farmReasonMin || n > farmReasonMax {
		return nil, FarmInvalid(fmt.Sprintf("give the farmer a reason of %d to %d characters", farmReasonMin, farmReasonMax))
	}
	return s.decide(ctx, u, farm, version, models.FarmVerified, models.FarmRejected, reason, nil)
}

func (s *FarmService) teamTarget(ctx context.Context, actorID, id string) (*models.User, *models.Farm, error) {
	u, err := s.teamActor(ctx, actorID)
	if err != nil {
		return nil, nil, err
	}
	farm, err := s.teamFarm(ctx, u, id)
	if err != nil {
		return nil, nil, err
	}
	return u, farm, nil
}

func (s *FarmService) decide(ctx context.Context, u *models.User, farm *models.Farm, version int, from, to models.FarmStatus, reason string, visited *time.Time) (*TeamFarm, error) {
	decided, err := s.repo.Decide(ctx, repository.TenantScope(u.TenantID), farm.ID, version, from, to, u.ID, reason, s.now(), visited)
	if err != nil {
		return nil, err
	}
	action, note := models.AuditFarmVerify, ""
	if to == models.FarmRejected {
		action, note = models.AuditFarmReject, reason
		if from == models.FarmVerified {
			action = models.AuditFarmRevoke
		}
	} else if visited != nil {
		note = "Visited on site " + visited.Format("2006-01-02")
	}
	s.audit.Log(ctx, u, models.AuditEntry{Action: action, TenantID: u.TenantID, TargetType: "farm", TargetID: decided.ID.Hex(), TargetLabel: decided.Name,
		Changes: map[string][2]string{"status": {string(from), string(to)}}, Note: note, Outcome: models.AuditOutcomeSuccess})
	s.notifyFarmer(ctx, decided, from == models.FarmVerified)
	return &s.teamFarms(ctx, []models.Farm{*decided})[0], nil
}

// notifyFarmer tells the owner about the decision. The text has the farm's name and the reason, never the outline. A failure never undoes the decision.
func (s *FarmService) notifyFarmer(ctx context.Context, f *models.Farm, revoked bool) {
	title, msg := "Your farm was verified", fmt.Sprintf("Your municipality verified your farm \"%s\".", f.Name)
	if f.Status == models.FarmRejected {
		title, msg = "Your farm was sent back", fmt.Sprintf("Your municipality sent your farm \"%s\" back. Reason: %s", f.Name, f.DecisionNote)
		if revoked {
			title, msg = "Your farm's verification was withdrawn", fmt.Sprintf("Your municipality withdrew the verification of your farm \"%s\". Reason: %s", f.Name, f.DecisionNote)
		}
	}
	owner, err := s.users.FindByID(ctx, f.FarmerID)
	if err != nil {
		log.Printf("⚠️  farm decision: could not find the farmer to tell: %v", err)
		return
	}
	if s.notifs != nil {
		_ = s.notifs.CreateNotification(context.WithoutCancel(ctx), &models.Notification{UserID: owner.ID, Title: title, Message: msg, Type: models.NotifTypeSystem, Link: "/farms"})
	}
	if s.email != nil {
		if err := s.email.SendAccountNotice(owner.Email, owner.FirstName, title, msg); err != nil {
			log.Printf("⚠️  could not e-mail a farm decision: %v", err)
		}
	}
}

// TeamStats is the municipality's verified farms in numbers (total, by barangay, by crop): no outline, name or owner. Viewing it needs the same
// permission as the farms themselves, and is not audited (it shows nothing a person could be found by).
func (s *FarmService) TeamStats(ctx context.Context, actorID string) (*repository.VerifiedStats, error) {
	u, err := s.teamActor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	scope := repository.TenantScope(u.TenantID)
	st, err := s.repo.VerifiedStats(ctx, scope)
	if err != nil {
		return nil, err
	}
	f, err := s.repo.Funnel(ctx, scope, time.Now().AddDate(0, 0, -30))
	if err != nil {
		return nil, err
	}
	st.Funnel = &models.FarmFunnel{}
	st.TargetDays = models.DefaultFarmTargetDays
	if s.tenants != nil {
		if t, terr := s.tenants.FindByID(ctx, u.TenantID); terr == nil {
			st.TargetDays = t.FarmTarget()
		}
	}
	if own := f[u.TenantID]; own != nil {
		st.Funnel = own
	}
	return st, nil
}

// ExportFarms is the municipality's farms in one status (default verified) as CSV or GeoJSON, and is audited with the count and format only.
func (s *FarmService) ExportFarms(ctx context.Context, actorID, format, status string) (data []byte, filename, contentType string, err error) {
	u, err := s.teamActor(ctx, actorID)
	if err != nil {
		return nil, "", "", err
	}
	if format != "csv" && format != "geojson" {
		return nil, "", "", FarmInvalid("format must be csv or geojson")
	}
	st, err := farmStatusFilter(status)
	if err != nil {
		return nil, "", "", err
	}
	if st == "" {
		st = models.FarmVerified
	}
	var all []models.Farm
	var before bson.ObjectID
	for len(all) < farmExportMaxRows {
		page, perr := s.repo.ListScoped(ctx, repository.TenantScope(u.TenantID), repository.FarmFilter{Status: st, Before: before, Limit: repository.MaxPage})
		if perr != nil {
			return nil, "", "", perr
		}
		all = append(all, page...)
		if len(page) < repository.MaxPage {
			break
		}
		before = page[len(page)-1].ID
	}
	if len(all) > farmExportMaxRows {
		all = all[:farmExportMaxRows]
	}
	rows := s.teamFarms(ctx, all)
	day := s.now().Format("2006-01-02")
	if format == "csv" {
		data, err = farmsCSV(rows)
		filename, contentType = "farms-"+string(st)+"-"+day+".csv", "text/csv; charset=utf-8"
	} else {
		data, err = farmsGeoJSON(rows)
		filename, contentType = "farms-"+string(st)+"-"+day+".geojson", "application/geo+json"
	}
	if err != nil {
		return nil, "", "", err
	}
	s.audit.Log(ctx, u, models.AuditEntry{Action: models.AuditFarmExport, TenantID: u.TenantID, TargetType: "farm", TargetLabel: "farm export",
		Note: fmt.Sprintf("%s, %d farms, status %s", format, len(rows), st), Outcome: models.AuditOutcomeSuccess})
	return data, filename, contentType, nil
}

// farmsCSV is BOM + formula-safe CSV with the centroid but not the outline.
func farmsCSV(rows []TeamFarm) ([]byte, error) {
	var b bytes.Buffer
	b.Write([]byte{0xEF, 0xBB, 0xBF}) // a byte order mark, so a spreadsheet reads UTF-8
	w := csv.NewWriter(&b)
	_ = w.Write([]string{"farm_id", "farm_name", "farmer_name", "barangay", "area_ha", "crops", "status", "verified_at", "centroid_lon", "centroid_lat"})
	for _, r := range rows {
		verified := ""
		if r.Status == models.FarmVerified && r.DecidedAt != nil {
			verified = r.DecidedAt.UTC().Format("2006-01-02")
		}
		_ = w.Write([]string{r.ID, csvSafe(r.Name), csvSafe(r.FarmerName), csvSafe(r.Barangay), fmt.Sprintf("%.2f", r.AreaHa), csvSafe(strings.Join(r.Crops, "; ")),
			string(r.Status), verified, fmt.Sprintf("%.6f", r.Centroid[0]), fmt.Sprintf("%.6f", r.Centroid[1])})
	}
	w.Flush()
	return b.Bytes(), w.Error()
}

// farmsGeoJSON is a FeatureCollection of Polygons ([longitude, latitude], ring closed).
func farmsGeoJSON(rows []TeamFarm) ([]byte, error) {
	type feature struct {
		Type       string         `json:"type"`
		Geometry   map[string]any `json:"geometry"`
		Properties map[string]any `json:"properties"`
	}
	fs := make([]feature, 0, len(rows))
	for _, r := range rows {
		ring := make([][2]float64, 0, len(r.Ring)+1)
		ring = append(ring, r.Ring...)
		if len(ring) > 0 && ring[0] != ring[len(ring)-1] {
			ring = append(ring, ring[0])
		}
		fs = append(fs, feature{Type: "Feature", Geometry: map[string]any{"type": "Polygon", "coordinates": [][][2]float64{ring}},
			Properties: map[string]any{"id": r.ID, "name": r.Name, "farmerName": r.FarmerName, "barangay": r.Barangay, "areaHa": r.AreaHa, "crops": r.Crops, "status": r.Status}})
	}
	return json.Marshal(map[string]any{"type": "FeatureCollection", "features": fs})
}
