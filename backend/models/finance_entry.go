package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// FinanceEntryType distinguishes income (money flowing in) from expense
// (money flowing out). Stored as a string so it's human-readable in Mongo.
type FinanceEntryType string

const (
	FinanceTypeIncome  FinanceEntryType = "income"
	FinanceTypeExpense FinanceEntryType = "expense"
)

// FinanceEntryStatus tracks whether the money has actually changed hands.
// For income, "pending" represents ค้างชำระ (outstanding rent etc.); for
// expense it represents a scheduled but not-yet-paid bill.
type FinanceEntryStatus string

const (
	FinanceStatusPaid    FinanceEntryStatus = "paid"
	FinanceStatusPending FinanceEntryStatus = "pending"
)

// FinanceEntry is a single line item in an apartment's monthly ledger.
// Owner-scoped so queries never leak across accounts.
type FinanceEntry struct {
	ID          bson.ObjectID      `bson:"_id,omitempty" json:"id"`
	OwnerID     bson.ObjectID      `bson:"owner_id" json:"ownerId"`
	ApartmentID bson.ObjectID      `bson:"apartment_id" json:"apartmentId"`
	Type        FinanceEntryType   `bson:"type" json:"type"`
	Status      FinanceEntryStatus `bson:"status" json:"status"`
	Category    string             `bson:"category,omitempty" json:"category"`
	Description string             `bson:"description,omitempty" json:"description"`
	// BillID links this entry to the Bill that generated it (if any).
	// Enables two-way tracing: Bill.FinanceEntryID ↔ FinanceEntry.BillID.
	BillID *bson.ObjectID `bson:"bill_id,omitempty" json:"billId,omitempty"`
	// RoomID associates the entry with a specific room (set when auto-created
	// from a bill).
	RoomID *bson.ObjectID `bson:"room_id,omitempty" json:"roomId,omitempty"`
	// Amount is stored in whole THB (no decimals) for simplicity. For a
	// bill-linked entry this tracks what is OWED including any late penalty —
	// it is re-synced at payment time, because a penalty the tenant actually
	// paid used to be dropped from income entirely.
	Amount int64 `bson:"amount" json:"amount"`
	// ReceivedAmount is how much has actually been collected so far. It exists
	// to make PARTIAL payments visible: a tenant who paid 500 of 800 previously
	// showed as a plain "pending 800" and the 500 that really arrived appeared
	// nowhere in accounting. Equals Amount for a fully paid entry; 0 for an
	// untouched one. Only maintained for bill-linked entries.
	ReceivedAmount int64 `bson:"received_amount,omitempty" json:"receivedAmount,omitempty"`
	// Year/Month are the reporting period this entry belongs to — separate
	// from OccurredAt so a payment received in April for March's rent can
	// still be attributed to March.
	Year  int `bson:"year" json:"year"`
	Month int `bson:"month" json:"month"`
	// OccurredAt is the actual transaction date the user selected.
	OccurredAt time.Time `bson:"occurred_at" json:"occurredAt"`
	CreatedAt  time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt  time.Time `bson:"updated_at" json:"updatedAt"`
	// CreatedByUserID is the actor — the user who clicked the button —
	// distinct from OwnerID (the apartment's principal). When the
	// founding Owner creates an entry these are the same; when a
	// CoOwner or Manager creates one, this records WHO acted while
	// OwnerID still points at the apartment's billing principal.
	// Optional / omitempty so older docs without the field decode fine.
	CreatedByUserID bson.ObjectID `bson:"created_by_user_id,omitempty" json:"createdByUserId,omitempty"`
}

type CreateFinanceEntryRequest struct {
	Type        FinanceEntryType   `json:"type"`
	Status      FinanceEntryStatus `json:"status"`
	Category    string             `json:"category"`
	Description string             `json:"description"`
	Amount      int64              `json:"amount"`
	Year        int                `json:"year"`
	Month       int                `json:"month"`
	OccurredAt  *time.Time         `json:"occurredAt"`
}

type UpdateFinanceEntryRequest struct {
	Type        *FinanceEntryType   `json:"type"`
	Status      *FinanceEntryStatus `json:"status"`
	Category    *string             `json:"category"`
	Description *string             `json:"description"`
	Amount      *int64              `json:"amount"`
	Year        *int                `json:"year"`
	Month       *int                `json:"month"`
	OccurredAt  *time.Time          `json:"occurredAt"`
}

// MonthlyFinanceBucket summarises a single month of activity.
// Income = paid income only; Outstanding = pending income.
type MonthlyFinanceBucket struct {
	Month       int   `json:"month"`
	Income      int64 `json:"income"`
	Expense     int64 `json:"expense"`
	Outstanding int64 `json:"outstanding"`
	Net         int64 `json:"net"`
}

// FinanceSummary is what the dashboard renders. It aggregates across every
// apartment the owner has, for a given year.
type FinanceSummary struct {
	Year        int                    `json:"year"`
	Income      int64                  `json:"income"`
	Expense     int64                  `json:"expense"`
	Balance     int64                  `json:"balance"`
	Outstanding int64                  `json:"outstanding"`
	VacantRooms int64                  `json:"vacantRooms"`
	TotalRooms  int64                  `json:"totalRooms"`
	Monthly     []MonthlyFinanceBucket `json:"monthly"`
}
