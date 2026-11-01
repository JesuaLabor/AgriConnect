package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Session is one sign-in on one device. Its refresh token is stored only as a hash and changes at every refresh; a retired one
// that shows up again is a stolen copy, and the session is revoked. Internal: clients see SessionInfo.
type Session struct {
	ID           bson.ObjectID `bson:"_id,omitempty"`
	UserID       bson.ObjectID `bson:"user_id"`
	TenantID     bson.ObjectID `bson:"tenant_id,omitempty"`
	TokenHash    string        `bson:"token_hash"`
	PrevHash     string        `bson:"prev_hash,omitempty"` // the token before the last refresh (a short grace window covers two tabs refreshing together)
	PrevAt       time.Time     `bson:"prev_at,omitempty"`
	Retired      []string      `bson:"retired,omitempty"` // older retired hashes, kept to recognise a replay
	TokenVersion int64         `bson:"token_version"`
	CreatedAt    time.Time     `bson:"created_at"`
	LastUsedAt   time.Time     `bson:"last_used_at"`
	ExpiresAt    time.Time     `bson:"expires_at"`
	IP           string        `bson:"ip,omitempty"`
	UserAgent    string        `bson:"user_agent,omitempty"`
	Device       string        `bson:"device,omitempty"`
	RevokedAt    *time.Time    `bson:"revoked_at,omitempty"`
	RevokedFor   string        `bson:"revoked_for,omitempty"`
}

// SessionInfo is what a person sees in "where I am signed in".
type SessionInfo struct {
	ID         string    `json:"id"`
	Device     string    `json:"device"`
	IP         string    `json:"ip,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
	LastUsedAt time.Time `json:"lastUsedAt"`
	Current    bool      `json:"current"`
}

// RefreshRequest is the JSON body of POST /api/auth/refresh and /logout for the native app, which has no cookie.
type RefreshRequest struct {
	RefreshToken string `json:"refreshToken,omitempty"`
}
