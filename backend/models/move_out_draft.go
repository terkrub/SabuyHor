package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// MoveOutDraft is the auto-saved, in-progress state of the move-out modal —
// one per (owner, room). Saved server-side (not localStorage) so a tab
// killed on iPhone/iPad loses nothing, and a settlement started on a phone
// can be finished on a desktop. Drafts are transient: a TTL index on
// updated_at expires them after 14 days, and creating the real bill deletes
// the room's draft immediately.
type MoveOutDraft struct {
	ID          bson.ObjectID `bson:"_id,omitempty" json:"-"`
	OwnerID     bson.ObjectID `bson:"owner_id"      json:"-"`
	ApartmentID bson.ObjectID `bson:"apartment_id"  json:"-"`
	RoomID      bson.ObjectID `bson:"room_id"       json:"roomId"`

	MoveOutDate string  `bson:"move_out_date,omitempty" json:"moveOutDate,omitempty"`
	Deposit     float64 `bson:"deposit"                 json:"deposit"`
	KeyCount    int     `bson:"key_count"               json:"keyCount"`
	KeyFee      float64 `bson:"key_fee"                 json:"keyFee"`

	MeterLines   []MoveOutDraftMeterLine `bson:"meter_lines"   json:"meterLines"`
	Deductions   []DeductionLine         `bson:"deductions"    json:"deductions"`
	ExtraRefunds []DeductionLine         `bson:"extra_refunds" json:"extraRefunds"`
	Note         string                  `bson:"note,omitempty" json:"note,omitempty"`

	CreatedAt time.Time `bson:"created_at" json:"-"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
}

// MoveOutDraftMeterLine mirrors the modal's per-utility row verbatim.
// After is a pointer: nil = the owner hasn't typed the handover reading yet
// (the modal deliberately never auto-fills it).
type MoveOutDraftMeterLine struct {
	ItemID    string   `bson:"item_id"              json:"itemId"`
	Label     string   `bson:"label"                json:"label"`
	Before    float64  `bson:"before"               json:"before"`
	After     *float64 `bson:"after,omitempty"      json:"after,omitempty"`
	UnitPrice float64  `bson:"unit_price"           json:"unitPrice"`
	MinCharge *float64 `bson:"min_charge,omitempty" json:"minCharge,omitempty"`
	Include   bool     `bson:"include"              json:"include"`
}

// SaveMoveOutDraftRequest is the PUT payload — the draft body plus the room
// it belongs to.
type SaveMoveOutDraftRequest struct {
	RoomID       string                  `json:"roomId"`
	MoveOutDate  string                  `json:"moveOutDate"`
	Deposit      float64                 `json:"deposit"`
	KeyCount     int                     `json:"keyCount"`
	KeyFee       float64                 `json:"keyFee"`
	MeterLines   []MoveOutDraftMeterLine `json:"meterLines"`
	Deductions   []DeductionLine         `json:"deductions"`
	ExtraRefunds []DeductionLine         `json:"extraRefunds"`
	Note         string                  `json:"note"`
}
