package database

import (
	"testing"
	"time"
)

func TestClientOptions(t *testing.T) {
	o := clientOptions("mongodb://localhost:27017", Pool{MaxSize: 50, MinSize: 2, MaxIdle: time.Minute, SelectionTO: 3 * time.Second, ConnectTO: 4 * time.Second})
	if *o.MaxPoolSize != 50 || *o.MinPoolSize != 2 || *o.MaxConnIdleTime != time.Minute || *o.ServerSelectionTimeout != 3*time.Second || *o.ConnectTimeout != 4*time.Second {
		t.Errorf("pool settings were not applied: %+v", o)
	}
	if o.RetryReads == nil || !*o.RetryReads || o.RetryWrites == nil || !*o.RetryWrites {
		t.Error("retryable reads and writes must be on")
	}
	if o.WriteConcern == nil || o.WriteConcern.W != "majority" {
		t.Errorf("write concern: %+v, want majority", o.WriteConcern)
	}
	// a connection string that picks its own write concern is respected
	if o := clientOptions("mongodb://localhost:27017/?w=1", DefaultPool()); o.WriteConcern == nil || o.WriteConcern.W != 1 {
		t.Errorf("the URI's write concern was overridden: %+v", o.WriteConcern)
	}
}
