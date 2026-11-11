package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// ErrAINotFound is returned when an AI record (connection, conversation) does not exist or is not the caller's.
var ErrAINotFound = errors.New("not found")

// AIRepository stores the AI connections, conversations and usage counters.
type AIRepository struct {
	settings, conversations, messages, usage, actions *mongo.Collection
}

// NewAIRepository creates the repository and its indexes (conversations, messages and usage expire on their own).
func NewAIRepository(db *mongo.Database) *AIRepository {
	r := &AIRepository{settings: db.Collection("ai_settings"), conversations: db.Collection("ai_conversations"), messages: db.Collection("ai_messages"), usage: db.Collection("ai_usage"), actions: db.Collection("ai_actions")}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ttl := options.Index().SetExpireAfterSeconds(0)
	_, _ = r.settings.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "tenant_id", Value: 1}}, Options: options.Index().SetUnique(true)})
	_, _ = r.conversations.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "updated_at", Value: -1}}},
		{Keys: bson.D{{Key: "expires_at", Value: 1}}, Options: ttl},
	})
	_, _ = r.messages.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "conversation_id", Value: 1}, {Key: "created_at", Value: 1}}},
		{Keys: bson.D{{Key: "expires_at", Value: 1}}, Options: ttl},
	})
	_, _ = r.usage.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "user_id", Value: 1}, {Key: "day", Value: 1}}, Options: options.Index().SetUnique(true)},
		{Keys: bson.D{{Key: "expires_at", Value: 1}}, Options: ttl},
	})
	_, _ = r.actions.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "status", Value: 1}, {Key: "expires_at", Value: 1}}},
		{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "status", Value: 1}, {Key: "created_at", Value: -1}}},
		{Keys: bson.D{{Key: "purge_at", Value: 1}}, Options: ttl},
	})
	return r
}

// ---- actions the person must confirm ----

// CreateAction stores a proposed write.
func (r *AIRepository) CreateAction(ctx context.Context, a *models.AIPendingAction) error {
	res, err := r.actions.InsertOne(ctx, a)
	if err != nil {
		return fmt.Errorf("insert ai action: %w", err)
	}
	if id, ok := res.InsertedID.(bson.ObjectID); ok {
		a.ID = id
	}
	return nil
}

// CountWaiting counts the person's actions that still wait for an answer.
func (r *AIRepository) CountWaiting(ctx context.Context, userID bson.ObjectID, now time.Time) (int64, error) {
	return r.actions.CountDocuments(ctx, bson.M{"user_id": userID, "status": models.AIPending, "expires_at": bson.M{"$gt": now}})
}

// Action returns one of the person's own actions (another person's, or another tenant's, is not found).
func (r *AIRepository) Action(ctx context.Context, id, tenantID, userID bson.ObjectID) (*models.AIPendingAction, error) {
	var a models.AIPendingAction
	if err := r.actions.FindOne(ctx, bson.M{"_id": id, "tenant_id": tenantID, "user_id": userID}).Decode(&a); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrAINotFound
		}
		return nil, fmt.Errorf("find ai action: %w", err)
	}
	return &a, nil
}

// ClaimAction moves an action from pending to running when it is the person's own and has not expired. It is a single conditional
// update, so a double click, a replay or two tabs run it once: the second claim finds nothing.
func (r *AIRepository) ClaimAction(ctx context.Context, id, tenantID, userID bson.ObjectID, now time.Time) (*models.AIPendingAction, error) {
	var a models.AIPendingAction
	err := r.actions.FindOneAndUpdate(ctx,
		bson.M{"_id": id, "tenant_id": tenantID, "user_id": userID, "status": models.AIPending, "expires_at": bson.M{"$gt": now}},
		bson.M{"$set": bson.M{"status": models.AIRunning}}, options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&a)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrAINotFound
		}
		return nil, fmt.Errorf("claim ai action: %w", err)
	}
	return &a, nil
}

// FinishAction records how a claimed action ended.
func (r *AIRepository) FinishAction(ctx context.Context, id bson.ObjectID, status, message, resultID string) error {
	_, err := r.actions.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": bson.M{"status": status, "message": message, "result_id": resultID}})
	return err
}

// CancelAction ends a waiting action. It reports whether this call cancelled it.
func (r *AIRepository) CancelAction(ctx context.Context, id, tenantID, userID bson.ObjectID) (bool, error) {
	res, err := r.actions.UpdateOne(ctx, bson.M{"_id": id, "tenant_id": tenantID, "user_id": userID, "status": models.AIPending},
		bson.M{"$set": bson.M{"status": models.AICancelled, "message": "Cancelled."}})
	if err != nil {
		return false, fmt.Errorf("cancel ai action: %w", err)
	}
	return res.ModifiedCount == 1, nil
}

// ActionsConfirmedSince counts the tenant's actions that ended as done, by tool (no names).
func (r *AIRepository) ActionsConfirmedSince(ctx context.Context, tenantID bson.ObjectID, since time.Time) (map[string]int, error) {
	cur, err := r.actions.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"tenant_id": tenantID, "status": models.AIDone, "created_at": bson.M{"$gte": since}}}},
		{{Key: "$group", Value: bson.M{"_id": "$tool", "n": bson.M{"$sum": 1}}}},
	})
	if err != nil {
		return nil, fmt.Errorf("count ai actions: %w", err)
	}
	defer cur.Close(ctx)
	var rows []struct {
		Tool string `bson:"_id"`
		N    int    `bson:"n"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, r := range rows {
		out[r.Tool] = r.N
	}
	return out, nil
}

// ---- connection ----

// Settings returns a tenant's connection, or ErrAINotFound.
func (r *AIRepository) Settings(ctx context.Context, tenantID bson.ObjectID) (*models.AISettings, error) {
	var s models.AISettings
	if err := r.settings.FindOne(ctx, bson.M{"tenant_id": tenantID}).Decode(&s); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrAINotFound
		}
		return nil, fmt.Errorf("find ai settings: %w", err)
	}
	return &s, nil
}

// SaveSettings creates or replaces a tenant's connection.
func (r *AIRepository) SaveSettings(ctx context.Context, s *models.AISettings) error {
	now := time.Now()
	s.UpdatedAt = now
	if s.CreatedAt.IsZero() {
		s.CreatedAt = now
	}
	_, err := r.settings.ReplaceOne(ctx, bson.M{"tenant_id": s.TenantID}, s, options.Replace().SetUpsert(true))
	if err != nil {
		return fmt.Errorf("save ai settings: %w", err)
	}
	return nil
}

// DeleteSettings removes a tenant's connection (and with it the stored key).
func (r *AIRepository) DeleteSettings(ctx context.Context, tenantID bson.ObjectID) error {
	if _, err := r.settings.DeleteOne(ctx, bson.M{"tenant_id": tenantID}); err != nil {
		return fmt.Errorf("delete ai settings: %w", err)
	}
	return nil
}

// SetTestResult records the outcome of a connection test and, when it failed, switches the assistant off.
func (r *AIRepository) SetTestResult(ctx context.Context, tenantID bson.ObjectID, ok, tools bool, errText string, at time.Time) error {
	set := bson.M{"last_test_at": at, "last_test_ok": ok, "supports_tools": ok && tools, "last_test_error": errText, "updated_at": at}
	if !ok {
		set["enabled"] = false
	}
	res, err := r.settings.UpdateOne(ctx, bson.M{"tenant_id": tenantID}, bson.M{"$set": set})
	if err != nil {
		return fmt.Errorf("record ai test: %w", err)
	}
	if res.MatchedCount == 0 {
		return ErrAINotFound
	}
	return nil
}

// WithOtherKeyVersion lists connections whose key was sealed with a key other than version (for rotation).
func (r *AIRepository) WithOtherKeyVersion(ctx context.Context, version uint32) ([]models.AISettings, error) {
	// unbounded: background re-sealing job over the municipalities holding an older key version
	cur, err := r.settings.Find(ctx, bson.M{"key_version": bson.M{"$ne": version}, "key_ciphertext": bson.M{"$exists": true}})
	if err != nil {
		return nil, fmt.Errorf("list ai keys: %w", err)
	}
	defer cur.Close(ctx)
	var out []models.AISettings
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode ai keys: %w", err)
	}
	return out, nil
}

// ReplaceKey swaps a sealed key for a re-sealed copy; it matches only the version it read, so a concurrent change wins.
func (r *AIRepository) ReplaceKey(ctx context.Context, tenantID bson.ObjectID, oldVersion uint32, ct, nonce []byte, version uint32) (bool, error) {
	res, err := r.settings.UpdateOne(ctx, bson.M{"tenant_id": tenantID, "key_version": oldVersion},
		bson.M{"$set": bson.M{"key_ciphertext": ct, "key_nonce": nonce, "key_version": version}})
	if err != nil {
		return false, fmt.Errorf("replace ai key: %w", err)
	}
	return res.ModifiedCount > 0, nil
}

// EnabledCount is how many tenants have the assistant switched on.
func (r *AIRepository) EnabledCount(ctx context.Context) (int, error) {
	n, err := r.settings.CountDocuments(ctx, bson.M{"enabled": true, "tenant_id": bson.M{"$ne": models.PlatformAIOwnerID}})
	return int(n), err
}

// ---- conversations ----

// CreateConversation starts a conversation for a user.
func (r *AIRepository) CreateConversation(ctx context.Context, c *models.AIConversation) error {
	res, err := r.conversations.InsertOne(ctx, c)
	if err != nil {
		return fmt.Errorf("create conversation: %w", err)
	}
	c.ID = res.InsertedID.(bson.ObjectID)
	return nil
}

// Conversation returns one of the user's own conversations; anyone else's is ErrAINotFound.
func (r *AIRepository) Conversation(ctx context.Context, id, tenantID, userID bson.ObjectID) (*models.AIConversation, error) {
	var c models.AIConversation
	if err := r.conversations.FindOne(ctx, bson.M{"_id": id, "tenant_id": tenantID, "user_id": userID}).Decode(&c); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrAINotFound
		}
		return nil, fmt.Errorf("find conversation: %w", err)
	}
	return &c, nil
}

// Conversations lists a user's conversations, newest first.
func (r *AIRepository) Conversations(ctx context.Context, tenantID, userID bson.ObjectID, limit int64) ([]models.AIConversation, error) {
	cur, err := r.conversations.Find(ctx, bson.M{"tenant_id": tenantID, "user_id": userID}, options.Find().SetSort(bson.D{{Key: "updated_at", Value: -1}}).SetLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("list conversations: %w", err)
	}
	defer cur.Close(ctx)
	out := []models.AIConversation{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode conversations: %w", err)
	}
	return out, nil
}

// TouchConversation records activity and moves the expiry date.
func (r *AIRepository) TouchConversation(ctx context.Context, id bson.ObjectID, now, expires time.Time) error {
	_, err := r.conversations.UpdateByID(ctx, id, bson.M{"$set": bson.M{"updated_at": now, "expires_at": expires}})
	return err
}

// DeleteConversation removes one of the user's own conversations and its messages.
func (r *AIRepository) DeleteConversation(ctx context.Context, id, tenantID, userID bson.ObjectID) error {
	res, err := r.conversations.DeleteOne(ctx, bson.M{"_id": id, "tenant_id": tenantID, "user_id": userID})
	if err != nil {
		return fmt.Errorf("delete conversation: %w", err)
	}
	if res.DeletedCount == 0 {
		return ErrAINotFound
	}
	_, err = r.messages.DeleteMany(ctx, bson.M{"conversation_id": id})
	return err
}

// AddMessages stores turns of a conversation.
func (r *AIRepository) AddMessages(ctx context.Context, msgs ...models.AIMessage) error {
	docs := make([]interface{}, len(msgs))
	for i := range msgs {
		docs[i] = msgs[i]
	}
	if _, err := r.messages.InsertMany(ctx, docs); err != nil {
		return fmt.Errorf("add messages: %w", err)
	}
	return nil
}

// Messages returns the last limit messages of a conversation, oldest first.
func (r *AIRepository) Messages(ctx context.Context, conversationID bson.ObjectID, limit int64) ([]models.AIMessage, error) {
	cur, err := r.messages.Find(ctx, bson.M{"conversation_id": conversationID}, options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}, {Key: "_id", Value: -1}}).SetLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	defer cur.Close(ctx)
	var out []models.AIMessage
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode messages: %w", err)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	if out == nil {
		out = []models.AIMessage{}
	}
	return out, nil
}

// ---- usage ----

// AddUsage adds to a user's counters for a day (atomic; the document is created on first use).
func (r *AIRepository) AddUsage(ctx context.Context, tenantID, userID bson.ObjectID, day string, messages, in, out int, expires time.Time) error {
	_, err := r.usage.UpdateOne(ctx, bson.M{"tenant_id": tenantID, "user_id": userID, "day": day},
		bson.M{"$inc": bson.M{"messages": messages, "tokens_in": in, "tokens_out": out}, "$setOnInsert": bson.M{"expires_at": expires}},
		options.UpdateOne().SetUpsert(true))
	if err != nil {
		return fmt.Errorf("add ai usage: %w", err)
	}
	return nil
}

// TokensOn sums a tenant's tokens (input and output) on one day.
func (r *AIRepository) TokensOn(ctx context.Context, tenantID bson.ObjectID, day string) (int, error) {
	rows, err := r.sum(ctx, bson.M{"tenant_id": tenantID, "day": day}, "")
	if err != nil {
		return 0, err
	}
	n := 0
	for _, row := range rows {
		n += row.In + row.Out
	}
	return n, nil
}

// UsageRow is a sum over usage documents.
type UsageRow struct {
	UserID   bson.ObjectID
	Messages int
	In, Out  int
}

func (r *AIRepository) sum(ctx context.Context, match bson.M, groupBy string) ([]UsageRow, error) {
	id := interface{}(nil)
	if groupBy != "" {
		id = "$" + groupBy
	}
	cur, err := r.usage.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: match}},
		{{Key: "$group", Value: bson.M{"_id": id, "messages": bson.M{"$sum": "$messages"}, "in": bson.M{"$sum": "$tokens_in"}, "out": bson.M{"$sum": "$tokens_out"}}}},
	})
	if err != nil {
		return nil, fmt.Errorf("sum ai usage: %w", err)
	}
	defer cur.Close(ctx)
	var raw []struct {
		ID       bson.ObjectID `bson:"_id"`
		Messages int           `bson:"messages"`
		In       int           `bson:"in"`
		Out      int           `bson:"out"`
	}
	if err := cur.All(ctx, &raw); err != nil {
		return nil, fmt.Errorf("decode ai usage: %w", err)
	}
	out := make([]UsageRow, len(raw))
	for i, x := range raw {
		out[i] = UsageRow{UserID: x.ID, Messages: x.Messages, In: x.In, Out: x.Out}
	}
	return out, nil
}

// UsageByUser sums a tenant's usage per user from a day (inclusive).
func (r *AIRepository) UsageByUser(ctx context.Context, tenantID bson.ObjectID, fromDay string) ([]UsageRow, error) {
	return r.sum(ctx, bson.M{"tenant_id": tenantID, "day": bson.M{"$gte": fromDay}}, "user_id")
}

// TokensSince sums one tenant's tokens from a day; with a zero tenant ID, every tenant's.
func (r *AIRepository) TokensSince(ctx context.Context, tenantID bson.ObjectID, fromDay string) (int, error) {
	match := bson.M{"day": bson.M{"$gte": fromDay}}
	if !tenantID.IsZero() {
		match["tenant_id"] = tenantID
	}
	rows, err := r.sum(ctx, match, "")
	if err != nil {
		return 0, err
	}
	n := 0
	for _, row := range rows {
		n += row.In + row.Out
	}
	return n, nil
}

// TokensOnUser sums one person's tokens (input and output) on one day.
func (r *AIRepository) TokensOnUser(ctx context.Context, tenantID, userID bson.ObjectID, day string) (int, error) {
	rows, err := r.sum(ctx, bson.M{"tenant_id": tenantID, "user_id": userID, "day": day}, "")
	if err != nil {
		return 0, err
	}
	n := 0
	for _, row := range rows {
		n += row.In + row.Out
	}
	return n, nil
}

// DeleteUserConversations removes every conversation and message of one person (used when a member withdraws consent).
func (r *AIRepository) DeleteUserConversations(ctx context.Context, tenantID, userID bson.ObjectID) error {
	if _, err := r.messages.DeleteMany(ctx, bson.M{"tenant_id": tenantID, "user_id": userID}); err != nil {
		return fmt.Errorf("delete messages: %w", err)
	}
	if _, err := r.conversations.DeleteMany(ctx, bson.M{"tenant_id": tenantID, "user_id": userID}); err != nil {
		return fmt.Errorf("delete conversations: %w", err)
	}
	return nil
}
