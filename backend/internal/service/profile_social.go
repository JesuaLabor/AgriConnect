package service

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	searchMinChars   = 3
	searchMaxChars   = 40
	searchMaxResults = 10
	offersMax        = 50
	reportsPerDay    = 5
	reportNoteMax    = 300
	reportListMax    = 200
)

// ErrSocialOff is returned when the follow, block and report storage is not set up.
var ErrSocialOff = errors.New("this feature is not available")

func (s *ProfileService) needSocial() error {
	if s.social == nil {
		return ErrSocialOff
	}
	return nil
}

func objectID(id string) (bson.ObjectID, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return bson.ObjectID{}, ErrProfileNotFound
	}
	return oid, nil
}

// Follow makes the viewer follow a person whose profile they may see. Following only changes what the "Following" filter of the feed shows.
func (s *ProfileService) Follow(ctx context.Context, viewerID, id string) (*models.PublicProfile, error) {
	if err := s.needSocial(); err != nil {
		return nil, err
	}
	v, err := s.viewer(ctx, viewerID)
	if err != nil {
		return nil, err
	}
	t, err := s.target(ctx, v, id)
	if err != nil {
		return nil, err
	}
	if t.ID == v.ID {
		return nil, errors.New("you cannot follow yourself")
	}
	if blocked, err := s.social.HasBlocked(ctx, v.ID, t.ID); err != nil {
		return nil, err
	} else if blocked {
		return nil, errors.New("unblock this person first")
	}
	if err := s.social.Follow(ctx, v.ID, t.ID, s.now()); err != nil {
		return nil, err
	}
	return s.Get(ctx, viewerID, id)
}

// Unfollow stops following; it is fine to repeat.
func (s *ProfileService) Unfollow(ctx context.Context, viewerID, id string) (*models.PublicProfile, error) {
	if err := s.needSocial(); err != nil {
		return nil, err
	}
	v, err := s.viewer(ctx, viewerID)
	if err != nil {
		return nil, err
	}
	oid, err := objectID(id)
	if err != nil {
		return nil, err
	}
	if err := s.social.Unfollow(ctx, v.ID, oid); err != nil {
		return nil, err
	}
	return s.Get(ctx, viewerID, id)
}

// Block hides the viewer from a person and the person from the viewer: they cannot open each other's profile, message each other, or see
// each other's posts in the feed, and any follow between them is removed. Official accounts (staff, admins) cannot be blocked: they are how
// members reach the municipality and the platform.
func (s *ProfileService) Block(ctx context.Context, viewerID, id string) error {
	if err := s.needSocial(); err != nil {
		return err
	}
	v, err := s.viewer(ctx, viewerID)
	if err != nil {
		return err
	}
	oid, err := objectID(id)
	if err != nil {
		return err
	}
	if oid == v.ID {
		return errors.New("you cannot block yourself")
	}
	t, err := s.users.FindByID(ctx, oid)
	if err != nil || t.Status != models.StatusApproved {
		return ErrProfileNotFound
	}
	if isGovernance(t.Role) {
		return errors.New("official accounts of the municipality and the platform cannot be blocked")
	}
	if err := s.social.Block(ctx, v.ID, t.ID, s.now()); err != nil {
		return err
	}
	return s.social.DropFollows(ctx, v.ID, t.ID)
}

// Unblock removes a block; it is fine to repeat.
func (s *ProfileService) Unblock(ctx context.Context, viewerID, id string) error {
	if err := s.needSocial(); err != nil {
		return err
	}
	v, err := s.viewer(ctx, viewerID)
	if err != nil {
		return err
	}
	oid, err := objectID(id)
	if err != nil {
		return err
	}
	return s.social.Unblock(ctx, v.ID, oid)
}

// Blocked lists the people the viewer blocked.
func (s *ProfileService) Blocked(ctx context.Context, viewerID string) ([]models.BlockedPerson, error) {
	if err := s.needSocial(); err != nil {
		return nil, err
	}
	v, err := s.viewer(ctx, viewerID)
	if err != nil {
		return nil, err
	}
	ids, err := s.social.BlockedBy(ctx, v.ID)
	if err != nil {
		return nil, err
	}
	users, err := s.users.FindByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]models.BlockedPerson, 0, len(users))
	for _, u := range users {
		out = append(out, models.BlockedPerson{ID: u.ID.Hex(), Name: strings.TrimSpace(u.FirstName + " " + u.LastName), PhotoURL: u.PhotoURL})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Offers returns what a farmer has for sale (available listings) or a supplier has in stock. Anyone else has none.
func (s *ProfileService) Offers(ctx context.Context, viewerID, id string) ([]models.ProfileOffer, error) {
	v, err := s.viewer(ctx, viewerID)
	if err != nil {
		return nil, err
	}
	t, err := s.target(ctx, v, id)
	if err != nil {
		return nil, err
	}
	out := []models.ProfileOffer{}
	switch {
	case t.Role == models.RoleFarmer && s.produce != nil:
		listings, err := s.produce.ListListings(ctx, repository.ProduceFilter{FarmerID: t.ID.Hex(), Status: string(models.ListingAvailable)})
		if err != nil {
			return nil, err
		}
		for _, l := range listings {
			o := models.ProfileOffer{ID: l.ID.Hex(), Kind: "crop", Name: l.CropName, Category: l.Category, Price: l.PricePerUnit, Unit: l.Unit, Quantity: l.Quantity}
			if len(l.Photos) > 0 {
				o.Image = l.Photos[0]
			}
			out = append(out, o)
		}
	case t.Role == models.RoleSupplier && s.supply != nil:
		products, err := s.supply.ListProducts(ctx, repository.SupplyFilter{SupplierID: t.ID.Hex()})
		if err != nil {
			return nil, err
		}
		for _, p := range products {
			if p.StockQuantity <= 0 {
				continue
			}
			o := models.ProfileOffer{ID: p.ID.Hex(), Kind: "product", Name: p.Name, Category: string(p.Category), Price: p.Price, Unit: p.Unit, Quantity: float64(p.StockQuantity)}
			if len(p.Images) > 0 {
				o.Image = p.Images[0]
			}
			out = append(out, o)
		}
	}
	if len(out) > offersMax {
		out = out[:offersMax]
	}
	return out, nil
}

// Search finds members by the start of a first or last name. It is deliberately narrow so profiles cannot be harvested: at least three
// characters, at most ten results, never staff, never people with a block either way, and never people whose profile the viewer may not open.
func (s *ProfileService) Search(ctx context.Context, viewerID, q string) ([]models.PersonResult, error) {
	v, err := s.viewer(ctx, viewerID)
	if err != nil {
		return nil, err
	}
	q = clean(q, searchMaxChars)
	if len([]rune(q)) < searchMinChars {
		return nil, errors.New("type at least 3 letters")
	}
	exclude := []bson.ObjectID{v.ID}
	if s.social != nil {
		hidden, err := s.social.Hidden(ctx, v.ID)
		if err != nil {
			return nil, err
		}
		exclude = append(exclude, hidden...)
	}
	found, err := s.users.SearchMembersByName(ctx, q, exclude, searchMaxResults*3)
	if err != nil {
		return nil, err
	}
	out := []models.PersonResult{}
	for _, u := range found {
		if len(out) >= searchMaxResults {
			break
		}
		if !s.mayView(v, &u) {
			continue
		}
		r := models.PersonResult{ID: u.ID.Hex(), Name: strings.TrimSpace(u.FirstName + " " + u.LastName), Role: u.Role, PhotoURL: u.PhotoURL, Municipality: u.Municipality}
		if u.Profile != nil {
			r.Headline = u.Profile.Headline
		}
		out = append(out, r)
	}
	return out, nil
}

// mayView applies the owner's visibility choice (the same rule as opening the profile).
func (s *ProfileService) mayView(viewer, t *models.User) bool {
	if t.ID == viewer.ID || isGovernance(t.Role) || t.Profile == nil || t.Profile.Visibility != models.ProfileVisibilityMunicipality {
		return true
	}
	return (!t.TenantID.IsZero() && t.TenantID == viewer.TenantID) || viewer.Role == models.RoleSuperAdmin
}

// Report sends a complaint about a member to the Platform Admin. A member can file a few a day, and a second report about the same person
// while the first is still open just returns the first.
func (s *ProfileService) Report(ctx context.Context, viewerID string, req models.CreateReportRequest) error {
	if err := s.needSocial(); err != nil {
		return err
	}
	v, err := s.viewer(ctx, viewerID)
	if err != nil {
		return err
	}
	oid, err := objectID(req.TargetID)
	if err != nil {
		return err
	}
	if oid == v.ID {
		return errors.New("you cannot report yourself")
	}
	if !models.ReportReasons[req.Reason] {
		return errors.New("choose a reason from the list")
	}
	t, err := s.users.FindByID(ctx, oid)
	if err != nil || t.Status != models.StatusApproved {
		return ErrProfileNotFound
	}
	if n, err := s.social.CountReportsSince(ctx, v.ID, s.now().Add(-24*time.Hour)); err != nil {
		return err
	} else if n >= reportsPerDay {
		return errors.New("you have sent several reports today; please try again tomorrow")
	}
	_, err = s.social.CreateReport(ctx, &models.Report{
		ReporterID: v.ID, ReporterName: strings.TrimSpace(v.FirstName + " " + v.LastName),
		TargetID: t.ID, TargetName: strings.TrimSpace(t.FirstName + " " + t.LastName), TargetRole: t.Role,
		Reason: req.Reason, Note: cleanText(req.Note, reportNoteMax), Status: models.ReportOpen, CreatedAt: s.now(),
	})
	return err
}

func (s *ProfileService) platformAdmin(ctx context.Context, id string) (*models.User, error) {
	u, err := s.viewer(ctx, id)
	if err != nil {
		return nil, err
	}
	if u.Role != models.RoleSuperAdmin {
		return nil, ErrForbidden
	}
	return u, nil
}

// Reports lists member reports for the Platform Admin (status "open", "resolved" or empty for both).
func (s *ProfileService) Reports(ctx context.Context, actorID, status string) ([]models.Report, error) {
	if err := s.needSocial(); err != nil {
		return nil, err
	}
	if _, err := s.platformAdmin(ctx, actorID); err != nil {
		return nil, err
	}
	if status != "" && status != models.ReportOpen && status != models.ReportResolved {
		return nil, errors.New("status must be open or resolved")
	}
	return s.social.ListReports(ctx, status, reportListMax)
}

// ResolveReport closes a report with a note. It is recorded in the audit trail.
func (s *ProfileService) ResolveReport(ctx context.Context, actorID, id string, req models.ResolveReportRequest) (*models.Report, error) {
	if err := s.needSocial(); err != nil {
		return nil, err
	}
	actor, err := s.platformAdmin(ctx, actorID)
	if err != nil {
		return nil, err
	}
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, repository.ErrReportNotFound
	}
	rep, err := s.social.GetReport(ctx, oid)
	if err != nil {
		return nil, err
	}
	note := cleanText(req.Note, reportNoteMax)
	if err := s.social.ResolveReport(ctx, oid, actor.ID, note, s.now()); err != nil {
		return nil, err
	}
	s.audit.Log(ctx, actor, models.AuditEntry{
		Action: models.AuditReportResolve, TargetType: "user", TargetID: rep.TargetID.Hex(), TargetLabel: rep.TargetName, Note: "reason: " + rep.Reason + "; " + note, Outcome: models.AuditOutcomeSuccess,
	})
	return s.social.GetReport(ctx, oid)
}

// OpenReports counts the reports waiting for the Platform Admin (for the overview).
func (s *ProfileService) OpenReports(ctx context.Context) (int64, error) {
	if s.social == nil {
		return 0, nil
	}
	return s.social.CountOpenReports(ctx)
}
