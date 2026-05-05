package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// MeterSnapshot records a single meter reading for one utility item (water,
// electric, etc.) for a specific room in a specific billing period (year+month).
//
// The pair (Before, After) lets us compute Usage = After − Before.
// When creating next month's bill the system queries the previous month's
// "After" value and uses it as the new "Before", so the user only needs to
// enter the current meter number.
type MeterSnapshot struct {
	ID          bson.ObjectID `bson:"_id,omitempty" json:"id"`
	OwnerID     bson.ObjectID `bson:"owner_id"     json:"ownerId"`
	ApartmentID bson.ObjectID `bson:"apartment_id" json:"apartmentId"`
	RoomID      bson.ObjectID `bson:"room_id"      json:"roomId"`
	ItemID      string        `bson:"item_id"      json:"itemId"` // e.g. "water", "electric"
	Year        int           `bson:"year"          json:"year"`
	Month       int           `bson:"month"         json:"month"` // 1-12
	Before      float64       `bson:"before"        json:"before"`
	After       float64       `bson:"after"         json:"after"`
	Usage       float64       `bson:"usage"         json:"usage"` // after - before (precomputed)
	CreatedAt   time.Time     `bson:"created_at"    json:"createdAt"`
	UpdatedAt   time.Time     `bson:"updated_at"    json:"updatedAt"`
}
