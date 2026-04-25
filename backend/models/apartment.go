package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Apartment is a building/property owned by a user (SaaS tenant).
// Every record is scoped to OwnerID so a user only sees their own apartments.
type Apartment struct {
	ID          bson.ObjectID `bson:"_id,omitempty" json:"id"`
	OwnerID     bson.ObjectID `bson:"owner_id" json:"ownerId"`
	Name        string        `bson:"name" json:"name"`
	Address     string        `bson:"address,omitempty" json:"address,omitempty"`
	Description string        `bson:"description,omitempty" json:"description,omitempty"`
	TotalRooms  int           `bson:"total_rooms" json:"totalRooms"`
	CreatedAt   time.Time     `bson:"created_at" json:"createdAt"`
	UpdatedAt   time.Time     `bson:"updated_at" json:"updatedAt"`
}

type CreateApartmentRequest struct {
	Name        string `json:"name"`
	Address     string `json:"address"`
	Description string `json:"description"`
	TotalRooms  int    `json:"totalRooms"`
}

type UpdateApartmentRequest struct {
	Name        *string `json:"name"`
	Address     *string `json:"address"`
	Description *string `json:"description"`
	TotalRooms  *int    `json:"totalRooms"`
}
