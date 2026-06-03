package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Apartment is a building/property owned by a user (SaaS tenant).
// Every record is scoped to OwnerID so a user only sees their own apartments.
type Apartment struct {
	ID             bson.ObjectID `bson:"_id,omitempty" json:"id"`
	OwnerID        bson.ObjectID `bson:"owner_id" json:"ownerId"`
	Name           string        `bson:"name" json:"name"`
	Address        string        `bson:"address,omitempty" json:"address,omitempty"`
	Description    string        `bson:"description,omitempty" json:"description,omitempty"`
	TotalRooms     int           `bson:"total_rooms" json:"totalRooms"`
	AvailableRooms int           `bson:"available_rooms" json:"availableRooms"`
	// MonthlyRate is the per-room asking price per month, in THB (no decimals).
	MonthlyRate int64 `bson:"monthly_rate" json:"monthlyRate"`
	// WaterRate is THB per water unit (m³). May have decimals (e.g. 18.50).
	WaterRate float64 `bson:"water_rate" json:"waterRate"`
	// ElectricRate is THB per electric unit (kWh). May have decimals.
	ElectricRate float64   `bson:"electric_rate" json:"electricRate"`
	CreatedAt    time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt    time.Time `bson:"updated_at" json:"updatedAt"`

	// MyRole is populated only when returning an apartment to the
	// frontend — never persisted (note the `bson:"-"`). Frontend uses
	// it to gate owner-only UI (delete button, LINE credential editor,
	// member management). One of "owner" / "co_owner" / "manager".
	// Empty when set from an internal call path that doesn't carry a
	// requester context.
	MyRole ApartmentRole `bson:"-" json:"myRole,omitempty"`
}

type CreateApartmentRequest struct {
	Name        string `json:"name"`
	Address     string `json:"address"`
	Description string `json:"description"`
	TotalRooms  int    `json:"totalRooms"`
	// AvailableRooms is optional. When nil, the controller defaults it to
	// TotalRooms so a freshly created apartment starts fully vacant. The
	// eventual Room model will keep this value in sync automatically.
	AvailableRooms *int    `json:"availableRooms,omitempty"`
	MonthlyRate    int64   `json:"monthlyRate"`
	WaterRate      float64 `json:"waterRate"`
	ElectricRate   float64 `json:"electricRate"`
}

type UpdateApartmentRequest struct {
	Name           *string  `json:"name"`
	Address        *string  `json:"address"`
	Description    *string  `json:"description"`
	TotalRooms     *int     `json:"totalRooms"`
	AvailableRooms *int     `json:"availableRooms"`
	MonthlyRate    *int64   `json:"monthlyRate"`
	WaterRate      *float64 `json:"waterRate"`
	ElectricRate   *float64 `json:"electricRate"`
}
