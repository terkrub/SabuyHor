package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Room is an individual rentable unit inside an apartment.
// Owner-scoped: every record carries OwnerID so queries never leak across
// tenants. A room is considered vacant when TenantName == "".
type Room struct {
	ID          bson.ObjectID `bson:"_id,omitempty" json:"id"`
	ApartmentID bson.ObjectID `bson:"apartment_id" json:"apartmentId"`
	OwnerID     bson.ObjectID `bson:"owner_id" json:"ownerId"`
	Number      string        `bson:"number" json:"number"`

	// Tenant fields — all optional.
	TenantName  string     `bson:"tenant_name,omitempty" json:"tenantName"`
	TenantPhone string     `bson:"tenant_phone,omitempty" json:"tenantPhone"`
	MoveInAt    *time.Time `bson:"move_in_at,omitempty" json:"moveInAt,omitempty"`
	MoveOutAt   *time.Time `bson:"move_out_at,omitempty" json:"moveOutAt,omitempty"`
	// Emergency contact for the current tenant. Cleared alongside the
	// tenant fields on vacate; never part of vacancy or turnover checks.
	EmergencyName  string `bson:"emergency_name,omitempty" json:"emergencyName"`
	EmergencyPhone string `bson:"emergency_phone,omitempty" json:"emergencyPhone"`

	KeyCards   int    `bson:"key_cards" json:"keyCards"`
	Deposit    int64  `bson:"deposit" json:"deposit"`
	BackupCode string `bson:"backup_code,omitempty" json:"backupCode"`
	RoomPrice  *int64 `bson:"room_price,omitempty" json:"roomPrice,omitempty"`

	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
	// CreatedByUserID — actor identity. Distinct from OwnerID (the
	// apartment's principal). Allows "who added this room" lookups in
	// a multi-user world without losing the per-apartment billing
	// scoping that owner_id provides.
	CreatedByUserID bson.ObjectID `bson:"created_by_user_id,omitempty" json:"createdByUserId,omitempty"`
}

// RoomNumberBlock describes a rule that generates a sequence of room numbers.
// Example:
//
//	{Prefix: "1", Start: 1, End: 10, PadWidth: 2} → "101", "102", ..., "110"
//	{Prefix: "A", Start: 1, End: 20, PadWidth: 2} → "A01", ..., "A20"
//	{Prefix: "",  Start: 1, End: 5,  PadWidth: 0} → "1", "2", ..., "5"
type RoomNumberBlock struct {
	Prefix   string `json:"prefix"`
	Start    int    `json:"start"`
	End      int    `json:"end"`
	PadWidth int    `json:"padWidth"`
}

// BulkCreateRoomsRequest — the client can pass either generator blocks,
// an explicit list of numbers, or both. Duplicates within the request are
// de-duped; duplicates against existing rooms are reported back.
type BulkCreateRoomsRequest struct {
	Blocks  []RoomNumberBlock `json:"blocks"`
	Numbers []string          `json:"numbers"`
}

type BulkCreateRoomsResponse struct {
	Created    int      `json:"created"`
	Duplicates []string `json:"duplicates"`
	Rooms      []Room   `json:"rooms"`
}

type CreateRoomRequest struct {
	Number         string     `json:"number"`
	TenantName     string     `json:"tenantName"`
	TenantPhone    string     `json:"tenantPhone"`
	EmergencyName  string     `json:"emergencyName"`
	EmergencyPhone string     `json:"emergencyPhone"`
	MoveInAt       *time.Time `json:"moveInAt"`
	MoveOutAt      *time.Time `json:"moveOutAt"`
	KeyCards       int        `json:"keyCards"`
	Deposit        int64      `json:"deposit"`
	BackupCode     string     `json:"backupCode"`
	RoomPrice      *int64     `json:"roomPrice"`
}

// UpdateRoomRequest — every field is a pointer so the caller can patch
// partially. A *time.Time that decodes to a non-nil zero time means "clear".
type UpdateRoomRequest struct {
	Number         *string    `json:"number"`
	TenantName     *string    `json:"tenantName"`
	TenantPhone    *string    `json:"tenantPhone"`
	EmergencyName  *string    `json:"emergencyName"`
	EmergencyPhone *string    `json:"emergencyPhone"`
	MoveInAt       *time.Time `json:"moveInAt"`
	MoveOutAt      *time.Time `json:"moveOutAt"`
	KeyCards       *int       `json:"keyCards"`
	Deposit        *int64     `json:"deposit"`
	BackupCode     *string    `json:"backupCode"`
	RoomPrice      *int64     `json:"roomPrice"`
}
