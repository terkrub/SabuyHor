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
}

// UpdateBillStatusRequest is the payload for PATCH /bills/{id}/status.
type UpdateBillStatusRequest struct {
	Status BillStatus `json:"status"`
}
