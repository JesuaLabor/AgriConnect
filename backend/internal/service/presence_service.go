package service

import (
	"context"
	"errors"
	"sort"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// MaxPresenceIDs is how many people one presence question may name.
const MaxPresenceIDs = 50

// ErrTooManyPresenceIDs is returned when a question names more than MaxPresenceIDs people.
var ErrTooManyPresenceIDs = errors.New("ask about at most 50 people at a time")

// presenceSource says who has the app open (the live-event hub; see package events).
type presenceSource interface {
	Online(ctx context.Context, ids []string) map[string]bool
}

// PresenceService answers "who of these people is online?" for the green dot. Online means a live-event stream is open (the app is open
// and in view). Nothing is stored: no history, no "last seen". Any signed-in member may ask, except that a pair with a block either way
// never sees each other, and the Platform Admin and accounts that are not approved are never reported.
type PresenceService struct {
	users  *repository.UserRepository
	social *repository.SocialRepository
	src    presenceSource
}

// NewPresenceService returns a PresenceService.
func NewPresenceService(users *repository.UserRepository, social *repository.SocialRepository, src presenceSource) *PresenceService {
	return &PresenceService{users: users, social: social, src: src}
}

// Online returns the ids, out of those asked about, that are online and may be shown to callerID (sorted, no duplicates).
func (s *PresenceService) Online(ctx context.Context, callerID string, ids []string) ([]string, error) {
	if len(ids) > MaxPresenceIDs {
		return nil, ErrTooManyPresenceIDs
	}
	caller, err := bson.ObjectIDFromHex(callerID)
	if err != nil {
		return nil, ErrForbidden
	}
	asked := make([]string, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		if _, err := bson.ObjectIDFromHex(id); err == nil && !seen[id] { // anything that is not an id is ignored
			seen[id] = true
			asked = append(asked, id)
		}
	}
	on := s.src.Online(ctx, asked)
	oids := make([]bson.ObjectID, 0, len(on))
	for id := range on {
		oid, _ := bson.ObjectIDFromHex(id)
		oids = append(oids, oid)
	}
	out := []string{}
	if len(oids) == 0 {
		return out, nil
	}
	users, err := s.users.FindByIDs(ctx, oids)
	if err != nil {
		return nil, err
	}
	hidden, err := s.social.Hidden(ctx, caller)
	if err != nil {
		return nil, err
	}
	blocked := map[bson.ObjectID]bool{}
	for _, h := range hidden {
		blocked[h] = true
	}
	for _, u := range users {
		if u.Status != models.StatusApproved || u.Role == models.RoleSuperAdmin || blocked[u.ID] {
			continue
		}
		out = append(out, u.ID.Hex())
	}
	sort.Strings(out)
	return out, nil
}
