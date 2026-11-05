package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// PushSubscription is one browser or phone the person allowed notifications on (the Web Push API). The endpoint is the push service's
// address for that device; whoever holds it and the sender's key can wake the device, so it is never sent to clients or logged.
type PushSubscription struct {
	ID           bson.ObjectID `bson:"_id,omitempty"  json:"-"`
	UserID       bson.ObjectID `bson:"user_id"        json:"-"`
	Endpoint     string        `bson:"endpoint"       json:"-"`
	EndpointHost string        `bson:"endpoint_host"  json:"-"` // which push service (for the person's export); the path is the secret part
	P256dh       string        `bson:"p256dh"         json:"-"`
	Auth         string        `bson:"auth"           json:"-"`
	CreatedAt    time.Time     `bson:"created_at"     json:"-"`
}

// PushSubscribeRequest is what the browser's PushSubscription.toJSON() gives.
type PushSubscribeRequest struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

// PushUnsubscribeRequest names the device to stop notifying.
type PushUnsubscribeRequest struct {
	Endpoint string `json:"endpoint"`
}

// PushConfigResponse tells an app whether notifications exist on this server and the public key it must subscribe with.
type PushConfigResponse struct {
	Enabled   bool   `json:"enabled"`
	PublicKey string `json:"publicKey,omitempty"`
}
