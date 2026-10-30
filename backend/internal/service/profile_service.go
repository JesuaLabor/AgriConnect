package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// ErrProfileNotFound is returned for a profile that does not exist, belongs to an account that is not approved, or that the viewer may not see.
// All three look the same on purpose, so nobody can find out who exists.
var ErrProfileNotFound = errors.New("profile not found")

const (
	profileHeadlineMax = 80
	profileBioMax      = 500
	profileCropsMax    = 10
	profileCropMax     = 30
	profilePostsMax    = 30
)

// ProfileService builds the public profile pages of the Community Hub. Anyone signed in with an approved account may view a profile
// unless its owner limited it to their own municipality; staff profiles show only name, photo, job title and municipality.
type ProfileService struct {
	users *repository.UserRepository
	comm  *CommunityService
	posts *repository.CommunityRepository
}

// NewProfileService creates a ProfileService.
func NewProfileService(users *repository.UserRepository, comm *CommunityService, posts *repository.CommunityRepository) *ProfileService {
	return &ProfileService{users: users, comm: comm, posts: posts}
}

// cleanText keeps line breaks but removes control characters and runs of blank lines, trims and clips to max characters.
func cleanText(s string, max int) string {
	var b strings.Builder
	blank := 0
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		line = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, strings.TrimSpace(line))
		if line == "" {
			blank++
			if blank > 1 || b.Len() == 0 {
				continue
			}
		} else {
			blank = 0
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(line)
	}
	return clip(strings.TrimSpace(b.String()), max)
}

func isGovernance(r models.Role) bool {
	return r == models.RoleSuperAdmin || r == models.RoleTenantAdmin || r == models.RoleLGUStaff
}

// viewer loads the person asking; only an approved account may look at profiles.
func (s *ProfileService) viewer(ctx context.Context, viewerID string) (*models.User, error) {
	oid, err := bson.ObjectIDFromHex(viewerID)
	if err != nil {
		return nil, ErrForbidden
	}
	u, err := s.users.FindByID(ctx, oid)
	if err != nil || u.Status != models.StatusApproved {
		return nil, ErrForbidden
	}
	return u, nil
}

// target loads the profile owner and applies the visibility rule; every failure is ErrProfileNotFound.
func (s *ProfileService) target(ctx context.Context, viewer *models.User, id string) (*models.User, error) {
	if id == "me" {
		return viewer, nil
	}
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, ErrProfileNotFound
	}
	t, err := s.users.FindByID(ctx, oid)
	if err != nil || t.Status != models.StatusApproved {
		return nil, ErrProfileNotFound
	}
	if t.ID == viewer.ID {
		return t, nil
	}
	if t.Profile != nil && t.Profile.Visibility == models.ProfileVisibilityMunicipality && !isGovernance(t.Role) {
		sameMunicipality := !t.TenantID.IsZero() && t.TenantID == viewer.TenantID
		if !sameMunicipality && viewer.Role != models.RoleSuperAdmin {
			return nil, ErrProfileNotFound
		}
	}
	return t, nil
}

// Get returns the public profile of id ("me" for the viewer's own).
func (s *ProfileService) Get(ctx context.Context, viewerID, id string) (*models.PublicProfile, error) {
	v, err := s.viewer(ctx, viewerID)
	if err != nil {
		return nil, err
	}
	t, err := s.target(ctx, v, id)
	if err != nil {
		return nil, err
	}
	p := &models.PublicProfile{
		ID: t.ID.Hex(), Name: strings.TrimSpace(t.FirstName + " " + t.LastName), Role: t.Role, PhotoURL: t.PhotoURL,
		IsVerified: t.IsVerified, MemberSince: t.CreatedAt, IsMe: t.ID == v.ID,
	}
	if p.PostCount, err = s.posts.CountPostsByAuthor(ctx, t.ID); err != nil {
		return nil, err
	}
	if t.Role == models.RoleSuperAdmin {
		return p, nil // the Platform Admin: name, photo and role only
	}
	p.Municipality = t.Municipality
	p.Province = t.Province
	if isGovernance(t.Role) {
		p.Position = t.Position // staff: title and municipality, nothing they wrote about themselves
		return p, nil
	}
	if pr := t.Profile; pr != nil {
		p.Headline, p.Bio, p.Crops = pr.Headline, pr.Bio, pr.Crops
		if pr.ShowBarangay {
			p.Barangay = t.Barangay
		}
	}
	if p.IsMe {
		own := models.UserProfile{Visibility: models.ProfileVisibilityMembers}
		if t.Profile != nil {
			own = *t.Profile
			if own.Visibility == "" {
				own.Visibility = models.ProfileVisibilityMembers
			}
		}
		p.Settings = &own
	}
	return p, nil
}

// Posts returns a page of the profile owner's posts (newest first); before is the id of the last post already shown.
func (s *ProfileService) Posts(ctx context.Context, viewerID, id, before string, limit int) ([]models.Post, error) {
	v, err := s.viewer(ctx, viewerID)
	if err != nil {
		return nil, err
	}
	t, err := s.target(ctx, v, id)
	if err != nil {
		return nil, err
	}
	var cursor bson.ObjectID
	if before != "" {
		if cursor, err = bson.ObjectIDFromHex(before); err != nil {
			return nil, errors.New("invalid cursor")
		}
	}
	if limit <= 0 || limit > profilePostsMax {
		limit = profilePostsMax
	}
	return s.comm.ListAuthorPosts(ctx, t.ID, v.ID, cursor, int64(limit))
}

// Update changes the signed-in member's own profile. Staff and the Platform Admin have none to edit.
func (s *ProfileService) Update(ctx context.Context, actorID string, req models.UpdatePublicProfileRequest) (*models.PublicProfile, error) {
	v, err := s.viewer(ctx, actorID)
	if err != nil {
		return nil, err
	}
	if isGovernance(v.Role) {
		return nil, errors.New("staff profiles show only your name, photo and job title")
	}
	pr := models.UserProfile{}
	if v.Profile != nil {
		pr = *v.Profile
	}
	if req.Headline != nil {
		pr.Headline = clean(*req.Headline, profileHeadlineMax)
	}
	if req.Bio != nil {
		pr.Bio = cleanText(*req.Bio, profileBioMax)
	}
	if req.Crops != nil {
		if len(*req.Crops) > profileCropsMax {
			return nil, fmt.Errorf("add at most %d crops", profileCropsMax)
		}
		seen := map[string]bool{}
		crops := []string{}
		for _, c := range *req.Crops {
			c = clean(c, profileCropMax)
			if c == "" || seen[strings.ToLower(c)] {
				continue
			}
			seen[strings.ToLower(c)] = true
			crops = append(crops, c)
		}
		pr.Crops = crops
	}
	if req.ShowBarangay != nil {
		pr.ShowBarangay = *req.ShowBarangay
	}
	if req.Visibility != nil {
		switch *req.Visibility {
		case models.ProfileVisibilityMembers, models.ProfileVisibilityMunicipality:
			pr.Visibility = *req.Visibility
		default:
			return nil, errors.New("choose who can see your profile from the list")
		}
	}
	if err := s.users.Update(ctx, v.ID, bson.M{"profile": pr}); err != nil {
		return nil, err
	}
	return s.Get(ctx, actorID, "me")
}
