package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// ExternalAPIKey authenticates a machine client (today: digital/smart meter
// gateways) against ONE apartment. The raw key is shown to the owner exactly
// once at generation — only its SHA-256 lands in the database, so a database
// leak never leaks usable keys. One active key per apartment+scope;
// regenerating revokes the previous key.
type ExternalAPIKey struct {
	ID          bson.ObjectID `bson:"_id,omitempty" json:"id"`
	OwnerID     bson.ObjectID `bson:"owner_id" json:"-"`
	ApartmentID bson.ObjectID `bson:"apartment_id" json:"-"`
	// Scope names what the key may do. Only "meter" exists today.
	Scope string `bson:"scope" json:"scope"`
	// KeyHash is hex(sha256(raw key)). Never the raw key.
	KeyHash string `bson:"key_hash" json:"-"`
	// Prefix is the first characters of the raw key ("sbh_1a2b3c4d…"),
	// stored for display so the owner can recognize which key is active.
	Prefix string `bson:"prefix" json:"prefix"`
	Active bool   `bson:"active" json:"active"`
	// CreatedBy is the USER who minted the key (owner or co-owner) — the
	// audit trail for a standing machine credential.
	CreatedBy  bson.ObjectID `bson:"created_by,omitempty" json:"-"`
	CreatedAt  time.Time     `bson:"created_at" json:"createdAt"`
	LastUsedAt *time.Time    `bson:"last_used_at,omitempty" json:"lastUsedAt,omitempty"`
	RevokedAt  *time.Time    `bson:"revoked_at,omitempty" json:"-"`
}

// ExternalAPIKeyScopeMeter is the digital-meter ingestion scope.
const ExternalAPIKeyScopeMeter = "meter"
