// Package testdb gives tests a throwaway MongoDB database.
package testdb

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/database"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// New connects to TEST_MONGO_URI (skipping the test when unset) and returns a unique empty database
// that is dropped when the test ends.
func New(t *testing.T) *mongo.Database {
	t.Helper()
	uri := os.Getenv("TEST_MONGO_URI")
	if uri == "" {
		t.Skip("TEST_MONGO_URI not set; skipping MongoDB-backed test")
	}
	client, err := database.Connect(uri)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	db := client.Database(fmt.Sprintf("agri_test_%d", time.Now().UnixNano()))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = db.Drop(ctx)
		_ = client.Disconnect(ctx)
	})
	return db
}
