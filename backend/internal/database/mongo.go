package database

import (
	"context"
	"fmt"
	"log"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/writeconcern"
)

// Pool is how the one MongoDB client is sized. A client is shared by the whole process, so these numbers are per API copy: the sum over all
// copies must stay below the cluster's connection limit (Atlas M30: about 3,000).
type Pool struct {
	MaxSize     uint64        // most open connections to the cluster (the driver's default is 100)
	MinSize     uint64        // connections kept warm
	MaxIdle     time.Duration // an idle connection is closed after this (0 = never)
	SelectionTO time.Duration // wait for a usable server before an operation fails (the driver's default is 30 s: too long for a request)
	ConnectTO   time.Duration // wait for a new connection to open
}

// DefaultPool is a safe starting point for one API copy.
func DefaultPool() Pool {
	return Pool{MaxSize: 100, MinSize: 0, MaxIdle: 5 * time.Minute, SelectionTO: 10 * time.Second, ConnectTO: 10 * time.Second}
}

// clientOptions builds the client settings. Retryable reads and writes stay on (the driver's default, set explicitly so it is visible), and
// unless the connection string chooses a write concern itself every write waits for a majority of the replica set to have it, so a failover
// cannot lose an order, a payment or an audit entry that was answered as saved.
func clientOptions(uri string, p Pool) *options.ClientOptions {
	o := options.Client().ApplyURI(uri).
		SetMaxPoolSize(p.MaxSize).
		SetMinPoolSize(p.MinSize).
		SetMaxConnIdleTime(p.MaxIdle).
		SetServerSelectionTimeout(p.SelectionTO).
		SetConnectTimeout(p.ConnectTO).
		SetRetryReads(true).
		SetRetryWrites(true)
	if o.WriteConcern == nil {
		o.SetWriteConcern(writeconcern.Majority())
	}
	return o
}

// Connect establishes a connection to MongoDB with the default pool and verifies it with a ping.
func Connect(uri string) (*mongo.Client, error) { return ConnectWith(uri, DefaultPool()) }

// ConnectWith is Connect with an explicit pool.
func ConnectWith(uri string, p Pool) (*mongo.Client, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client, err := mongo.Connect(clientOptions(uri, p))
	if err != nil {
		return nil, fmt.Errorf("failed to create mongo client: %w", err)
	}

	if err := client.Ping(ctx, nil); err != nil {
		return nil, fmt.Errorf("failed to ping mongo: %w", err)
	}

	log.Println("✅ Connected to MongoDB")
	return client, nil
}

// GetCollection returns a handle to a specific MongoDB collection.
func GetCollection(client *mongo.Client, dbName, collName string) *mongo.Collection {
	return client.Database(dbName).Collection(collName)
}
