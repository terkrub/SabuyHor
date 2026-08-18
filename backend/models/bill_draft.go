package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// BillDraft is the SERVER-side half of the create-bill draft: the per-room,
// per-period values that are NOT meter readings — the typed rent override
// and the one-off custom fee lines. Meter readings already persist in
// meter_readings; without this, fees and rent typed on one device lived
// only in that browser's localStorage and had to be re-entered elsewhere.
// One document per (owner, apartment, room, year, month); upserted by the
// "บันทึกค่ามิเตอร์" action and by save-before-create.
type BillDraft struct {
	ID          bson.ObjectID `bson:"_id,omitempty" json:"id"`
	OwnerID     bson.ObjectID `bson:"owner_id" json:"-"`
	ApartmentID bson.ObjectID `bson:"apartment_id" json:"-"`
	RoomID      bson.ObjectID `bson:"room_id" json:"roomId"`
	Year        int           `bson:"year" json:"year"`
	Month       int           `bson:"month" json:"month"`
	// RentOverride is the rent the owner typed for this room this period;
	// nil = not typed (the prefill chain decides).
	RentOverride *float64 `bson:"rent_override,omitempty" json:"rentOverride,omitempty"`
	// CustomFees are the one-off lines (negative amount = discount).
	CustomFees []BillDraftFee `bson:"custom_fees,omitempty" json:"customFees"`
	UpdatedAt  time.Time      `bson:"updated_at" json:"updatedAt"`
}

// BillDraftFee is one custom fee line in a draft.
type BillDraftFee struct {
	Label  string  `bson:"label" json:"label"`
	Amount float64 `bson:"amount" json:"amount"`
}

// SaveBillDraftRequest is the payload for PUT /apartments/{id}/bill-drafts.
type SaveBillDraftRequest struct {
	RoomID       string         `json:"roomId"`
	Year         int            `json:"year"`
	Month        int            `json:"month"`
	RentOverride *float64       `json:"rentOverride,omitempty"`
	CustomFees   []BillDraftFee `json:"customFees"`
}
