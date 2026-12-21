package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/agriconnect/backend/internal/models"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type NotificationRepository struct {
	db   *mongo.Database
	coll *mongo.Collection
	// onCreated, when set, is told about every notification after it was saved (it must not block: the push sender hands the work to a goroutine).
	onCreated func(models.Notification)
}

// SetOnCreated sets the function called after a notification was saved.
func (r *NotificationRepository) SetOnCreated(f func(models.Notification)) { r.onCreated = f }

func NewNotificationRepository(db *mongo.Database) *NotificationRepository {
	repo := &NotificationRepository{
		db:   db,
		coll: db.Collection("notifications"),
	}
	repo.ensureIndexes()
	return repo
}

// ensureIndexes: the bell (a person's newest), the unread count every client polls, and the retention sweep (older than a cutoff). Without
// them each of those reads scanned the whole collection.
func (r *NotificationRepository) ensureIndexes() {
	ctx, cancel := context.WithTimeout(context.Background(), indexBuildTimeout)
	defer cancel()
	_, _ = r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		ix("user_id", 1, "created_at", -1),
		ix("user_id", 1, "is_read", 1),
		ix("created_at", 1),
	})
}

// CreateNotification inserts a new notification for a user.
func (r *NotificationRepository) CreateNotification(ctx context.Context, notif *models.Notification) error {
	notif.ID = bson.NewObjectID()
	notif.CreatedAt = time.Now()
	notif.IsRead = false

	_, err := r.coll.InsertOne(ctx, notif)
	if err != nil {
		return fmt.Errorf("create notification: %w", err)
	}
	if r.onCreated != nil {
		r.onCreated(*notif)
	}
	return nil
}

// ListUserNotifications returns notifications for a specific user, newest first.
func (r *NotificationRepository) ListUserNotifications(ctx context.Context, userID bson.ObjectID, limit int) ([]models.Notification, error) {
	if limit <= 0 {
		limit = 30
	}
	opts := options.Find().SetSort(bson.M{"created_at": -1}).SetLimit(int64(limit))
	cursor, err := r.coll.Find(ctx, bson.M{"user_id": userID}, opts)
	if err != nil {
		return nil, fmt.Errorf("list notifications: %w", err)
	}
	defer cursor.Close(ctx)

	var notifications []models.Notification
	if err := cursor.All(ctx, &notifications); err != nil {
		return nil, fmt.Errorf("decode notifications: %w", err)
	}
	if notifications == nil {
		notifications = []models.Notification{}
	}
	return notifications, nil
}

// GetUnreadCount returns the count of unread notifications for a user.
// A non-empty link counts only the notifications that open that page (e.g. "/produce/orders").
func (r *NotificationRepository) GetUnreadCount(ctx context.Context, userID bson.ObjectID, link string) (int, error) {
	filter := bson.M{"user_id": userID, "is_read": false}
	if link != "" {
		filter["link"] = link
	}
	count, err := r.coll.CountDocuments(ctx, filter)
	if err != nil {
		return 0, fmt.Errorf("count unread notifications: %w", err)
	}
	return int(count), nil
}

// MarkAsRead marks a specific notification as read.
func (r *NotificationRepository) MarkAsRead(ctx context.Context, userID bson.ObjectID, notifID bson.ObjectID) error {
	filter := bson.M{"_id": notifID, "user_id": userID}
	update := bson.M{"$set": bson.M{"is_read": true}}
	_, err := r.coll.UpdateOne(ctx, filter, update)
	if err != nil {
		return fmt.Errorf("mark notification read: %w", err)
	}
	return nil
}

// MarkAllAsRead marks all notifications for a user as read.
// A non-empty link marks only the notifications that open that page.
func (r *NotificationRepository) MarkAllAsRead(ctx context.Context, userID bson.ObjectID, link string) error {
	filter := bson.M{"user_id": userID, "is_read": false}
	if link != "" {
		filter["link"] = link
	}
	update := bson.M{"$set": bson.M{"is_read": true}}
	_, err := r.coll.UpdateMany(ctx, filter, update)
	if err != nil {
		return fmt.Errorf("mark all notifications read: %w", err)
	}
	return nil
}

// CreateMany inserts one notification per element in a single batch.
func (r *NotificationRepository) CreateMany(ctx context.Context, notifs []models.Notification) error {
	if len(notifs) == 0 {
		return nil
	}
	now := time.Now()
	docs := make([]any, len(notifs))
	for i := range notifs {
		notifs[i].ID = bson.NewObjectID()
		notifs[i].CreatedAt = now
		notifs[i].IsRead = false
		docs[i] = notifs[i]
	}
	if _, err := r.coll.InsertMany(ctx, docs); err != nil {
		return fmt.Errorf("create notifications: %w", err)
	}
	if r.onCreated != nil {
		for _, nt := range notifs {
			r.onCreated(nt)
		}
	}
	return nil
}

// DeleteBefore deletes notifications older than cutoff and returns how many (the retention sweep).
func (r *NotificationRepository) DeleteBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	res, err := r.coll.DeleteMany(ctx, bson.M{"created_at": bson.M{"$lt": cutoff}})
	if err != nil {
		return 0, fmt.Errorf("delete old notifications: %w", err)
	}
	return res.DeletedCount, nil
}
