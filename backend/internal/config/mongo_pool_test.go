package config

import (
	"testing"
	"time"
)

func TestMongoPoolFallsBackOnNonsense(t *testing.T) {
	good := (&Config{MongoMaxPool: 40, MongoMinPool: 5, MongoMaxIdleSeconds: 60, MongoSelectSeconds: 4}).MongoPool()
	if good.MaxSize != 40 || good.MinSize != 5 || good.MaxIdle != time.Minute || good.SelectionTO != 4*time.Second {
		t.Errorf("good settings: %+v", good)
	}
	bad := (&Config{MongoMaxPool: -3, MongoMinPool: 500, MongoMaxIdleSeconds: -1, MongoSelectSeconds: 0}).MongoPool()
	if bad.MaxSize != 100 || bad.MinSize != 0 || bad.SelectionTO != 10*time.Second {
		t.Errorf("nonsense must fall back to the defaults: %+v", bad)
	}
}
