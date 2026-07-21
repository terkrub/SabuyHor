package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// LinkCodeKind distinguishes what a code binds the scanning LINE account to.
type LinkCodeKind string

const (
	// LinkCodeRoom — the classic tenant flow: binds the LINE account to a room.
	LinkCodeRoom LinkCodeKind = "room"
	// LinkCodeOwner — binds the LINE account as the APARTMENT OWNER's, so the
	// owner receives owner-side notifications. Carries no RoomID.
	//
	// Exists because the owner used to be designated by picking their account
	// out of the LINE-users table, which only works if they have already
	// messaged the bot AND the owner can correctly identify their own opaque
	// LINE user id in a list. A code the owner sends from their own phone
	// proves ownership of that account directly — the same proof the tenant
	// flow already relies on.
	LinkCodeOwner LinkCodeKind = "owner"
)

// RoomLineLinkCode is a short-lived 6-digit code the owner generates. The
// recipient types it into the apartment's LINE bot to bind their LINE user
// record — to a room (Kind=room) or as the owner (Kind=owner).
//
// Codes are single-use and expire after 24h (enforced by ExpiresAt + a TTL
// index on the collection).
type RoomLineLinkCode struct {
	ID          bson.ObjectID `bson:"_id,omitempty" json:"id"`
	OwnerID     bson.ObjectID `bson:"owner_id"      json:"ownerId"`
	ApartmentID bson.ObjectID `bson:"apartment_id"  json:"apartmentId"`
	// Kind is empty on rows written before owner-linking existed; treat empty
	// as "room" so old codes keep working.
	Kind LinkCodeKind `bson:"kind,omitempty" json:"kind,omitempty"`
	// RoomID / RoomNumber are zero for an owner code.
	RoomID     bson.ObjectID `bson:"room_id,omitempty"     json:"roomId,omitempty"`
	RoomNumber string        `bson:"room_number,omitempty" json:"roomNumber,omitempty"`

	// Code is a numeric 6-digit string, e.g. "482917". Stored with a unique
	// (apartment_id, code) index so two codes can't collide within the same
	// apartment's bot.
	Code string `bson:"code" json:"code"`

	ExpiresAt time.Time `bson:"expires_at" json:"expiresAt"`
	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
}

// IsOwnerCode reports whether this code binds the OWNER's LINE account.
// Written to tolerate legacy rows, which predate Kind and are always room codes.
func (c *RoomLineLinkCode) IsOwnerCode() bool {
	return c != nil && c.Kind == LinkCodeOwner
}
