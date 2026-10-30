// Package testdb gives tests a throwaway MongoDB database.
package testdb

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/database"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

var (
	once   sync.Once
	client *mongo.Client
	dbErr  error
	seq    atomic.Int64
	marked sync.Map // tests that already asked to run in parallel (t.Parallel panics when called twice)
)

// New connects to TEST_MONGO_URI (skipping the test when unset) and returns a unique empty database
// that is dropped when the test ends. Every test owns its database, so a test that calls New runs in
// parallel with the others; the one MongoDB client is shared by the whole test process.
func New(t *testing.T) *mongo.Database {
	t.Helper()
	uri := os.Getenv("TEST_MONGO_URI")
	if uri == "" {
		t.Skip("TEST_MONGO_URI not set; skipping MongoDB-backed test")
	}
	if _, again := marked.LoadOrStore(t, true); !again {
		t.Parallel()
	}
	once.Do(func() { client, dbErr = database.Connect(uri) })
	if dbErr != nil {
		t.Fatalf("connect: %v", dbErr)
	}
	db := client.Database(fmt.Sprintf("agri_test_%d_%d", time.Now().UnixNano(), seq.Add(1)))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = db.Drop(ctx)
		marked.Delete(t)
	})
	return db
}
