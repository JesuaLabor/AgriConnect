package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agriconnect/backend/internal/fieldreport"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/privatefile"
	"github.com/agriconnect/backend/internal/psgc"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// FarmInvalid is a value of a farm request that is refused; its text is safe to show to the farmer and never contains a coordinate.
type FarmInvalid string

func (e FarmInvalid) Error() string { return string(e) }

var (
	ErrFarmNotFound = repository.ErrFarmNotFound
	// ErrFarmChanged: the farm is not in the status the action needs (the team has it, or it was just decided).
	ErrFarmChanged = repository.ErrFarmChanged
	// ErrFarmNoMunicipality: the account is not linked to a municipality, so there is nobody to verify a farm.
	ErrFarmNoMunicipality = errors.New("your account is not linked to a municipality, so a farm cannot be sent for checking")
	// ErrFarmNoConsent: sending a farm needs the farmer's agreement that the municipality's team will see the outline.
	ErrFarmNoConsent = FarmInvalid("please agree that your municipality's team may see this outline before you send it")
	// ErrFarmTooManySubmits: the day's allowance of submissions is used.
	ErrFarmTooManySubmits = errors.New("you have sent many farms today; please try again tomorrow")
	// ErrFarmTooMany: a farmer keeps at most models.MaxFarmsPerFarmer farms.
	ErrFarmTooMany = FarmInvalid(fmt.Sprintf("you can keep at most %d farms: delete one you no longer need first", models.MaxFarmsPerFarmer))
)

const maxFarmCrops, maxFarmCrop = 5, 40

// FarmService is a farmer's marked farms and their verification by the municipality. The outline is a person's land location: it goes
// only into the farm record and back to its owner and the municipality's authorised team, never into a log, an error, an audit entry
// or a message.
type FarmService struct {
	repo       *repository.FarmRepository
	users      *repository.UserRepository
	progs      *repository.ProgramRepository // optional: the declared farm size on past applications, for the size check
	tenants    *repository.TenantRepository  // optional
	audit      *AuditService
	boundaries *psgc.BoundarySet                  // optional: the embedded boundaries when nil
	files      *PrivateFileService                // optional: where evidence files are kept
	notifs     *repository.NotificationRepository // optional
	email      *EmailService                      // optional
	counter    Counter
	perDay     int
	now        func() time.Time
}

func NewFarmService(repo *repository.FarmRepository, users *repository.UserRepository, audit *AuditService) *FarmService {
	return &FarmService{repo: repo, users: users, audit: audit, now: time.Now}
}

func (s *FarmService) SetPrograms(p *repository.ProgramRepository)  { s.progs = p }
func (s *FarmService) SetBoundaries(b *psgc.BoundarySet)            { s.boundaries = b }
func (s *FarmService) SetFiles(f *PrivateFileService)               { s.files = f }
func (s *FarmService) SetTenantRepo(t *repository.TenantRepository) { s.tenants = t }
func (s *FarmService) SetNotifier(n *repository.NotificationRepository, e *EmailService) {
	s.notifs, s.email = n, e
}

// SetLimit allows each farmer perDay submissions a day, counted in the shared counter. A failing counter lets the submission through (logged).
func (s *FarmService) SetLimit(c Counter, perDay int) { s.counter, s.perDay = c, perDay }

func round(v float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(v*p) / p
}

func farmID(id string) (bson.ObjectID, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return oid, ErrFarmNotFound // an id that is not an id is a farm that does not exist
	}
	return oid, nil
}

// cleanFarm checks a request and returns the tidied name, crops and checked outline (corners rounded to 6 decimals first, so what is
// stored is what was checked).
func cleanFarm(req models.FarmRequest) (string, []string, *fieldreport.Field, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return "", nil, nil, FarmInvalid("give the farm a name")
	}
	if utf8.RuneCountInString(name) > models.MaxFarmName {
		return "", nil, nil, FarmInvalid(fmt.Sprintf("the name can have at most %d characters", models.MaxFarmName))
	}
	var crops []string
	seen := map[string]bool{}
	for _, c := range req.Crops {
		c = strings.TrimSpace(c)
		if c == "" || seen[strings.ToLower(c)] {
			continue
		}
		if utf8.RuneCountInString(c) > maxFarmCrop {
			return "", nil, nil, FarmInvalid(fmt.Sprintf("a crop name can have at most %d characters", maxFarmCrop))
		}
		seen[strings.ToLower(c)] = true
		crops = append(crops, c)
	}
	if len(crops) > maxFarmCrops {
		return "", nil, nil, FarmInvalid(fmt.Sprintf("list at most %d crops", maxFarmCrops))
	}
	ring := make([]fieldreport.Point, len(req.Ring))
	for i, c := range req.Ring {
		ring[i] = fieldreport.Point{round(c[0], 6), round(c[1], 6)}
	}
	f, err := fieldreport.NewField(ring)
	if err != nil {
		if errors.Is(err, fieldreport.ErrInvalid) {
			return "", nil, nil, FarmInvalid(strings.TrimPrefix(err.Error(), fieldreport.ErrInvalid.Error()+": "))
		}
		return "", nil, nil, err
	}
	return name, crops, f, nil
}

func farmRing(f *fieldreport.Field) [][2]float64 {
	out := make([][2]float64, len(f.Ring))
	for i, p := range f.Ring {
		out[i] = [2]float64(p)
	}
	return out
}

func fieldOf(ring [][2]float64) (*fieldreport.Field, error) {
	pts := make([]fieldreport.Point, len(ring))
	for i, p := range ring {
		pts[i] = fieldreport.Point(p)
	}
	return fieldreport.NewField(pts)
}

func (s *FarmService) farmer(ctx context.Context, id string) (*models.User, bson.ObjectID, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, oid, fmt.Errorf("invalid farmer ID: %w", err)
	}
	u, err := s.users.FindByID(ctx, oid)
	if err != nil {
		return nil, oid, fmt.Errorf("fetch farmer: %w", err)
	}
	return u, oid, nil
}

// Create saves a new farm as a draft. The municipality and the place come from the stored account, never from the request.
func (s *FarmService) Create(ctx context.Context, farmerID string, req models.FarmRequest) (*models.Farm, error) {
	u, oid, err := s.farmer(ctx, farmerID)
	if err != nil {
		return nil, err
	}
	if u.TenantID.IsZero() {
		return nil, ErrFarmNoMunicipality
	}
	name, crops, f, err := cleanFarm(req)
	if err != nil {
		return nil, err
	}
	// shortcut: the cap is a count then an insert, so two parallel creates can pass 20 by one or two; harmless, tighten with a counter if it matters
	if n, err := s.repo.CountByFarmer(ctx, oid); err != nil {
		return nil, err
	} else if n >= models.MaxFarmsPerFarmer {
		return nil, ErrFarmTooMany
	}
	evidence, _, err := s.cleanEvidence(ctx, farmerID, nil, req.Evidence)
	if err != nil {
		return nil, err
	}
	farm := &models.Farm{FarmerID: oid, TenantID: u.TenantID, Name: name, Ring: farmRing(f), AreaHa: round(f.AreaHa, 2), BBox: f.BBox(),
		Place: u.PlaceCodes, Barangay: u.Barangay, Crops: crops, Evidence: evidence, Status: models.FarmDraft, Version: 1}
	if err := s.repo.Create(ctx, farm); err != nil {
		return nil, err
	}
	return farm, nil
}

// List is the farmer's own farms, newest first.
func (s *FarmService) List(ctx context.Context, farmerID string) ([]models.Farm, error) {
	oid, err := bson.ObjectIDFromHex(farmerID)
	if err != nil {
		return nil, fmt.Errorf("invalid farmer ID: %w", err)
	}
	return s.repo.ListByFarmer(ctx, oid)
}

// Get is one of the farmer's own farms; anyone else's is ErrFarmNotFound.
func (s *FarmService) Get(ctx context.Context, farmerID, id string) (*models.Farm, error) {
	oid, err := bson.ObjectIDFromHex(farmerID)
	if err != nil {
		return nil, fmt.Errorf("invalid farmer ID: %w", err)
	}
	fid, err := farmID(id)
	if err != nil {
		return nil, err
	}
	return s.repo.GetByFarmer(ctx, oid, fid)
}

// Update changes the farmer's own farm. A farm with the team (submitted) cannot be changed. Changing the outline of a draft or a sent-back
// farm bumps its version; changing the outline of a verified farm takes it back to a draft (it must be sent and checked again); changing
// only the name or the crops of a verified farm leaves it verified.
func (s *FarmService) Update(ctx context.Context, farmerID, id string, req models.FarmRequest) (*models.Farm, error) {
	u, oid, err := s.farmer(ctx, farmerID)
	if err != nil {
		return nil, err
	}
	fid, err := farmID(id)
	if err != nil {
		return nil, err
	}
	name, crops, f, err := cleanFarm(req)
	if err != nil {
		return nil, err
	}
	cur, err := s.repo.GetByFarmer(ctx, oid, fid)
	if err != nil {
		return nil, err
	}
	if cur.Status == models.FarmSubmitted {
		return nil, ErrFarmChanged
	}
	evidence, removed, err := s.cleanEvidence(ctx, farmerID, cur.Evidence, req.Evidence)
	if err != nil {
		return nil, err
	}
	ring := farmRing(f)
	moved := !sameRing(cur.Ring, ring)
	from := []models.FarmStatus{cur.Status}
	set := bson.M{"name": name, "crops": crops}
	if req.Evidence != nil {
		set["evidence"] = evidence
	}
	switch {
	case moved:
		set["ring"], set["area_ha"], set["bbox"], set["version"] = ring, round(f.AreaHa, 2), f.BBox(), cur.Version+1
		if cur.Status == models.FarmVerified {
			set["status"], set["checks"] = models.FarmDraft, bson.A{}
		}
	}
	// the owner has taken the farm over: the verifier who helped no longer reaches it (assisted_at keeps the "marked with help" note)
	updated, err := s.repo.UpdateByFarmer(ctx, oid, fid, from, set, "assisted_by")
	if err != nil {
		return nil, err
	}
	s.dropFiles(ctx, oid, removed)
	if moved || updated.Name != cur.Name || len(updated.Evidence) != len(cur.Evidence) {
		// counts only: a file's name or address never goes into the trail
		s.audit.Log(ctx, u, models.AuditEntry{Action: models.AuditFarmUpdate, TenantID: cur.TenantID, TargetType: "farm", TargetID: cur.ID.Hex(), TargetLabel: updated.Name,
			Changes: map[string][2]string{"status": {string(cur.Status), string(updated.Status)}, "files": {strconv.Itoa(len(cur.Evidence)), strconv.Itoa(len(updated.Evidence))}}, Outcome: models.AuditOutcomeSuccess})
	}
	return updated, nil
}

func sameRing(a, b [][2]float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Delete removes a draft or sent-back farm of the farmer's own. A farm with the team or a verified one stays: the municipality keeps its
// farm list, and the farmer asks the team (or changes the farm) instead.
func (s *FarmService) Delete(ctx context.Context, farmerID, id string) error {
	u, oid, err := s.farmer(ctx, farmerID)
	if err != nil {
		return err
	}
	fid, err := farmID(id)
	if err != nil {
		return err
	}
	cur, err := s.repo.GetByFarmer(ctx, oid, fid)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteByFarmer(ctx, oid, fid, []models.FarmStatus{models.FarmDraft, models.FarmRejected}); err != nil {
		return err
	}
	addrs := make([]string, 0, len(cur.Evidence))
	for _, e := range cur.Evidence {
		addrs = append(addrs, e.URL)
	}
	s.dropFiles(ctx, oid, addrs)
	s.audit.Log(ctx, u, models.AuditEntry{Action: models.AuditFarmDelete, TenantID: cur.TenantID, TargetType: "farm", TargetID: cur.ID.Hex(), TargetLabel: cur.Name, Outcome: models.AuditOutcomeSuccess})
	return nil
}

// Submit sends a draft or sent-back farm to the municipality's team with the farmer's agreement, running the automatic checks first.
func (s *FarmService) Submit(ctx context.Context, farmerID, id string, req models.FarmSubmitRequest) (*models.Farm, error) {
	u, oid, err := s.farmer(ctx, farmerID)
	if err != nil {
		return nil, err
	}
	fid, err := farmID(id)
	if err != nil {
		return nil, err
	}
	if !req.AcceptShare {
		return nil, ErrFarmNoConsent
	}
	cur, err := s.repo.GetByFarmer(ctx, oid, fid)
	if err != nil {
		return nil, err
	}
	if cur.Status != models.FarmDraft && cur.Status != models.FarmRejected {
		return nil, ErrFarmChanged
	}
	if u.TenantID.IsZero() || u.TenantID != cur.TenantID {
		return nil, ErrFarmNoMunicipality
	}
	if s.tenants != nil {
		if t, terr := s.tenants.FindByID(ctx, u.TenantID); terr == nil && !t.Usable(s.now()) {
			return nil, ErrMunicipalityInactive
		}
	}
	if s.counter != nil && s.perDay > 0 {
		n, cerr := s.counter.Fail(ctx, "farmsubmit:"+farmerID, 24*time.Hour, s.now())
		if cerr != nil {
			log.Printf("⚠️  farm submit limit counter: %v", cerr)
		} else if n > s.perDay {
			return nil, ErrFarmTooManySubmits
		}
	}
	field, err := fieldOf(cur.Ring)
	if err != nil {
		return nil, FarmInvalid("this outline is no longer valid: draw it again")
	}
	checks := s.runChecks(ctx, cur, field)
	now := s.now()
	updated, err := s.repo.UpdateByFarmer(ctx, oid, fid, []models.FarmStatus{cur.Status}, bson.M{
		"status": models.FarmSubmitted, "submitted_at": now, "consent_at": now, "checks": checks,
	}, "decided_at", "decided_by", "decision_note")
	if err != nil {
		return nil, err
	}
	s.audit.Log(ctx, u, models.AuditEntry{Action: models.AuditFarmSubmit, TenantID: updated.TenantID, TargetType: "farm", TargetID: updated.ID.Hex(), TargetLabel: updated.Name,
		Region: u.Region, Province: u.Province, Municipality: u.Municipality,
		Changes: map[string][2]string{"status": {string(cur.Status), string(models.FarmSubmitted)}}, Outcome: models.AuditOutcomeSuccess})
	return updated, nil
}

const maxEvidenceName = 80

// cleanEvidenceName keeps the farmer's file name as plain display text: no folders, control characters or angle brackets, at most 80 characters.
func cleanEvidenceName(n string) string {
	n = n[strings.LastIndexAny(n, `/\\`)+1:]
	n = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r == '<' || r == '>' {
			return -1
		}
		return r
	}, n)
	n = strings.TrimSpace(n)
	if utf8.RuneCountInString(n) > maxEvidenceName {
		n = string([]rune(n)[:maxEvidenceName])
	}
	if n == "" {
		return "file"
	}
	return n
}

// cleanEvidence turns the files a request names into what the farm stores: at most 5, each an upload of this farmer for this purpose (or a
// file the farm already holds), each once. It returns the new list and the addresses that were taken off.
func (s *FarmService) cleanEvidence(ctx context.Context, farmerID string, have []models.EvidenceFile, want *[]models.EvidenceRef) (list []models.EvidenceFile, removed []string, err error) {
	if want == nil {
		return have, nil, nil
	}
	if len(*want) > models.MaxFarmEvidence {
		return nil, nil, FarmInvalid(fmt.Sprintf("a farm holds at most %d files", models.MaxFarmEvidence))
	}
	if s.files == nil && len(*want) > 0 {
		return nil, nil, FarmInvalid("files cannot be attached right now")
	}
	kept := map[string]bool{}
	list = []models.EvidenceFile{}
	for _, ref := range *want {
		id, ok := privatefile.ID(ref.URL)
		if !ok || kept[id] {
			return nil, nil, FarmInvalid("attach each file once, using the file you uploaded")
		}
		kept[id] = true
		addr := privatefile.Prefix + id
		var existing *models.EvidenceFile
		for i := range have {
			if have[i].URL == addr {
				existing = &have[i]
			}
		}
		if existing != nil {
			list = append(list, *existing)
			continue
		}
		ct, terr := s.files.Type(ctx, farmerID, KindFarmEvidence, addr)
		if terr != nil {
			return nil, nil, FarmInvalid("one of the files was not uploaded by you for a farm")
		}
		kind := models.EvidencePhoto
		if ct == "application/pdf" {
			kind = models.EvidenceDocument
		}
		list = append(list, models.EvidenceFile{URL: addr, Name: cleanEvidenceName(ref.Name), Kind: kind, AddedAt: s.now()})
	}
	for _, h := range have {
		if id, ok := privatefile.ID(h.URL); ok && !kept[id] {
			removed = append(removed, h.URL)
		}
	}
	return list, removed, nil
}

// dropFiles deletes evidence files nobody holds any more. A failure is logged without names and never undoes the change.
func (s *FarmService) dropFiles(ctx context.Context, owner bson.ObjectID, addrs []string) {
	if s.files == nil {
		return
	}
	for _, a := range addrs {
		if err := s.files.Delete(context.WithoutCancel(ctx), owner, a); err != nil {
			log.Printf("⚠️  could not delete a farm evidence file: %v", err)
		}
	}
}
