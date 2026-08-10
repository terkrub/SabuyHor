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
	ElectricRate float64 `bson:"electric_rate" json:"electricRate"`

	// DueDay is the day-of-month (1–28) bills fall due on. The bill
	// for period (year, month) falls due on DueDay of (year, month+1).
	// Zero / unset means "use default 5".
	DueDay int `bson:"due_day,omitempty" json:"dueDay,omitempty"`
	// PenaltyPerDay is the late-fee in THB per overdue day. Zero
	// disables the per-day penalty even if PenaltyEnabled is true.
	PenaltyPerDay float64 `bson:"penalty_per_day,omitempty" json:"penaltyPerDay,omitempty"`
	// PenaltyEnabled is the master switch. When false, ComputePenalty
	// returns zero regardless of PenaltyPerDay — useful for apartments
	// that prefer to handle late payments informally. Defaults to
	// true on new apartments via the create controller.
	PenaltyEnabled bool `bson:"penalty_enabled" json:"penaltyEnabled"`

	// AutoReminderEnabled controls the background reminder worker.
	// When true, the worker pushes a LINE reminder to the linked
	// tenant every 5 overdue days (day 5, 10, 15, …) until the bill
	// is paid or voided. Owner can pause without disabling penalties.
	// Defaults to true on new apartments via the create controller.
	AutoReminderEnabled bool `bson:"auto_reminder_enabled" json:"autoReminderEnabled"`

	// DueDateChangeLimit caps how many APPROVED due-date changes a tenant
	// can get per bill month. Rejections do NOT consume the quota — the
	// tenant may ask again; once the owner has approved this many for the
	// month's bill, further requests are refused (with a penalty reminder).
	// nil/unset = default 1. 0 = due-date requests disabled entirely.
	DueDateChangeLimit *int `bson:"due_date_change_limit,omitempty" json:"dueDateChangeLimit,omitempty"`

	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`

	// MyRole is populated only when returning an apartment to the
	// frontend — never persisted (note the `bson:"-"`). Frontend uses
	// it to gate owner-only UI (delete button, LINE credential editor,
	// member management). One of "owner" / "co_owner" / "manager".
	// Empty when set from an internal call path that doesn't carry a
	// requester context.
	MyRole ApartmentRole `bson:"-" json:"myRole,omitempty"`

	// OwnerCredits is the apartment OWNER's current credit balance — the
	// wallet that bill creation and LINE sends are charged against,
	// regardless of which member (owner / co-owner / manager) performs
	// the action. Stamped onto Get responses so the frontend shows and
	// gates on the RIGHT wallet for non-owner members (who would
	// otherwise see their own, irrelevant balance). Pointer so a 0
	// balance (owner is out of credits) is sent rather than omitted;
	// nil when an internal path can't resolve it.
	OwnerCredits *int64 `bson:"-" json:"ownerCredits,omitempty"`
}

type CreateApartmentRequest struct {
	Name        string `json:"name"`
	Address     string `json:"address"`
	Description string `json:"description"`
	TotalRooms  int    `json:"totalRooms"`
	// AvailableRooms is optional. When nil, the controller defaults it to
	// TotalRooms so a freshly created apartment starts fully vacant. The
	// eventual Room model will keep this value in sync automatically.
	AvailableRooms *int     `json:"availableRooms,omitempty"`
	MonthlyRate    int64    `json:"monthlyRate"`
	WaterRate      float64  `json:"waterRate"`
	ElectricRate   float64  `json:"electricRate"`
	DueDay              *int     `json:"dueDay,omitempty"`
	PenaltyPerDay       *float64 `json:"penaltyPerDay,omitempty"`
	PenaltyEnabled      *bool    `json:"penaltyEnabled,omitempty"`
	AutoReminderEnabled *bool    `json:"autoReminderEnabled,omitempty"`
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
	DueDay              *int     `json:"dueDay"`
	PenaltyPerDay       *float64 `json:"penaltyPerDay"`
	PenaltyEnabled      *bool    `json:"penaltyEnabled"`
	AutoReminderEnabled *bool    `json:"autoReminderEnabled"`
	DueDateChangeLimit  *int     `json:"dueDateChangeLimit"`
}

// EffectiveDueDateChangeLimit resolves the approved-changes-per-month cap:
// unset means the historical default of 1; negative values clamp to 0.
func (a *Apartment) EffectiveDueDateChangeLimit() int {
	if a == nil || a.DueDateChangeLimit == nil {
		return 1
	}
	if *a.DueDateChangeLimit < 0 {
		return 0
	}
	return *a.DueDateChangeLimit
}
