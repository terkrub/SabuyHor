package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// BillStatus tracks whether the tenant has paid the bill.
type BillStatus string

const (
	BillStatusPending BillStatus = "pending"
	BillStatusPaid    BillStatus = "paid"
	BillStatusVoid    BillStatus = "void"
)

// BillTemplateSnapshot captures the template metadata at the moment the bill
// was generated so the bill can be reprinted identically even if the owner
// later changes the template.
type BillTemplateSnapshot struct {
	Title             string `bson:"title"               json:"title"`
	BusinessName      string `bson:"business_name"       json:"businessName"`
	Address           string `bson:"address"             json:"address"`
	ContactLine       string `bson:"contact_line"        json:"contactLine"`
	LogoDataURL       string `bson:"logo_data_url"       json:"logoDataUrl"`
	// LogoAssetID references the deduped logo in bill_assets. New bills store
	// the hash here and leave LogoDataURL empty; the repo hydrates LogoDataURL
	// on read. Old bills keep their inline LogoDataURL and no asset id.
	LogoAssetID       string `bson:"logo_asset_id,omitempty" json:"logoAssetId,omitempty"`
	LogoSize          int    `bson:"logo_size"           json:"logoSize"`
	BankAccountName   string `bson:"bank_account_name"            json:"bankAccountName"`
	BankAccountNameEn string `bson:"bank_account_name_en,omitempty" json:"bankAccountNameEn,omitempty"`
	BankAccountNumber string `bson:"bank_account_number"          json:"bankAccountNumber"`
	BankName          string `bson:"bank_name"                    json:"bankName"`
	BankID            string `bson:"bank_id,omitempty"            json:"bankId,omitempty"`
	DueNotice         string `bson:"due_notice"                   json:"dueNotice"`
	LateFeeNotice     string `bson:"late_fee_notice"              json:"lateFeeNotice"`
	QrDataURL         string `bson:"qr_data_url"                  json:"qrDataUrl"`
	QrCaption         string `bson:"qr_caption"                   json:"qrCaption"`
	PromptPayID       string `bson:"prompt_pay_id,omitempty"      json:"promptPayId,omitempty"`
	PromptPayIDKind   string `bson:"prompt_pay_id_kind,omitempty" json:"promptPayIdKind,omitempty"`
}

// Bill is a persisted, fully-calculated invoice for a single room in a single
// billing period. It references the FinanceEntry it created (two-way link)
// and embeds a template snapshot for re-rendering.
type Bill struct {
	ID          bson.ObjectID `bson:"_id,omitempty"    json:"id"`
	OwnerID     bson.ObjectID `bson:"owner_id"         json:"ownerId"`
	ApartmentID bson.ObjectID `bson:"apartment_id"     json:"apartmentId"`
	RoomID      bson.ObjectID `bson:"room_id"          json:"roomId"`
	RoomNumber  string        `bson:"room_number"      json:"roomNumber"`
	TenantName  string        `bson:"tenant_name"      json:"tenantName"`
	Year        int           `bson:"year"             json:"year"`
	Month       int           `bson:"month"            json:"month"`
	BillDate    string        `bson:"bill_date"        json:"billDate"`
	BillNumber  string        `bson:"bill_number"      json:"billNumber"`

	Lines      []GeneratedBillLine `bson:"lines"        json:"lines"`
	GrandTotal float64             `bson:"grand_total"  json:"grandTotal"`
	Status     BillStatus          `bson:"status"       json:"status"`

	// Active is true while the bill occupies its (room, year, month) slot —
	// i.e. status is pending or paid. Voiding flips it false so the slot
	// frees up for a re-create. It backs the unique partial index
	// `uniq_owner_room_period_active`, which prevents two LIVE bills for the
	// same (owner, room, year, month) — the backstop for a concurrent
	// double-submit that both pass the app-level GetByRoomAndMonth check.
	// Maintained wherever status is written (Create / UpdateStatus /
	// UpdateContent). No omitempty so a voided bill stores active:false
	// explicitly. Internal — not serialized to the client.
	Active bool `bson:"active" json:"-"`

	// DueDate is the YYYY-MM-DD the bill falls due on. Computed at
	// creation time from the apartment's due_day; admins can edit it
	// per-bill afterward via PATCH /bills/{id}/due-date.
	DueDate string `bson:"due_date,omitempty" json:"dueDate,omitempty"`
	// PenaltyPerDay + PenaltyEnabled are snapshots from the apartment
	// at creation time so a later policy change doesn't retroactively
	// alter an old bill's late-fee terms.
	PenaltyPerDay  float64 `bson:"penalty_per_day,omitempty" json:"penaltyPerDay,omitempty"`
	PenaltyEnabled bool    `bson:"penalty_enabled,omitempty" json:"penaltyEnabled,omitempty"`

	// PenaltyAmount and DaysOverdue are computed live (NEVER persisted
	// — the bson:"-" makes that explicit). Controllers populate these
	// fields before serializing the bill to JSON so the frontend can
	// render the overdue badge without re-doing the math.
	PenaltyAmount float64 `bson:"-" json:"penaltyAmount,omitempty"`
	DaysOverdue   int     `bson:"-" json:"daysOverdue,omitempty"`

	// PaidAmount is the cumulative THB credited against this bill via
	// slip verification. Stays 0 until a slip lands, increments on
	// each credit. Status flips to paid when PaidAmount >= ExpectedTotal.
	PaidAmount float64 `bson:"paid_amount,omitempty" json:"paidAmount,omitempty"`
	// ExpectedTotal locks the target the moment a payment first
	// arrives (snapshot of GrandTotal + penalty at that instant). Two
	// reasons it's locked:
	//   1. Penalty keeps growing daily — without locking, a tenant
	//      who paid base on day 5 would still owe an ever-growing
	//      "penalty residual" as days pass.
	//   2. The forgiving path needs to say "expected = grandTotal
	//      only" once we decide to waive the fee.
	// Zero means "not yet locked — compute from grandTotal + current
	// penalty on the fly."
	ExpectedTotal float64 `bson:"expected_total,omitempty" json:"expectedTotal,omitempty"`
	// PenaltyWaived flips true when the verifier accepts a slip
	// matching GrandTotal exactly while a penalty was outstanding.
	// Surfaces in the UI so owners can see "penalty silently waived
	// because tenant short-paid."
	PenaltyWaived bool `bson:"penalty_waived,omitempty" json:"penaltyWaived,omitempty"`

	// Residual is computed live (bson:"-") as ExpectedTotal -
	// PaidAmount, or GrandTotal + PenaltyAmount - PaidAmount when
	// ExpectedTotal isn't locked yet. Surfaced for the frontend
	// "ค้างชำระ" badge.
	Residual float64 `bson:"-" json:"residual,omitempty"`

	// Two-way link with finance_entries for traceability.
	FinanceEntryID *bson.ObjectID `bson:"finance_entry_id,omitempty" json:"financeEntryId,omitempty"`

	// Template snapshot so we can reprint identically.
	TemplateSnapshot BillTemplateSnapshot `bson:"template_snapshot" json:"templateSnapshot"`

	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
	// CreatedByUserID is the actor — distinct from OwnerID. See
	// FinanceEntry.CreatedByUserID for the full rationale.
	CreatedByUserID bson.ObjectID `bson:"created_by_user_id,omitempty" json:"createdByUserId,omitempty"`
}

// CreateBillRequest is the payload for POST /apartments/{apartmentId}/bills.
type CreateBillRequest struct {
	RoomID        string         `json:"roomId"`
	Month         int            `json:"month"`
	Year          int            `json:"year"`
	BillDate      string         `json:"billDate"`
	MeterReadings []MeterReading `json:"meterReadings"`
	ItemOverrides []ItemOverride `json:"itemOverrides"`
	// ExtraItems are one-off custom lines the owner adds to THIS room's bill
	// for THIS period only (repair fee, fine; negative amount = discount).
	// They are not part of the template — appended after the template lines.
	ExtraItems []ExtraBillItem `json:"extraItems"`
}

// ExtraBillItem is a single custom fee line: a label and a flat amount
// (qty is always 1).
type ExtraBillItem struct {
	Label  string  `json:"label"`
	Amount float64 `json:"amount"`
}

// UpdateBillStatusRequest is the payload for PATCH /bills/{id}/status.
type UpdateBillStatusRequest struct {
	Status BillStatus `json:"status"`
}

// UpdateBillDueDateRequest is the payload for PATCH /bills/{id}/due-date.
// dueDate must be in YYYY-MM-DD; the controller validates the format
// and refuses obviously-wrong values (e.g. before the bill's period).
type UpdateBillDueDateRequest struct {
	DueDate string `json:"dueDate"`
}
