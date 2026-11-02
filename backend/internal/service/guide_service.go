package service

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	guideTitleMax    = 120
	guideSummaryMax  = 300
	guideOverviewMax = 2000
	guideItemMax     = 120
	guideMaterials   = 12
	guideSteps       = 15
	guideStepMax     = 1000
	guideWarningMax  = 500
)

// ErrGuideNotFound is returned for a guide that does not exist or that the person may not see (the two look the same).
var ErrGuideNotFound = repository.ErrGuideNotFound

//go:embed starter_guides.json
var starterGuidesJSON []byte

// GuideService runs the "Learn & Field Guides". A municipality's staff with guides.manage write guides for their own municipality's members;
// the Platform Admin writes platform guides for everyone. Reading is decided from the stored account, never from the request.
type GuideService struct {
	guides   *repository.GuideRepository
	users    *repository.UserRepository
	tenants  *repository.TenantRepository
	audit    *AuditService
	imagePfx []string
	now      func() time.Time
}

// NewGuideService creates a GuideService.
func NewGuideService(guides *repository.GuideRepository, users *repository.UserRepository, tenants *repository.TenantRepository, audit *AuditService) *GuideService {
	return &GuideService{guides: guides, users: users, tenants: tenants, audit: audit, imagePfx: []string{"/uploads/"}, now: time.Now}
}

// SetImagePrefixes lists where this app's uploads live; a cover must start with one of them.
func (s *GuideService) SetImagePrefixes(prefixes ...string) {
	s.imagePfx = normalizeImagePrefixes(prefixes)
}

func (s *GuideService) actor(ctx context.Context, id string) (*models.User, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, ErrForbidden
	}
	u, err := s.users.FindByID(ctx, oid)
	if err != nil || u.Status != models.StatusApproved {
		return nil, ErrForbidden
	}
	return u, nil
}

// tenantOf returns the actor's municipality when it may be used (active or a running trial), and nil otherwise.
func (s *GuideService) tenantOf(ctx context.Context, actor *models.User) *models.Tenant {
	if actor.TenantID.IsZero() {
		return nil
	}
	t, err := s.tenants.FindByID(ctx, actor.TenantID)
	if err != nil || !t.Usable(s.now()) {
		return nil
	}
	return t
}

// canManage: a member of a municipality's team who holds guides.manage (the admin holds it implicitly).
func canManageGuides(actor *models.User) bool {
	return models.IsStaffRole(actor.Role) && authorize(actor, actor.TenantID, models.PermGuidesManage) == nil
}

// canEdit is the write rule for one guide: the Platform Admin for any guide, a permitted staff member for their own municipality's.
func canEditGuide(actor *models.User, g *models.Guide) bool {
	return authorize(actor, g.TenantID, models.PermGuidesManage) == nil
}

// canRead is the read rule for one guide.
func (s *GuideService) canRead(ctx context.Context, actor *models.User, g *models.Guide) bool {
	if actor.Role == models.RoleSuperAdmin {
		return true
	}
	if g.Scope == models.GuideScopePlatform {
		return g.Status == models.GuidePublished
	}
	if actor.TenantID.IsZero() || g.TenantID != actor.TenantID || s.tenantOf(ctx, actor) == nil {
		return false // another municipality's guide, or a municipality that is suspended or cancelled
	}
	return g.Status == models.GuidePublished || canManageGuides(actor)
}

func (s *GuideService) view(actor *models.User, g models.Guide) models.GuideView {
	return models.GuideView{Guide: g, CanEdit: canEditGuide(actor, &g)}
}

// List returns the guides this person may read: published platform guides and their municipality's published ones, plus (for the team that may
// manage them) the municipality's drafts and archived guides. The Platform Admin sees everything.
func (s *GuideService) List(ctx context.Context, actorID string) ([]models.GuideView, error) {
	actor, err := s.actor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	filter := bson.M{}
	if actor.Role != models.RoleSuperAdmin {
		any := []bson.M{{"scope": models.GuideScopePlatform, "status": models.GuidePublished}}
		if t := s.tenantOf(ctx, actor); t != nil {
			own := bson.M{"scope": models.GuideScopeMunicipality, "tenant_id": actor.TenantID}
			if !canManageGuides(actor) {
				own["status"] = models.GuidePublished
			}
			any = append(any, own)
		}
		filter["$or"] = any
	}
	list, err := s.guides.List(ctx, filter)
	if err != nil {
		return nil, err
	}
	out := make([]models.GuideView, 0, len(list))
	for _, g := range list {
		out = append(out, s.view(actor, g))
	}
	return out, nil
}

// Get returns one guide the person may read.
func (s *GuideService) Get(ctx context.Context, actorID, id string) (*models.GuideView, error) {
	actor, g, err := s.load(ctx, actorID, id)
	if err != nil {
		return nil, err
	}
	v := s.view(actor, *g)
	return &v, nil
}

func (s *GuideService) load(ctx context.Context, actorID, id string) (*models.User, *models.Guide, error) {
	actor, err := s.actor(ctx, actorID)
	if err != nil {
		return nil, nil, err
	}
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, nil, ErrGuideNotFound
	}
	g, err := s.guides.Get(ctx, oid)
	if err != nil {
		return nil, nil, err
	}
	if !s.canRead(ctx, actor, g) {
		return nil, nil, ErrGuideNotFound
	}
	return actor, g, nil
}

// writer checks that the actor may write at all and returns the scope and municipality of what they write.
func (s *GuideService) writer(ctx context.Context, actor *models.User) (scope string, t *models.Tenant, err error) {
	switch {
	case actor.Role == models.RoleSuperAdmin:
		return models.GuideScopePlatform, nil, nil
	case canManageGuides(actor):
		if t = s.tenantOf(ctx, actor); t == nil {
			return "", nil, ErrForbidden
		}
		return models.GuideScopeMunicipality, t, nil
	}
	return "", nil, ErrForbidden
}

func words(parts ...string) int {
	n := 0
	for _, p := range parts {
		n += len(strings.Fields(p))
	}
	return n
}

func readMinutes(g *models.Guide) int {
	parts := []string{g.Title, g.Summary, g.Overview, g.Warning}
	parts = append(parts, g.Materials...)
	for _, st := range g.Steps {
		parts = append(parts, st.Title, st.Details)
	}
	if m := (words(parts...) + 199) / 200; m > 1 {
		return m
	}
	return 1
}

// fill validates a request and writes it onto g (title, summary, topic, language, content, cover).
func (s *GuideService) fill(g *models.Guide, req models.GuideRequest) error {
	g.Title = clean(req.Title, guideTitleMax)
	if g.Title == "" {
		return errors.New("give the guide a title")
	}
	g.Summary = clean(req.Summary, guideSummaryMax)
	g.Topic = strings.TrimSpace(req.Topic)
	if g.Topic == "" {
		g.Topic = "crop"
	}
	if !models.GuideTopics[g.Topic] {
		return errors.New("choose a topic from the list")
	}
	g.Language = strings.TrimSpace(req.Language)
	if g.Language == "" {
		g.Language = "english"
	}
	if !models.GuideLanguages[g.Language] {
		return errors.New("choose a language from the list")
	}
	g.Overview = cleanText(req.Overview, guideOverviewMax)
	g.Warning = cleanText(req.Warning, guideWarningMax)

	g.Materials = []string{}
	for _, m := range req.Materials {
		if m = clean(m, guideItemMax); m != "" {
			g.Materials = append(g.Materials, m)
		}
	}
	if len(g.Materials) > guideMaterials {
		return fmt.Errorf("list at most %d materials", guideMaterials)
	}
	g.Steps = []models.GuideStep{}
	for _, st := range req.Steps {
		title, details := clean(st.Title, guideItemMax), cleanText(st.Details, guideStepMax)
		if title != "" || details != "" {
			g.Steps = append(g.Steps, models.GuideStep{Title: title, Details: details})
		}
	}
	if len(g.Steps) > guideSteps {
		return fmt.Errorf("write at most %d steps", guideSteps)
	}
	cover := strings.TrimSpace(req.CoverURL)
	if cover != "" && !isOwnImage(s.imagePfx, cover) {
		return errors.New("choose a picture you uploaded here")
	}
	g.CoverURL = cover
	g.ReadMinutes = readMinutes(g)
	return nil
}

// readyToPublish: what a guide needs before members can read it.
func readyToPublish(g *models.Guide) error {
	if g.Title == "" || g.Summary == "" || g.Overview == "" {
		return errors.New("a guide needs a title, a summary and an overview before it can be published")
	}
	for _, st := range g.Steps {
		if st.Title != "" && st.Details != "" {
			return nil
		}
	}
	return errors.New("add at least one step, with a title and details, before publishing")
}

func (s *GuideService) log(ctx context.Context, actor *models.User, action string, g *models.Guide, t *models.Tenant, note string, changes map[string][2]string) {
	e := models.AuditEntry{Action: action, TargetType: "guide", TargetID: g.ID.Hex(), TargetLabel: g.Title, TenantID: g.TenantID, Note: g.Scope + ": " + note, Changes: changes, Outcome: models.AuditOutcomeSuccess}
	if t != nil {
		e.Region, e.Province, e.Municipality = t.Region, t.Province, t.Municipality
	}
	s.audit.Log(ctx, actor, e)
}

// Create writes a new guide as a draft, or publishes it at once when req.Publish is set.
func (s *GuideService) Create(ctx context.Context, actorID string, req models.GuideRequest) (*models.GuideView, error) {
	actor, err := s.actor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	scope, t, err := s.writer(ctx, actor)
	if err != nil {
		return nil, err
	}
	now := s.now()
	g := &models.Guide{Scope: scope, Status: models.GuideDraft, AuthorID: actor.ID, AuthorName: strings.TrimSpace(actor.FirstName + " " + actor.LastName), AuthorPosition: actor.Position, CreatedAt: now, UpdatedAt: now}
	if t != nil {
		g.TenantID, g.TenantName = t.ID, t.Name
	}
	if err := s.fill(g, req); err != nil {
		return nil, err
	}
	action, note := models.AuditGuideUpdate, "created as a draft"
	if req.Publish {
		if err := readyToPublish(g); err != nil {
			return nil, err
		}
		g.Status, g.PublishedAt = models.GuidePublished, &now
		action, note = models.AuditGuidePublish, "published"
	}
	if err := s.guides.Create(ctx, g); err != nil {
		return nil, err
	}
	s.log(ctx, actor, action, g, t, note, nil)
	v := s.view(actor, *g)
	return &v, nil
}

// Update edits a guide. An archived guide is published again before it can be edited.
func (s *GuideService) Update(ctx context.Context, actorID, id string, req models.GuideRequest) (*models.GuideView, error) {
	actor, g, err := s.load(ctx, actorID, id)
	if err != nil {
		return nil, err
	}
	if !canEditGuide(actor, g) {
		return nil, ErrForbidden
	}
	if _, t, err := s.writer(ctx, actor); err != nil {
		return nil, err
	} else if g.Scope == models.GuideScopeMunicipality && t == nil && actor.Role != models.RoleSuperAdmin {
		return nil, ErrForbidden
	}
	if g.Status == models.GuideArchived {
		return nil, errors.New("this guide is archived: publish it again before editing")
	}
	before := *g
	if err := s.fill(g, req); err != nil {
		return nil, err
	}
	if g.Status == models.GuidePublished {
		if err := readyToPublish(g); err != nil {
			return nil, err
		}
	}
	g.UpdatedAt = s.now()
	if err := s.guides.SaveContent(ctx, repository.ScopeOf(actor), g); err != nil {
		return nil, err
	}
	changes := map[string][2]string{}
	note := func(name, a, b string) {
		if a != b {
			changes[name] = [2]string{clip(a, 80), clip(b, 80)}
		}
	}
	note("title", before.Title, g.Title)
	note("summary", before.Summary, g.Summary)
	note("topic", before.Topic, g.Topic)
	note("language", before.Language, g.Language)
	note("overview", before.Overview, g.Overview)
	note("materials", strings.Join(before.Materials, "; "), strings.Join(g.Materials, "; "))
	note("steps", fmt.Sprint(before.Steps), fmt.Sprint(g.Steps))
	note("warning", before.Warning, g.Warning)
	note("cover", before.CoverURL, g.CoverURL)
	if len(changes) > 0 {
		s.log(ctx, actor, models.AuditGuideUpdate, g, s.tenantFor(ctx, g), "edited", changes)
	}
	v := s.view(actor, *g)
	return &v, nil
}

func (s *GuideService) tenantFor(ctx context.Context, g *models.Guide) *models.Tenant {
	if g.TenantID.IsZero() {
		return nil
	}
	t, _ := s.tenants.FindByID(ctx, g.TenantID)
	return t
}

// Publish makes a draft or an archived guide readable by members. Repeating it changes nothing.
func (s *GuideService) Publish(ctx context.Context, actorID, id string) (*models.GuideView, error) {
	actor, g, err := s.load(ctx, actorID, id)
	if err != nil {
		return nil, err
	}
	if !canEditGuide(actor, g) {
		return nil, ErrForbidden
	}
	if _, _, err := s.writer(ctx, actor); err != nil {
		return nil, err
	}
	if g.Status == models.GuidePublished {
		v := s.view(actor, *g)
		return &v, nil
	}
	if err := readyToPublish(g); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(actor.FirstName + " " + actor.LastName)
	now := s.now()
	scope := repository.ScopeOf(actor)
	err = s.guides.SetStatus(ctx, scope, g.ID, models.GuideDraft, models.GuidePublished, now, actor.ID, name, actor.Position)
	if errors.Is(err, repository.ErrGuideNotFound) {
		err = s.guides.SetStatus(ctx, scope, g.ID, models.GuideArchived, models.GuidePublished, now, actor.ID, name, actor.Position)
	}
	if err != nil {
		return nil, err
	}
	s.log(ctx, actor, models.AuditGuidePublish, g, s.tenantFor(ctx, g), "published", nil)
	return s.Get(ctx, actorID, id)
}

// Archive takes a guide away from members without deleting it. Repeating it changes nothing.
func (s *GuideService) Archive(ctx context.Context, actorID, id string) (*models.GuideView, error) {
	actor, g, err := s.load(ctx, actorID, id)
	if err != nil {
		return nil, err
	}
	if !canEditGuide(actor, g) {
		return nil, ErrForbidden
	}
	if _, _, err := s.writer(ctx, actor); err != nil {
		return nil, err
	}
	if g.Status == models.GuideArchived {
		v := s.view(actor, *g)
		return &v, nil
	}
	now := s.now()
	scope := repository.ScopeOf(actor)
	err = s.guides.SetStatus(ctx, scope, g.ID, models.GuidePublished, models.GuideArchived, now, bson.ObjectID{}, "", "")
	if errors.Is(err, repository.ErrGuideNotFound) {
		err = s.guides.SetStatus(ctx, scope, g.ID, models.GuideDraft, models.GuideArchived, now, bson.ObjectID{}, "", "")
	}
	if err != nil {
		return nil, err
	}
	s.log(ctx, actor, models.AuditGuideArchive, g, s.tenantFor(ctx, g), "archived", nil)
	return s.Get(ctx, actorID, id)
}

type starterGuide struct {
	SeedKey   string             `json:"seedKey"`
	Topic     string             `json:"topic"`
	Title     string             `json:"title"`
	Summary   string             `json:"summary"`
	Overview  string             `json:"overview"`
	Materials []string           `json:"materials"`
	Steps     []models.GuideStep `json:"steps"`
	Warning   string             `json:"warning"`
}

// SeedStarterGuides stores the starter guides as platform guides from "AgriConnect" (idempotent). They replace the examples that used to be
// written into the web page, without their invented authors.
func (s *GuideService) SeedStarterGuides(ctx context.Context) (int, error) {
	var list []starterGuide
	if err := json.Unmarshal(starterGuidesJSON, &list); err != nil {
		return 0, err
	}
	now := s.now()
	n := 0
	for _, sg := range list {
		g := &models.Guide{
			Scope: models.GuideScopePlatform, SeedKey: sg.SeedKey, Title: sg.Title, Summary: sg.Summary, Topic: sg.Topic, Language: "english", Overview: sg.Overview,
			Materials: sg.Materials, Steps: sg.Steps, Warning: sg.Warning, Status: models.GuidePublished, AuthorName: "AgriConnect",
			CreatedAt: now, UpdatedAt: now, PublishedAt: &now,
		}
		g.ReadMinutes = readMinutes(g)
		inserted, err := s.guides.UpsertSeed(ctx, g)
		if err != nil {
			return n, err
		}
		if inserted {
			n++
		}
	}
	return n, nil
}
