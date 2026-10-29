package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	maxCropNameLen   = 80
	maxLocalNameLen  = 60
	maxLocalNames    = 10
	maxCropNotesLen  = 500
	maxDecisionNote  = 300
	cropRequestDaily = 10
)

// ErrCropExists is returned when a requested crop is already in the catalog.
var ErrCropExists = errors.New("this crop is already in the catalog")

// ErrCropRequestLimit is returned when a municipality has used up its crop requests for the day.
var ErrCropRequestLimit = errors.New("your municipality reached today's limit of crop requests; try again tomorrow")

// CropService manages the platform crop catalog (Platform Admin) and municipalities' requests for new crops.
type CropService struct {
	crops    *repository.CropRepository
	prices   *repository.PriceRepository
	requests *repository.CropRequestRepository
	users    *repository.UserRepository
	tenants  *repository.TenantRepository
	notifs   *repository.NotificationRepository
	audit    *AuditService
}

// NewCropService creates a CropService.
func NewCropService(crops *repository.CropRepository, prices *repository.PriceRepository, requests *repository.CropRequestRepository,
	users *repository.UserRepository, tenants *repository.TenantRepository, notifs *repository.NotificationRepository, audit *AuditService) *CropService {
	return &CropService{crops: crops, prices: prices, requests: requests, users: users, tenants: tenants, notifs: notifs, audit: audit}
}

func (s *CropService) loadActor(ctx context.Context, id string) (*models.User, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, errors.New("invalid requester ID")
	}
	u, err := s.users.FindByID(ctx, oid)
	if err != nil {
		return nil, fmt.Errorf("requester not found: %w", err)
	}
	if u.Status != models.StatusApproved {
		return nil, ErrForbidden
	}
	return u, nil
}

func (s *CropService) platformAdmin(ctx context.Context, id string) (*models.User, error) {
	u, err := s.loadActor(ctx, id)
	if err != nil {
		return nil, err
	}
	if u.Role != models.RoleSuperAdmin {
		return nil, ErrForbidden
	}
	return u, nil
}

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

// cropFields is a validated, normalized crop definition.
type cropFields struct {
	name        string
	local       []string
	category    models.CropCategory
	defaultUnit string
	units       []string
	emoji       string
}

func cleanUnits(in []string) ([]string, error) {
	seen := map[string]bool{}
	out := []string{}
	for _, u := range in {
		u = strings.ToLower(strings.TrimSpace(u))
		if u == "" || seen[u] {
			continue
		}
		if !models.CropUnits[u] {
			return nil, fmt.Errorf("unit %q is not supported", u)
		}
		seen[u] = true
		out = append(out, u)
	}
	return out, nil
}

func cleanEmoji(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	r := []rune(s)
	if len(r) > 8 {
		return "", errors.New("emoji must be a single emoji")
	}
	for _, c := range r {
		if unicode.IsLetter(c) || unicode.IsDigit(c) || unicode.IsSpace(c) {
			return "", errors.New("emoji must be a single emoji")
		}
	}
	return s, nil
}

// resolveFields merges in over base (nil base = a new crop) and validates the result.
func resolveFields(in models.CropInput, base *cropFields) (*cropFields, error) {
	f := cropFields{category: models.CropOther, defaultUnit: "kg"}
	if base != nil {
		f = *base
	}
	if in.Name != nil {
		f.name = clean(*in.Name, maxCropNameLen)
	}
	if len([]rune(f.name)) < 2 || !hasLetter(f.name) {
		return nil, errors.New("crop name is required (at least 2 characters)")
	}
	if in.LocalNames != nil {
		seen := map[string]bool{models.NormalizeCropKey(f.name): true}
		f.local = []string{}
		for _, n := range *in.LocalNames {
			n = clean(n, maxLocalNameLen)
			k := models.NormalizeCropKey(n)
			if k == "" || seen[k] {
				continue
			}
			seen[k] = true
			f.local = append(f.local, n)
		}
		if len(f.local) > maxLocalNames {
			return nil, fmt.Errorf("at most %d local names", maxLocalNames)
		}
	}
	if in.Category != nil {
		f.category = *in.Category
	}
	if !f.category.Valid() {
		return nil, errors.New("choose a valid category")
	}
	if in.DefaultUnit != nil {
		f.defaultUnit = strings.ToLower(strings.TrimSpace(*in.DefaultUnit))
	}
	if in.Units != nil {
		u, err := cleanUnits(*in.Units)
		if err != nil {
			return nil, err
		}
		f.units = u
	}
	if len(f.units) == 0 {
		f.units = []string{f.defaultUnit}
	}
	if !models.CropUnits[f.defaultUnit] {
		return nil, fmt.Errorf("default unit %q is not supported", f.defaultUnit)
	}
	found := false
	for _, u := range f.units {
		found = found || u == f.defaultUnit
	}
	if !found {
		return nil, errors.New("the default unit must be one of the allowed units")
	}
	if in.Emoji != nil {
		e, err := cleanEmoji(*in.Emoji)
		if err != nil {
			return nil, err
		}
		f.emoji = e
	}
	if f.local == nil {
		f.local = []string{}
	}
	return &f, nil
}

func fieldsOf(c *models.Crop) *cropFields {
	return &cropFields{name: c.Name, local: append([]string{}, c.LocalNames...), category: c.Category, defaultUnit: c.DefaultUnit, units: append([]string{}, c.Units...), emoji: c.Emoji}
}

func (s *CropService) duplicateError(ctx context.Context, keys []string, self bson.ObjectID) error {
	existing, _ := s.crops.FindByKeys(ctx, keys)
	for i := range existing {
		if existing[i].ID != self {
			return fmt.Errorf("%w (already used by %s)", repository.ErrDuplicateCrop, existing[i].Name)
		}
	}
	return repository.ErrDuplicateCrop
}

func (s *CropService) cropAudit(c *models.Crop, action string) models.AuditEntry {
	return models.AuditEntry{Action: action, TargetType: "crop", TargetID: c.ID.Hex(), TargetLabel: c.Name}
}

// createCrop validates and stores a crop. actor may be nil for the seed.
func (s *CropService) createCrop(ctx context.Context, actor *models.User, f *cropFields) (*models.Crop, error) {
	c := &models.Crop{Name: f.name, LocalNames: f.local, Keys: models.CropKeys(f.name, f.local), Category: f.category, DefaultUnit: f.defaultUnit, Units: f.units, Emoji: f.emoji, Active: true}
	if actor != nil {
		c.CreatedBy = actor.ID
	}
	if err := s.crops.Create(ctx, c); err != nil {
		if errors.Is(err, repository.ErrDuplicateCrop) {
			return nil, s.duplicateError(ctx, c.Keys, bson.ObjectID{})
		}
		return nil, err
	}
	return c, nil
}

// CreateCrop adds a crop to the catalog (Platform Admin only).
func (s *CropService) CreateCrop(ctx context.Context, actorID string, in models.CropInput) (*models.Crop, error) {
	actor, err := s.platformAdmin(ctx, actorID)
	if err != nil {
		return nil, err
	}
	f, err := resolveFields(in, nil)
	if err != nil {
		return nil, err
	}
	c, err := s.createCrop(ctx, actor, f)
	if err != nil {
		return nil, err
	}
	s.audit.Log(ctx, actor, s.cropAudit(c, models.AuditCropCreate))
	return c, nil
}

// UpdateCrop edits a crop (Platform Admin only). Renaming or recategorising refreshes the stored name on its price records.
func (s *CropService) UpdateCrop(ctx context.Context, actorID, id string, in models.CropInput) (*models.Crop, error) {
	actor, err := s.platformAdmin(ctx, actorID)
	if err != nil {
		return nil, err
	}
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, errors.New("invalid crop ID")
	}
	c, err := s.crops.FindByID(ctx, oid)
	if err != nil {
		return nil, err
	}
	f, err := resolveFields(in, fieldsOf(c))
	if err != nil {
		return nil, err
	}
	changes := map[string][2]string{}
	diff := func(k, a, b string) {
		if a != b {
			changes[k] = [2]string{a, b}
		}
	}
	diff("name", c.Name, f.name)
	diff("localNames", strings.Join(c.LocalNames, ", "), strings.Join(f.local, ", "))
	diff("category", string(c.Category), string(f.category))
	diff("defaultUnit", c.DefaultUnit, f.defaultUnit)
	diff("units", strings.Join(c.Units, ", "), strings.Join(f.units, ", "))
	diff("emoji", c.Emoji, f.emoji)
	if len(changes) == 0 {
		return nil, errors.New("nothing to update")
	}
	keys := models.CropKeys(f.name, f.local)
	set := map[string]interface{}{"name": f.name, "local_names": f.local, "keys": keys, "category": f.category, "default_unit": f.defaultUnit, "units": f.units}
	var unset []string
	if f.emoji == "" {
		unset = append(unset, "emoji")
	} else {
		set["emoji"] = f.emoji
	}
	if err := s.crops.Update(ctx, oid, set, unset...); err != nil {
		if errors.Is(err, repository.ErrDuplicateCrop) {
			return nil, s.duplicateError(ctx, keys, oid)
		}
		return nil, err
	}
	if _, nameChanged := changes["name"]; nameChanged || changes["category"][0] != "" {
		if err := s.prices.RenameCrop(ctx, oid, f.name, f.category.Label()); err != nil {
			log.Printf("⚠️ crop %s updated but its price records were not refreshed: %v", oid.Hex(), err)
		}
	}
	entry := s.cropAudit(c, models.AuditCropUpdate)
	entry.TargetLabel = f.name
	entry.Changes = changes
	s.audit.Log(ctx, actor, entry)
	return s.crops.FindByID(ctx, oid)
}

func (s *CropService) setActive(ctx context.Context, actorID, id string, active bool) (*models.Crop, error) {
	actor, err := s.platformAdmin(ctx, actorID)
	if err != nil {
		return nil, err
	}
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, errors.New("invalid crop ID")
	}
	c, err := s.crops.FindByID(ctx, oid)
	if err != nil {
		return nil, err
	}
	if c.Active == active {
		if active {
			return nil, errors.New("crop is already active")
		}
		return nil, errors.New("crop is already retired")
	}
	action := models.AuditCropRetire
	if active {
		err = s.crops.Update(ctx, oid, map[string]interface{}{"active": true}, "retired_at")
		action = models.AuditCropReactivate
	} else {
		err = s.crops.Update(ctx, oid, map[string]interface{}{"active": false, "retired_at": time.Now()})
	}
	if err != nil {
		return nil, err
	}
	s.audit.Log(ctx, actor, s.cropAudit(c, action))
	return s.crops.FindByID(ctx, oid)
}

// RetireCrop stops new prices for a crop; old records keep working (Platform Admin only).
func (s *CropService) RetireCrop(ctx context.Context, actorID, id string) (*models.Crop, error) {
	return s.setActive(ctx, actorID, id, false)
}

// ReactivateCrop brings a retired crop back (Platform Admin only).
func (s *CropService) ReactivateCrop(ctx context.Context, actorID, id string) (*models.Crop, error) {
	return s.setActive(ctx, actorID, id, true)
}

// ListActive returns the crops everyone can pick (public).
func (s *CropService) ListActive(ctx context.Context, f models.CropFilter) ([]models.Crop, error) {
	return s.crops.List(ctx, f, true)
}

// ListAll returns every crop, retired ones included, with how many price records use each (Platform Admin only).
// shortcut: one count query per crop; fine for a catalog of a few hundred crops.
func (s *CropService) ListAll(ctx context.Context, actorID string, f models.CropFilter) ([]models.CropListItem, error) {
	if _, err := s.platformAdmin(ctx, actorID); err != nil {
		return nil, err
	}
	crops, err := s.crops.List(ctx, f, false)
	if err != nil {
		return nil, err
	}
	out := make([]models.CropListItem, 0, len(crops))
	for i := range crops {
		n, err := s.prices.CountByCrop(ctx, crops[i].ID)
		if err != nil {
			return nil, err
		}
		out = append(out, models.CropListItem{Crop: crops[i], PriceCount: n})
	}
	return out, nil
}

// ---- crop requests ----

func (s *CropService) requester(ctx context.Context, actorID string) (*models.User, error) {
	actor, err := s.loadActor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	if !models.IsStaffRole(actor.Role) || actor.TenantID.IsZero() {
		return nil, ErrForbidden
	}
	if err := authorize(actor, actor.TenantID, models.PermPricesRecord); err != nil {
		return nil, err
	}
	return actor, nil
}

// CreateRequest asks the Platform Admin for a crop that is not in the catalog (staff who may record prices).
func (s *CropService) CreateRequest(ctx context.Context, actorID string, req models.CreateCropRequestRequest) (*models.CropRequest, error) {
	actor, err := s.requester(ctx, actorID)
	if err != nil {
		return nil, err
	}
	name := clean(req.Name, maxCropNameLen)
	if len([]rune(name)) < 2 || !hasLetter(name) {
		return nil, errors.New("crop name is required (at least 2 characters)")
	}
	cat := req.Category
	if cat == "" {
		cat = models.CropOther
	}
	if !cat.Valid() {
		return nil, errors.New("choose a valid category")
	}
	unit := strings.ToLower(strings.TrimSpace(req.Unit))
	if unit != "" && !models.CropUnits[unit] {
		return nil, fmt.Errorf("unit %q is not supported", unit)
	}
	key := models.NormalizeCropKey(name)
	if existing, _ := s.crops.FindByKeys(ctx, []string{key}); len(existing) > 0 {
		if existing[0].Active {
			return nil, fmt.Errorf("%w: %q is listed as %q", ErrCropExists, name, existing[0].Name)
		}
		return nil, fmt.Errorf("%w: %q exists but is retired; ask the platform administrator to bring it back", ErrCropExists, existing[0].Name)
	}
	if n, err := s.requests.CountSince(ctx, actor.TenantID, time.Now().Add(-24*time.Hour)); err != nil {
		return nil, err
	} else if n >= cropRequestDaily {
		return nil, ErrCropRequestLimit
	}
	tenantName := ""
	if t, err := s.tenants.FindByID(ctx, actor.TenantID); err == nil {
		tenantName = t.Name
	}
	cr := &models.CropRequest{
		TenantID: actor.TenantID, TenantName: tenantName, RequestedBy: actor.ID,
		RequestedByName: strings.TrimSpace(actor.FirstName + " " + actor.LastName),
		Name:            name, Key: key, SuggestedCategory: cat, SuggestedUnit: unit,
		Notes: clip(strings.TrimSpace(req.Notes), maxCropNotesLen), Status: models.CropRequestPending,
	}
	if err := s.requests.Create(ctx, cr); err != nil {
		return nil, err
	}
	s.audit.Log(ctx, actor, models.AuditEntry{
		Action: models.AuditCropRequest, TenantID: actor.TenantID, TargetType: "crop_request", TargetID: cr.ID.Hex(), TargetLabel: name,
		Region: actor.Region, Province: actor.Province, Municipality: actor.Municipality, Note: cr.Notes,
	})
	return cr, nil
}

// ListRequests returns crop requests: the Platform Admin sees every municipality's, a team its own.
func (s *CropService) ListRequests(ctx context.Context, actorID, status string) ([]models.CropRequest, error) {
	if status != "" && status != models.CropRequestPending && status != models.CropRequestApproved && status != models.CropRequestRejected {
		return nil, errors.New("invalid status filter")
	}
	actor, err := s.loadActor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	switch {
	case actor.Role == models.RoleSuperAdmin:
		return s.requests.List(ctx, bson.ObjectID{}, status)
	case models.IsStaffRole(actor.Role) && !actor.TenantID.IsZero() && authorize(actor, actor.TenantID, models.PermPricesRecord) == nil:
		return s.requests.List(ctx, actor.TenantID, status)
	}
	return nil, ErrForbidden
}

// PendingRequestCount is the number of requests waiting for the Platform Admin.
func (s *CropService) PendingRequestCount(ctx context.Context, actorID string) (int64, error) {
	if _, err := s.platformAdmin(ctx, actorID); err != nil {
		return 0, err
	}
	return s.requests.CountPending(ctx)
}

// notifyRequest tells the requester and the municipality's admins how their request was decided.
func (s *CropService) notifyRequest(ctx context.Context, cr *models.CropRequest, title, message string) {
	if s.notifs == nil {
		return
	}
	ids := map[bson.ObjectID]bool{cr.RequestedBy: true}
	if admins, err := s.users.FindUsers(ctx, bson.M{"tenant_id": cr.TenantID, "role": models.RoleTenantAdmin, "status": models.StatusApproved}); err == nil {
		for i := range admins {
			ids[admins[i].ID] = true
		}
	}
	notifs := make([]models.Notification, 0, len(ids))
	for id := range ids {
		notifs = append(notifs, models.Notification{UserID: id, Title: title, Message: message, Type: models.NotifTypeSystem, Link: "/market-prices/manage"})
	}
	if err := s.notifs.CreateMany(ctx, notifs); err != nil {
		log.Printf("⚠️ crop request notification: %v", err)
	}
}

// ApproveRequest turns a request into a crop (the Platform Admin may correct it first) or links it to an existing
// crop. Only one decision can win; the requester and their municipality's admins are notified.
func (s *CropService) ApproveRequest(ctx context.Context, actorID, id string, req models.ApproveCropRequestRequest) (*models.CropRequest, error) {
	actor, err := s.platformAdmin(ctx, actorID)
	if err != nil {
		return nil, err
	}
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, errors.New("invalid request ID")
	}
	note := clip(strings.TrimSpace(req.Note), maxDecisionNote)

	// Validate everything that can fail before claiming, so a bad edit never consumes the request.
	pending, err := s.requests.FindByID(ctx, oid)
	if err != nil {
		return nil, err
	}
	var linked *models.Crop
	var fields *cropFields
	if req.LinkCropID != "" {
		cid, err := bson.ObjectIDFromHex(req.LinkCropID)
		if err != nil {
			return nil, errors.New("invalid crop ID")
		}
		if linked, err = s.crops.FindByID(ctx, cid); err != nil {
			return nil, err
		}
		if !linked.Active {
			return nil, errors.New("that crop is retired; bring it back first")
		}
	} else {
		in := req.CropInput
		if in.Name == nil {
			in.Name = &pending.Name
		}
		if in.Category == nil {
			c := pending.SuggestedCategory
			in.Category = &c
		}
		if in.DefaultUnit == nil && pending.SuggestedUnit != "" {
			in.DefaultUnit = &pending.SuggestedUnit
		}
		if fields, err = resolveFields(in, nil); err != nil {
			return nil, err
		}
	}

	claimed, err := s.requests.Claim(ctx, oid, models.CropRequestApproved, actor.ID, note)
	if err != nil {
		return nil, err
	}
	crop := linked
	if crop == nil {
		if crop, err = s.createCrop(ctx, actor, fields); err != nil {
			_ = s.requests.Release(context.WithoutCancel(ctx), oid)
			return nil, err
		}
		s.audit.Log(ctx, actor, s.cropAudit(crop, models.AuditCropCreate))
	}
	if err := s.requests.SetCrop(ctx, oid, crop.ID); err != nil {
		log.Printf("⚠️ crop request %s approved but crop link not saved: %v", oid.Hex(), err)
	}
	msg := fmt.Sprintf("%q is now in the crop catalog. You can record its prices.", crop.Name)
	if note != "" {
		msg += " Note: " + note
	}
	s.notifyRequest(ctx, claimed, "Crop request approved", msg)
	s.audit.Log(ctx, actor, models.AuditEntry{
		Action: models.AuditCropReqApprove, TenantID: claimed.TenantID, TargetType: "crop_request", TargetID: oid.Hex(),
		TargetLabel: claimed.Name, Note: note, Changes: map[string][2]string{"status": {models.CropRequestPending, models.CropRequestApproved}},
	})
	return s.requests.FindByID(ctx, oid)
}

// RejectRequest declines a request with a note the requester can read.
func (s *CropService) RejectRequest(ctx context.Context, actorID, id string, req models.RejectCropRequestRequest) (*models.CropRequest, error) {
	actor, err := s.platformAdmin(ctx, actorID)
	if err != nil {
		return nil, err
	}
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, errors.New("invalid request ID")
	}
	note := clip(strings.TrimSpace(req.Note), maxDecisionNote)
	if len([]rune(note)) < 2 {
		return nil, errors.New("tell the municipality why the request was declined")
	}
	claimed, err := s.requests.Claim(ctx, oid, models.CropRequestRejected, actor.ID, note)
	if err != nil {
		return nil, err
	}
	s.notifyRequest(ctx, claimed, "Crop request declined", fmt.Sprintf("%q was not added to the crop catalog. %s", claimed.Name, note))
	s.audit.Log(ctx, actor, models.AuditEntry{
		Action: models.AuditCropReqReject, TenantID: claimed.TenantID, TargetType: "crop_request", TargetID: oid.Hex(),
		TargetLabel: claimed.Name, Note: note, Changes: map[string][2]string{"status": {models.CropRequestPending, models.CropRequestRejected}},
	})
	return s.requests.FindByID(ctx, oid)
}

// ---- unmatched legacy names ----

// ListUnmatched lists crop names on price records that are not linked to a catalog crop (Platform Admin only).
func (s *CropService) ListUnmatched(ctx context.Context, actorID string) ([]models.UnmatchedPriceName, error) {
	if _, err := s.platformAdmin(ctx, actorID); err != nil {
		return nil, err
	}
	return s.prices.UnmatchedNames(ctx)
}

// AssignUnmatched links every record that uses name to a catalog crop (Platform Admin only).
func (s *CropService) AssignUnmatched(ctx context.Context, actorID string, req models.AssignUnmatchedRequest) (int64, error) {
	actor, err := s.platformAdmin(ctx, actorID)
	if err != nil {
		return 0, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return 0, errors.New("name is required")
	}
	cid, err := bson.ObjectIDFromHex(req.CropID)
	if err != nil {
		return 0, errors.New("invalid crop ID")
	}
	crop, err := s.crops.FindByID(ctx, cid)
	if err != nil {
		return 0, err
	}
	if !crop.Active {
		return 0, errors.New("that crop is retired; bring it back first")
	}
	n, err := s.prices.AssignCrop(ctx, name, crop)
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, errors.New("no unlinked price records use that name")
	}
	s.audit.Log(ctx, actor, models.AuditEntry{
		Action: models.AuditCropAssign, TargetType: "crop", TargetID: crop.ID.Hex(), TargetLabel: crop.Name,
		Note: fmt.Sprintf("%d records named %q linked", n, name),
	})
	return n, nil
}
