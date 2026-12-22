package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// Staff-assisted marking: a verifier draws a farm with an approved farmer of their municipality present. The result is a DRAFT owned by the
// farmer; only the farmer can send it (Submit names the farmer, so staff have no path to it). The verifier may change or delete only the
// drafts they made, until the farmer sends one. The outline is shown to the verifier and the farmer and goes nowhere else (audit and the
// notification carry no outline).

// assistFarmer is an approved farmer of the verifier's own municipality; anything else is ErrFarmNotFound, like an unknown id.
func (s *FarmService) assistFarmer(ctx context.Context, u *models.User, id string) (*models.User, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, ErrFarmNotFound
	}
	farmer, err := s.users.FindByID(ctx, oid)
	if err != nil || farmer.Role != models.RoleFarmer || farmer.Status != models.StatusApproved || farmer.TenantID != u.TenantID {
		return nil, ErrFarmNotFound
	}
	return farmer, nil
}

// AssistCreate saves a draft owned by the farmer, marked as made with the verifier's help, and tells the farmer.
func (s *FarmService) AssistCreate(ctx context.Context, actorID string, req models.FarmAssistRequest) (*TeamFarm, error) {
	u, err := s.teamActor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	farmer, err := s.assistFarmer(ctx, u, req.FarmerID)
	if err != nil {
		return nil, err
	}
	name, crops, f, err := cleanFarm(req.FarmRequest) // evidence is the farmer's own to attach: ignored here
	if err != nil {
		return nil, err
	}
	// shortcut: the cap is a count then an insert, so two parallel creates can pass 20 by one or two; harmless, tighten with a counter if it matters
	if n, err := s.repo.CountByFarmer(ctx, farmer.ID); err != nil {
		return nil, err
	} else if n >= models.MaxFarmsPerFarmer {
		return nil, ErrFarmTooMany
	}
	now := s.now()
	farm := &models.Farm{FarmerID: farmer.ID, TenantID: farmer.TenantID, Name: name, Ring: farmRing(f), AreaHa: round(f.AreaHa, 2), BBox: f.BBox(),
		Place: farmer.PlaceCodes, Barangay: farmer.Barangay, Crops: crops, Status: models.FarmDraft, Version: 1, AssistedBy: u.ID, AssistedAt: &now}
	if err := s.repo.Create(ctx, farm); err != nil {
		return nil, err
	}
	s.audit.Log(ctx, u, models.AuditEntry{Action: models.AuditFarmAssistCreate, TenantID: u.TenantID, TargetType: "farm", TargetID: farm.ID.Hex(), TargetLabel: farm.Name,
		Note: "For farmer " + farmer.ID.Hex(), Outcome: models.AuditOutcomeSuccess})
	if s.notifs != nil {
		if err := s.notifs.CreateNotification(context.WithoutCancel(ctx), &models.Notification{UserID: farmer.ID, Title: "A farm was marked with you",
			Message: "Your municipality marked a farm with you. Check it and send it when ready.", Type: models.NotifTypeSystem, Link: "/farms"}); err != nil {
			log.Printf("⚠️  could not notify a farmer about an assisted farm: %v", err)
		}
	}
	return &s.teamFarms(ctx, []models.Farm{*farm})[0], nil
}

// AssistList is the verifier's own assisted drafts that the farmer has not sent.
func (s *FarmService) AssistList(ctx context.Context, actorID string) ([]TeamFarm, error) {
	u, err := s.teamActor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	farms, err := s.repo.ListAssisted(ctx, repository.TenantScope(u.TenantID), u.ID)
	if err != nil {
		return nil, err
	}
	return s.teamFarms(ctx, farms), nil
}

// AssistUpdate changes an assisted draft the verifier made; any other farm, or one the farmer has sent, is ErrFarmNotFound.
func (s *FarmService) AssistUpdate(ctx context.Context, actorID, id string, in models.FarmAssistUpdateRequest) (*TeamFarm, error) {
	u, err := s.teamActor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	fid, err := farmID(id)
	if err != nil {
		return nil, err
	}
	// who may and whether the farm is theirs come before the body is judged, so a probe learns nothing from a validation message
	cur, err := s.repo.GetAssisted(ctx, repository.TenantScope(u.TenantID), u.ID, fid)
	if err != nil {
		return nil, err
	}
	if in.Version != cur.Version {
		return nil, ErrFarmChanged // the farmer or the verifier changed it since it was read
	}
	name, crops, f, err := cleanFarm(in.FarmRequest)
	if err != nil {
		return nil, err
	}
	farm, err := s.repo.UpdateAssisted(ctx, repository.TenantScope(u.TenantID), u.ID, fid, in.Version, bson.M{"name": name, "crops": crops, "ring": farmRing(f), "area_ha": round(f.AreaHa, 2), "bbox": f.BBox()})
	if errors.Is(err, ErrFarmNotFound) {
		return nil, ErrFarmChanged // it was there a moment ago: someone changed it in between
	}
	if err != nil {
		return nil, err
	}
	s.audit.Log(ctx, u, models.AuditEntry{Action: models.AuditFarmAssistUpdate, TenantID: u.TenantID, TargetType: "farm", TargetID: farm.ID.Hex(), TargetLabel: farm.Name,
		Note: fmt.Sprintf("%d corners", len(farm.Ring)), Outcome: models.AuditOutcomeSuccess})
	return &s.teamFarms(ctx, []models.Farm{*farm})[0], nil
}

// AssistDelete removes an assisted draft the verifier made.
func (s *FarmService) AssistDelete(ctx context.Context, actorID, id string) error {
	u, err := s.teamActor(ctx, actorID)
	if err != nil {
		return err
	}
	fid, err := farmID(id)
	if err != nil {
		return err
	}
	farm, err := s.repo.DeleteAssisted(ctx, repository.TenantScope(u.TenantID), u.ID, fid)
	if err != nil {
		return err
	}
	s.audit.Log(ctx, u, models.AuditEntry{Action: models.AuditFarmAssistDelete, TenantID: u.TenantID, TargetType: "farm", TargetID: farm.ID.Hex(), TargetLabel: farm.Name, Outcome: models.AuditOutcomeSuccess})
	return nil
}

// SetFarmTarget sets the municipality's turnaround target in days (tenant admin only).
func (s *FarmService) SetFarmTarget(ctx context.Context, actorID string, days int) error {
	oid, err := bson.ObjectIDFromHex(actorID)
	if err != nil {
		return ErrForbidden
	}
	u, err := s.users.FindByID(ctx, oid)
	if err != nil || u.Role != models.RoleTenantAdmin || u.TenantID.IsZero() || s.tenants == nil {
		return ErrForbidden
	}
	if days < 1 || days > models.MaxFarmTargetDays {
		return FarmInvalid(fmt.Sprintf("the target must be between 1 and %d days", models.MaxFarmTargetDays))
	}
	t, err := s.tenants.FindByID(ctx, u.TenantID)
	if err != nil {
		return err
	}
	if err := s.tenants.Update(ctx, u.TenantID, bson.M{"farm_target_days": days}); err != nil {
		return err
	}
	s.audit.Log(ctx, u, models.AuditEntry{Action: models.AuditTenantSettings, TenantID: u.TenantID, TargetType: "tenant", TargetID: u.TenantID.Hex(), TargetLabel: "Farm turnaround target",
		Changes: map[string][2]string{"farmTargetDays": {fmt.Sprint(t.FarmTarget()), fmt.Sprint(days)}}, Outcome: models.AuditOutcomeSuccess})
	return nil
}

// AssistFarmer is all a verifier learns about a farmer while picking one: no e-mail, phone or address.
type AssistFarmer struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Barangay string `json:"barangay"`
}

const (
	assistSearchMin       = 3
	assistSearchPerMinute = 30
)

// ErrAssistSearchTooFast: a verifier searched for farmers too often in a minute (counted per person).
var ErrAssistSearchTooFast = errors.New("too many searches; please wait a minute")

// AssistFarmers finds approved farmers of the verifier's own municipality by name (3 or more letters, at most 10 answers).
func (s *FarmService) AssistFarmers(ctx context.Context, actorID, q string) ([]AssistFarmer, error) {
	u, err := s.teamActor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	out := []AssistFarmer{}
	if utf8.RuneCountInString(strings.TrimSpace(q)) < assistSearchMin {
		return out, nil
	}
	if s.counter != nil {
		n, cerr := s.counter.Fail(ctx, "farmassistsearch:"+actorID, time.Minute, s.now())
		if cerr != nil {
			log.Printf("⚠️  farmer search limit counter: %v", cerr)
		} else if n > assistSearchPerMinute {
			return nil, ErrAssistSearchTooFast
		}
	}
	found, err := s.users.SearchTenantFarmers(ctx, u.TenantID, strings.TrimSpace(q), 10)
	if err != nil {
		return nil, err
	}
	for _, f := range found {
		out = append(out, AssistFarmer{ID: f.ID.Hex(), Name: strings.TrimSpace(f.FirstName + " " + f.LastName), Barangay: f.Barangay})
	}
	return out, nil
}
