package models

import "time"

// SealedValue is an encrypted secret as stored (see package secret): the owner's id is bound into the ciphertext.
type SealedValue struct {
	Ciphertext []byte `bson:"ct"`
	Nonce      []byte `bson:"nonce"`
	Version    uint32 `bson:"v"`
}

// MFASettings is a person's TOTP set-up. Internal: never sent to clients.
type MFASettings struct {
	Enabled bool         `bson:"enabled"`
	Secret  *SealedValue `bson:"secret,omitempty"`  // the active TOTP secret
	Pending *SealedValue `bson:"pending,omitempty"` // a secret shown to the person but not yet confirmed with a code
	// LastStep is the 30-second step of the last accepted code; a code is accepted only for a later step, so one code works once.
	LastStep  int64      `bson:"last_step"`
	Recovery  []string   `bson:"recovery,omitempty"` // SHA-256 hashes of the unused one-time recovery codes
	EnabledAt *time.Time `bson:"enabled_at,omitempty"`
}

// MFAVerifyRequest is the JSON body for POST /api/auth/mfa/verify: the challenge from the password step plus a code.
type MFAVerifyRequest struct {
	ChallengeToken string `json:"challengeToken"`
	Code           string `json:"code,omitempty"`
	RecoveryCode   string `json:"recoveryCode,omitempty"`
}

// MFACodeRequest carries one code (enabling MFA) or, for disabling, the password as well.
type MFACodeRequest struct {
	Code         string `json:"code,omitempty"`
	RecoveryCode string `json:"recoveryCode,omitempty"`
	Password     string `json:"password,omitempty"`
}

// MFASetupResponse is what enrollment shows: the secret as text, its otpauth address and the QR code as a PNG data URI.
type MFASetupResponse struct {
	Secret     string `json:"secret"`
	OtpauthURL string `json:"otpauthUrl"`
	QRCode     string `json:"qrCode"`
}

// MFAEnableResponse returns the recovery codes (shown once). When enrollment was the sign-in step, Session carries the signed-in session.
type MFAEnableResponse struct {
	RecoveryCodes []string      `json:"recoveryCodes"`
	Session       *AuthResponse `json:"session,omitempty"`
}

// MFAStatus tells the client where a person stands.
type MFAStatus struct {
	Enabled       bool `json:"enabled"`
	Required      bool `json:"required"`
	RecoveryCodes int  `json:"recoveryCodesLeft"`
}
