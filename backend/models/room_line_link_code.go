package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// RoomLineLinkCode is a short-lived 6-digit code the owner generates for a
// room. The tenant types the code into the apartment's LINE bot to bind
// their LINE user record to that room.
//
// Codes are single-use and expire after 24h (enforced by ExpiresAt + a TTL
// index on the collection).
type RoomLineLinkCode struct {
	ID          bson.ObjectID `bson:"_id,omitempty" json:"id"`
	OwnerID     bson.ObjectID `bson:"owner_id"      json:"ownerId"`
	ApartmentID bson.ObjectID `bson:"apartment_id"  json:"apartmentId"`
	RoomID      bson.ObjectID `bson:"room_id"       json:"roomId"`
	RoomNumber  string        `bson:"room_number"   json:"roomNumber"`

	// Code is a numeric 6-digit string, e.g. "482917". Stored with a unique
	// (apartment_id, code) index so two codes can't collide within the same
	// apartment's bot.
	Code string `bson:"code" json:"code"`

	ExpiresAt time.Time `bson:"expires_at" json:"expiresAt"`
	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
}
