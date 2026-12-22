package repository

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// ErrUserNotFound is returned when a user lookup finds no results.
var ErrUserNotFound = errors.New("user not found")

// ErrDuplicateEmail is returned when an insert violates the unique email index.
var ErrDuplicateEmail = errors.New("email already registered")

// UserRepository handles all user-related database operations.
type UserRepository struct {
	coll *mongo.Collection
}

// NewUserRepository creates a new UserRepository and ensures indexes.
func NewUserRepository(coll *mongo.Collection) *UserRepository {
	repo := &UserRepository{coll: coll}
	repo.ensureIndexes()
	return repo
}

// ensureIndexes creates the unique index on the email field.
func (r *UserRepository) ensureIndexes() {
	indexModel := mongo.IndexModel{
		Keys:    bson.D{{Key: "email", Value: 1}},
		Options: options.Index().SetUnique(true),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = r.coll.Indexes().CreateOne(ctx, indexModel)
	_, _ = r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "role", Value: 1}, {Key: "status", Value: 1}}},
	})
	// The admin lists page newest first by (created_at, _id): the platform's whole list, and one municipality's.
	listCtx, listCancel := context.WithTimeout(context.Background(), indexBuildTimeout)
	defer listCancel()
	_, _ = r.coll.Indexes().CreateMany(listCtx, []mongo.IndexModel{
		ix("created_at", -1, "_id", -1),
		ix("tenant_id", 1, "created_at", -1, "_id", -1),
	})
	// One account per phone number (E.164, see service.normalizePhone). Partial, so accounts without a number do not collide. If
	// older data already holds a duplicate the index cannot be built: say so loudly instead of running without it.
	if _, err := r.coll.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "phone", Value: 1}},
		Options: options.Index().SetUnique(true).SetName("phone_unique").SetPartialFilterExpression(bson.M{"phone": bson.M{"$type": "string", "$gt": ""}}),
	}); err != nil {
		log.Printf("❌ the unique phone-number index could not be created (duplicate numbers in existing accounts?): %v", err)
	}
}

// Create inserts a new user into the database.
func (r *UserRepository) Create(ctx context.Context, user *models.User) error {
	user.CreatedAt = time.Now()
	user.UpdatedAt = time.Now()

	_, err := r.coll.InsertOne(ctx, user)
	if err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return ErrDuplicateEmail
		}
		return fmt.Errorf("insert user: %w", err)
	}
	return nil
}

// ApproveLegacyStatus sets status approved on accounts that have no status at all (created before approvals existed; they were
// active). Without it such an account could sign in but every later check refused it. Idempotent; returns how many it changed.
func (r *UserRepository) ApproveLegacyStatus(ctx context.Context) (int64, error) {
	res, err := r.coll.UpdateMany(ctx, bson.M{"status": bson.M{"$exists": false}}, bson.M{"$set": bson.M{"status": models.StatusApproved}})
	if err != nil {
		return 0, fmt.Errorf("approve legacy accounts: %w", err)
	}
	return res.ModifiedCount, nil
}

// FindByEmail looks up a user by email address (case-insensitive).
func (r *UserRepository) FindByEmail(ctx context.Context, email string) (*models.User, error) {
	trimmed := strings.ToLower(strings.TrimSpace(email))
	var user models.User
	// Case-insensitive regex matching for email lookup
	pattern := bson.M{"$regex": "^" + regexp.QuoteMeta(trimmed) + "$", "$options": "i"} // exact: a cut-short address must not match
	err := r.coll.FindOne(ctx, bson.M{"email": pattern}).Decode(&user)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("find user by email: %w", err)
	}
	return &user, nil
}

// FindByID looks up a user by ObjectID.
func (r *UserRepository) FindByID(ctx context.Context, id bson.ObjectID) (*models.User, error) {
	var user models.User
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&user)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("find user by id: %w", err)
	}
	return &user, nil
}

// Update performs a partial update on the user document.
func (r *UserRepository) Update(ctx context.Context, id bson.ObjectID, update bson.M) error {
	update["updated_at"] = time.Now()
	result, err := r.coll.UpdateByID(ctx, id, bson.M{"$set": update})
	if err != nil {
		return fmt.Errorf("update user: %w", err)
	}
	if result.MatchedCount == 0 {
		return ErrUserNotFound
	}
	return nil
}

// BumpTokenVersion invalidates the person's sessions (see User.TokenVersion).
func (r *UserRepository) BumpTokenVersion(ctx context.Context, id bson.ObjectID) error {
	if _, err := r.coll.UpdateByID(ctx, id, bson.M{"$inc": bson.M{"token_version": 1}}); err != nil {
		return fmt.Errorf("bump token version: %w", err)
	}
	return nil
}

// DeleteInvited removes an account that was invited and never accepted (it still has to set its password). It reports
// false when there was no such account, so an account that already signed in is never deleted by this.
func (r *UserRepository) DeleteInvited(ctx context.Context, id bson.ObjectID) (bool, error) {
	res, err := r.coll.DeleteOne(ctx, bson.M{"_id": id, "must_set_password": true})
	if err != nil {
		return false, fmt.Errorf("delete invited user: %w", err)
	}
	return res.DeletedCount == 1, nil
}

// TouchLogin records a sign-in time without changing the profile's updated_at.
func (r *UserRepository) TouchLogin(ctx context.Context, id bson.ObjectID, at time.Time) error {
	if _, err := r.coll.UpdateByID(ctx, id, bson.M{"$set": bson.M{"last_login_at": at}}); err != nil {
		return fmt.Errorf("record login time: %w", err)
	}
	return nil
}

// FindUsers returns users matching a BSON filter query, sorted by created_at descending.
func (r *UserRepository) FindUsers(ctx context.Context, filter bson.M) ([]models.User, error) {
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}})
	// unbounded: a general filter used by about 17 callers. Most match a handful (a municipality's admins); the staff list
	// (user_service) and the farmer analytics return a whole municipality and still need paging (SCALING_STATUS.md). The admin user list
	// uses FindUsersPage.
	cursor, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, fmt.Errorf("find users: %w", err)
	}
	defer cursor.Close(ctx)

	var users []models.User
	if err := cursor.All(ctx, &users); err != nil {
		return nil, fmt.Errorf("decode users: %w", err)
	}
	if users == nil {
		users = []models.User{}
	}
	return users, nil
}

// FindUsersPage is FindUsers for the admin lists: newest first, one page at a time (no limit = MaxUnpaged accounts, never the whole
// collection). before is the id of the last account the client already has.
func (r *UserRepository) FindUsersPage(ctx context.Context, filter bson.M, page Page) ([]models.User, error) {
	page = page.orDefault(MaxUnpaged)
	if err := page.older(ctx, r.coll, filter, "created_at", "tenant_id"); err != nil {
		return nil, err
	}
	cursor, err := r.coll.Find(ctx, filter, page.find("created_at"))
	if err != nil {
		return nil, fmt.Errorf("find users: %w", err)
	}
	defer cursor.Close(ctx)
	users := []models.User{}
	if err := cursor.All(ctx, &users); err != nil {
		return nil, fmt.Errorf("decode users: %w", err)
	}
	return users, nil
}

// SearchMembersByName finds approved members whose first or last name starts with prefix (case-insensitive), at most limit of them.
func (r *UserRepository) SearchMembersByName(ctx context.Context, prefix string, exclude []bson.ObjectID, limit int64) ([]models.User, error) {
	re := bson.Regex{Pattern: "^" + QuoteSearch(prefix), Options: "i"}
	filter := bson.M{
		"status": models.StatusApproved,
		"role":   bson.M{"$in": []models.Role{models.RoleFarmer, models.RoleBuyer, models.RoleSupplier}},
		"$or":    []bson.M{{"first_name": re}, {"last_name": re}},
	}
	if len(exclude) > 0 {
		filter["_id"] = bson.M{"$nin": exclude}
	}
	cursor, err := r.coll.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "first_name", Value: 1}}).SetLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("search members: %w", err)
	}
	defer cursor.Close(ctx)
	users := []models.User{}
	if err := cursor.All(ctx, &users); err != nil {
		return nil, fmt.Errorf("decode users: %w", err)
	}
	return users, nil
}

// FindByIDs loads several users at once (unknown ids are simply missing).
func (r *UserRepository) FindByIDs(ctx context.Context, ids []bson.ObjectID) ([]models.User, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	// unbounded: bounded by the ids the caller passes
	cursor, err := r.coll.Find(ctx, bson.M{"_id": bson.M{"$in": ids}})
	if err != nil {
		return nil, fmt.Errorf("find users: %w", err)
	}
	defer cursor.Close(ctx)
	var users []models.User
	if err := cursor.All(ctx, &users); err != nil {
		return nil, fmt.Errorf("decode users: %w", err)
	}
	return users, nil
}

// Unset removes fields from the user document.
func (r *UserRepository) Unset(ctx context.Context, id bson.ObjectID, fields ...string) error {
	unset := bson.M{}
	for _, f := range fields {
		unset[f] = ""
	}
	if _, err := r.coll.UpdateByID(ctx, id, bson.M{"$unset": unset}); err != nil {
		return fmt.Errorf("unset user fields: %w", err)
	}
	return nil
}

// Count returns how many users match filter.
func (r *UserRepository) Count(ctx context.Context, filter bson.M) (int64, error) {
	n, err := r.coll.CountDocuments(ctx, filter)
	if err != nil {
		return 0, fmt.Errorf("count users: %w", err)
	}
	return n, nil
}

// UpdateMany applies a $set to every user matching filter and returns how many were changed.
func (r *UserRepository) UpdateMany(ctx context.Context, filter bson.M, set bson.M) (int64, error) {
	set["updated_at"] = time.Now()
	res, err := r.coll.UpdateMany(ctx, filter, bson.M{"$set": set})
	if err != nil {
		return 0, fmt.Errorf("update users: %w", err)
	}
	return res.ModifiedCount, nil
}

// UpdateStatus updates the status and is_verified fields for a user.
func (r *UserRepository) UpdateStatus(ctx context.Context, id bson.ObjectID, status string) error {
	isVerified := status == models.StatusApproved
	return r.Update(ctx, id, bson.M{
		"status":      status,
		"is_verified": isVerified,
	})
}

// SetAIConsent records (or, with nil, removes) a member's acceptance of the AI assistant notice.
func (r *UserRepository) SetAIConsent(ctx context.Context, id bson.ObjectID, c *models.AIConsent) error {
	update := bson.M{"$unset": bson.M{"ai_consent": ""}}
	if c != nil {
		update = bson.M{"$set": bson.M{"ai_consent": c}}
	}
	res, err := r.coll.UpdateByID(ctx, id, update)
	if err != nil {
		return fmt.Errorf("update ai consent: %w", err)
	}
	if res.MatchedCount == 0 {
		return ErrUserNotFound
	}
	return nil
}

// SetMFAPending stores a TOTP secret the person has been shown but has not confirmed yet (replacing an earlier one).
func (r *UserRepository) SetMFAPending(ctx context.Context, id bson.ObjectID, v models.SealedValue) error {
	res, err := r.coll.UpdateOne(ctx, bson.M{"_id": id, "mfa.enabled": bson.M{"$ne": true}}, bson.M{"$set": bson.M{"mfa.pending": v, "mfa.enabled": false, "mfa.last_step": int64(0)}})
	if err != nil {
		return fmt.Errorf("store pending mfa secret: %w", err)
	}
	if res.MatchedCount == 0 {
		return ErrMFAAlreadyOn
	}
	return nil
}

// ErrMFAAlreadyOn is returned when MFA is already enabled for the account.
var ErrMFAAlreadyOn = errors.New("two-step sign-in is already on")

// EnableMFA turns MFA on in one conditional update: the pending secret becomes the active one, the confirming code's step is
// recorded (so that very code cannot be used again), and the hashed recovery codes are stored. false = it was already on or
// nothing was pending.
func (r *UserRepository) EnableMFA(ctx context.Context, id bson.ObjectID, pending models.SealedValue, step int64, recovery []string) (bool, error) {
	now := time.Now()
	res, err := r.coll.UpdateOne(ctx, bson.M{"_id": id, "mfa.enabled": false, "mfa.pending.ct": pending.Ciphertext},
		bson.M{"$set": bson.M{"mfa.enabled": true, "mfa.secret": pending, "mfa.last_step": step, "mfa.recovery": recovery, "mfa.enabled_at": now, "updated_at": now}, "$unset": bson.M{"mfa.pending": ""}})
	if err != nil {
		return false, fmt.Errorf("enable mfa: %w", err)
	}
	return res.ModifiedCount == 1, nil
}

// AdvanceTOTPStep records step as used if it is later than the last one; false means the code was already used.
func (r *UserRepository) AdvanceTOTPStep(ctx context.Context, id bson.ObjectID, step int64) (bool, error) {
	res, err := r.coll.UpdateOne(ctx, bson.M{"_id": id, "mfa.enabled": true, "mfa.last_step": bson.M{"$lt": step}}, bson.M{"$set": bson.M{"mfa.last_step": step}})
	if err != nil {
		return false, fmt.Errorf("record totp step: %w", err)
	}
	return res.ModifiedCount == 1, nil
}

// SpendRecoveryCode removes one recovery code (by hash) atomically; false means there was no such unused code.
func (r *UserRepository) SpendRecoveryCode(ctx context.Context, id bson.ObjectID, hash string) (bool, error) {
	res, err := r.coll.UpdateOne(ctx, bson.M{"_id": id, "mfa.enabled": true, "mfa.recovery": hash}, bson.M{"$pull": bson.M{"mfa.recovery": hash}})
	if err != nil {
		return false, fmt.Errorf("spend recovery code: %w", err)
	}
	return res.ModifiedCount == 1, nil
}

// DisableMFA removes the person's MFA set-up.
func (r *UserRepository) DisableMFA(ctx context.Context, id bson.ObjectID) error {
	if _, err := r.coll.UpdateByID(ctx, id, bson.M{"$unset": bson.M{"mfa": ""}, "$set": bson.M{"updated_at": time.Now()}}); err != nil {
		return fmt.Errorf("disable mfa: %w", err)
	}
	return nil
}

// TransitionStatus moves an account from one status to another in one conditional update: it applies only if the account still has the
// status the caller loaded, so of two requests with the same view only one wins. false = someone else changed it first.
func (r *UserRepository) TransitionStatus(ctx context.Context, id bson.ObjectID, from, to, reason string, now time.Time) (bool, error) {
	set := bson.M{"status": to, "is_verified": to == models.StatusApproved, "status_reason": reason, "status_changed_at": now, "updated_at": now}
	res, err := r.coll.UpdateOne(ctx, bson.M{"_id": id, "status": from}, bson.M{"$set": set})
	if err != nil {
		return false, fmt.Errorf("change account status: %w", err)
	}
	return res.MatchedCount == 1, nil
}

// ErrPhoneNotFound is returned by FindByPhone when no account uses the number.
var ErrPhoneNotFound = errors.New("no account with that phone number")

// FindByPhone finds the account that uses a number (already normalized).
func (r *UserRepository) FindByPhone(ctx context.Context, phone string) (*models.User, error) {
	var u models.User
	if err := r.coll.FindOne(ctx, bson.M{"phone": phone}).Decode(&u); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrPhoneNotFound
		}
		return nil, fmt.Errorf("find user by phone: %w", err)
	}
	return &u, nil
}

// WithOtherMFAKeyVersion lists people whose active two-step secret was sealed with a key other than version (for rotation).
func (r *UserRepository) WithOtherMFAKeyVersion(ctx context.Context, version uint32) ([]models.User, error) {
	return r.FindUsers(ctx, bson.M{"mfa.secret": bson.M{"$exists": true}, "mfa.secret.v": bson.M{"$ne": version}})
}

// ReplaceMFASecret swaps a sealed two-step secret for a re-sealed copy of the same secret, only if it still carries oldVersion
// and the old nonce (a secret the person changed meanwhile is left alone).
func (r *UserRepository) ReplaceMFASecret(ctx context.Context, id bson.ObjectID, old, sealed models.SealedValue) (bool, error) {
	res, err := r.coll.UpdateOne(ctx, bson.M{"_id": id, "mfa.secret.v": old.Version, "mfa.secret.nonce": old.Nonce}, bson.M{"$set": bson.M{"mfa.secret": sealed}})
	if err != nil {
		return false, fmt.Errorf("re-seal mfa secret: %w", err)
	}
	return res.ModifiedCount == 1, nil
}

// SearchTenantFarmers finds approved farmers of one municipality whose name contains every word of q (literal, case-insensitive), at most limit.
func (r *UserRepository) SearchTenantFarmers(ctx context.Context, tenant bson.ObjectID, q string, limit int64) ([]models.User, error) {
	and := bson.A{}
	for _, w := range strings.Fields(QuoteSearch(q)) {
		re := bson.Regex{Pattern: w, Options: "i"}
		and = append(and, bson.M{"$or": bson.A{bson.M{"first_name": re}, bson.M{"last_name": re}}})
	}
	if len(and) == 0 {
		return []models.User{}, nil
	}
	cur, err := r.coll.Find(ctx, bson.M{"tenant_id": tenant, "role": models.RoleFarmer, "status": models.StatusApproved, "$and": and},
		options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}, {Key: "_id", Value: -1}}).SetLimit(limit)) // the (tenant_id, created_at) index orders it
	if err != nil {
		return nil, fmt.Errorf("search farmers: %w", err)
	}
	defer cur.Close(ctx)
	out := []models.User{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode farmers: %w", err)
	}
	return out, nil
}
