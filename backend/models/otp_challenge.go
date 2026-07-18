package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type OTPPurpose string

const (
	OTPPurposeRegister OTPPurpose = "register"
	OTPPurposeReset    OTPPurpose = "reset"
)

// OTPChallenge bridges the two-step OTP flows: the account (register) or password
// change (reset) is applied ONLY after the code is verified. It is keyed uniquely
// by (phone, purpose) — a re-request replaces the prior challenge — and is
// TTL-expired by ExpiresAt. For register it also carries the pending account's
// name + password hash, so no user row exists until the phone is proven.
type OTPChallenge struct {
	ID      bson.ObjectID `bson:"_id,omitempty"`
	Phone   string        `bson:"phone"`
	Purpose OTPPurpose    `bson:"purpose"`
	Ref     string        `bson:"ref"` // provider ref used to verify the code
	// FullName + PasswordHash are set for register challenges only.
	FullName     string    `bson:"full_name,omitempty"`
	PasswordHash string    `bson:"password_hash,omitempty"`
	CreatedAt    time.Time `bson:"created_at"`
	ExpiresAt    time.Time `bson:"expires_at"`
}
