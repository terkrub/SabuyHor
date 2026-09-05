package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// MoveInTemplate is the per-apartment template for the "บิลแรกเข้า" document.
// Reuses BillItem for the main charge lines (so meter/price logic is consistent
// with monthly bills) and adds a separate DeductionItems list for the
// "หัก" section (typically used to credit the previously-paid reservation deposit).
type MoveInTemplate struct {
	ID          bson.ObjectID `bson:"_id,omitempty"  json:"id,omitempty"`
	OwnerID     bson.ObjectID `bson:"owner_id"       json:"ownerId"`
	ApartmentID bson.ObjectID `bson:"apartment_id"   json:"apartmentId"`

	Title        string `bson:"title"         json:"title"`
	BusinessName string `bson:"business_name" json:"businessName"`
	Address      string `bson:"address"       json:"address"`
	ContactLine  string `bson:"contact_line"  json:"contactLine"`
	LogoDataURL  string `bson:"logo_data_url" json:"logoDataUrl"`
	LogoSize     int    `bson:"logo_size"     json:"logoSize"`

	BankAccountName   string `bson:"bank_account_name"   json:"bankAccountName"`
	BankAccountNumber string `bson:"bank_account_number" json:"bankAccountNumber"`
	BankName          string `bson:"bank_name"           json:"bankName"`

	QrDataURL string `bson:"qr_data_url" json:"qrDataUrl"`
	QrCaption string `bson:"qr_caption"  json:"qrCaption"`

	Notice string `bson:"notice" json:"notice"`

	Items          []BillItem `bson:"items"           json:"items"`
	DeductionItems []BillItem `bson:"deduction_items" json:"deductionItems"`

	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
}

type UpsertMoveInTemplateRequest struct {
	Title             string     `json:"title"`
	BusinessName      string     `json:"businessName"`
	Address           string     `json:"address"`
	ContactLine       string     `json:"contactLine"`
	LogoDataURL       string     `json:"logoDataUrl"`
	LogoSize          int        `json:"logoSize"`
	BankAccountName   string     `json:"bankAccountName"`
	BankAccountNumber string     `json:"bankAccountNumber"`
	BankName          string     `json:"bankName"`
	QrDataURL         string     `json:"qrDataUrl"`
	QrCaption         string     `json:"qrCaption"`
	Notice            string     `json:"notice"`
	Items             []BillItem `json:"items"`
	DeductionItems    []BillItem `json:"deductionItems"`
}

// ─── Move-in bill records ──────────────────────────────────────────────────

// MoveInBillTemplateSnapshot freezes the move-in template at issuance time.
type MoveInBillTemplateSnapshot struct {
	Title             string `bson:"title"               json:"title"`
	BusinessName      string `bson:"business_name"       json:"businessName"`
	Address           string `bson:"address"             json:"address"`
	ContactLine       string `bson:"contact_line"        json:"contactLine"`
	LogoDataURL       string `bson:"logo_data_url"       json:"logoDataUrl"`
	LogoAssetID       string `bson:"logo_asset_id,omitempty" json:"logoAssetId,omitempty"`
	LogoSize          int    `bson:"logo_size"           json:"logoSize"`
	BankAccountName   string `bson:"bank_account_name"   json:"bankAccountName"`
	BankAccountNumber string `bson:"bank_account_number" json:"bankAccountNumber"`
	BankName          string `bson:"bank_name"           json:"bankName"`
	QrDataURL         string `bson:"qr_data_url"         json:"qrDataUrl"`
	QrCaption         string `bson:"qr_caption"          json:"qrCaption"`
	Notice            string `bson:"notice"              json:"notice"`
}

// DeductionLine is a row in the "หัก" section of a move-in bill.
type DeductionLine struct {
	ItemID string  `bson:"item_id" json:"itemId"`
	Label  string  `bson:"label"   json:"label"`
	Amount float64 `bson:"amount"  json:"amount"`
}

// MoveInBill mirrors Bill but adds DeductionLines and an optional ReservationID.
type MoveInBill struct {
	ID          bson.ObjectID `bson:"_id,omitempty"  json:"id"`
	OwnerID     bson.ObjectID `bson:"owner_id"       json:"ownerId"`
	ApartmentID bson.ObjectID `bson:"apartment_id"   json:"apartmentId"`
	RoomID      bson.ObjectID `bson:"room_id"        json:"roomId"`
	RoomNumber  string        `bson:"room_number"    json:"roomNumber"`
	TenantName  string        `bson:"tenant_name"    json:"tenantName"`
	BillDate    string        `bson:"bill_date"      json:"billDate"`
	BillNumber  string        `bson:"bill_number"    json:"billNumber"`
	MoveInDate  string        `bson:"move_in_date"   json:"moveInDate"`

	Lines           []GeneratedBillLine `bson:"lines"            json:"lines"`
	DeductionLines  []DeductionLine     `bson:"deduction_lines"  json:"deductionLines"`
	Subtotal        float64             `bson:"subtotal"         json:"subtotal"`
	DeductionTotal  float64             `bson:"deduction_total"  json:"deductionTotal"`
	GrandTotal      float64             `bson:"grand_total"      json:"grandTotal"`
	Status          BillStatus          `bson:"status"           json:"status"`

	ReservationID  *bson.ObjectID `bson:"reservation_id,omitempty"  json:"reservationId,omitempty"`
	FinanceEntryID *bson.ObjectID `bson:"finance_entry_id,omitempty" json:"financeEntryId,omitempty"`

	TemplateSnapshot MoveInBillTemplateSnapshot `bson:"template_snapshot" json:"templateSnapshot"`

	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
	// CreatedByUserID — actor identity (see FinanceEntry comment).
	CreatedByUserID bson.ObjectID `bson:"created_by_user_id,omitempty" json:"createdByUserId,omitempty"`
}

type CreateMoveInBillRequest struct {
	RoomID      string `json:"roomId"`
	TenantName  string `json:"tenantName"`
	TenantPhone string `json:"tenantPhone"`
	// Pointers so "field omitted" (old client, script) means "leave the
	// room's stored contact alone", while an explicit value — including
	// "" — is stamped verbatim (blanking a prefilled contact must clear it).
	EmergencyName  *string        `json:"emergencyName"`
	EmergencyPhone *string        `json:"emergencyPhone"`
	BillDate       string         `json:"billDate"`
	MoveInDate     string         `json:"moveInDate"`
	MeterReadings  []MeterReading `json:"meterReadings"`
	ItemOverrides  []ItemOverride `json:"itemOverrides"`
	// Optional — when supplied (and reservation is pending), its lines/total
	// are folded into the deduction section and the reservation flips to
	// "converted" once the bill is created.
	ReservationID string `json:"reservationId"`
	// Extra ad-hoc deductions — appended to those derived from the linked reservation.
	ExtraDeductions []DeductionLine `json:"extraDeductions"`
}
