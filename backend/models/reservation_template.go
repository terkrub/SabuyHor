package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// ReservationItem is a single line on the reservation receipt
// (typically just "ค่าจองห้อง", but the owner can add more lines).
// Reuses the same shape as BillItem minus the meter columns since
// reservations never involve meters.
type ReservationItem struct {
	ID         string  `bson:"id"          json:"id"`
	Label      string  `bson:"label"       json:"label"`
	UnitPrice  float64 `bson:"unit_price"  json:"unitPrice"`
	DefaultQty float64 `bson:"default_qty" json:"defaultQty"`
}

// ReservationTemplate is the per-apartment template for the
// "สัญญาจองห้อง / ใบเสร็จมัดจำ" document. One per apartment, owner-scoped.
type ReservationTemplate struct {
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

	// Notice — free-form, e.g. "ถ้าเลยกำหนดวันย้ายเข้าผู้จองยังไม่มาทำสัญญาจะถูกยึดเงินประกัน".
	Notice string `bson:"notice" json:"notice"`

	Items []ReservationItem `bson:"items" json:"items"`

	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
}

type UpsertReservationTemplateRequest struct {
	Title             string            `json:"title"`
	BusinessName      string            `json:"businessName"`
	Address           string            `json:"address"`
	ContactLine       string            `json:"contactLine"`
	LogoDataURL       string            `json:"logoDataUrl"`
	LogoSize          int               `json:"logoSize"`
	BankAccountName   string            `json:"bankAccountName"`
	BankAccountNumber string            `json:"bankAccountNumber"`
	BankName          string            `json:"bankName"`
	QrDataURL         string            `json:"qrDataUrl"`
	QrCaption         string            `json:"qrCaption"`
	Notice            string            `json:"notice"`
	Items             []ReservationItem `json:"items"`
}

// ─── Reservation records ───────────────────────────────────────────────────

type ReservationStatus string

const (
	// Reservation has been issued, deposit collected (or pending) — room is held.
	ReservationStatusPending ReservationStatus = "pending"
	// Tenant has signed a contract / paid the move-in bill — deposit credited.
	ReservationStatusConverted ReservationStatus = "converted"
	// Tenant didn't show up by the move-in date — deposit kept as forfeit income.
	ReservationStatusForfeited ReservationStatus = "forfeited"
	// Owner cancelled the reservation; deposit refunded (finance entry deleted).
	ReservationStatusCancelled ReservationStatus = "cancelled"
)

// ReservationLine is the calculated form of a ReservationItem
// snapshotted at the time the reservation receipt was issued.
type ReservationLine struct {
	ItemID    string  `bson:"item_id"    json:"itemId"`
	Label     string  `bson:"label"      json:"label"`
	Qty       float64 `bson:"qty"        json:"qty"`
	UnitPrice float64 `bson:"unit_price" json:"unitPrice"`
	Amount    float64 `bson:"amount"     json:"amount"`
}

// ReservationTemplateSnapshot freezes the template at issuance time
// so the receipt can be reprinted identically.
type ReservationTemplateSnapshot struct {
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

// Reservation is the actual deposit receipt issued for a specific
// (vacant) room held for an incoming tenant.
type Reservation struct {
	ID          bson.ObjectID `bson:"_id,omitempty"  json:"id"`
	OwnerID     bson.ObjectID `bson:"owner_id"       json:"ownerId"`
	ApartmentID bson.ObjectID `bson:"apartment_id"   json:"apartmentId"`
	RoomID      bson.ObjectID `bson:"room_id"        json:"roomId"`
	RoomNumber  string        `bson:"room_number"    json:"roomNumber"`

	ProspectName  string `bson:"prospect_name"  json:"prospectName"`
	ProspectPhone string `bson:"prospect_phone,omitempty" json:"prospectPhone,omitempty"`

	ReservationNumber string    `bson:"reservation_number" json:"reservationNumber"`
	ReservationDate   string    `bson:"reservation_date"   json:"reservationDate"`
	MoveInTargetDate  string    `bson:"move_in_target_date" json:"moveInTargetDate"`

	Lines []ReservationLine `bson:"lines"  json:"lines"`
	Total float64           `bson:"total"  json:"total"`

	Status ReservationStatus `bson:"status" json:"status"`

	// Two-way link with finance_entries (deposit income).
	FinanceEntryID *bson.ObjectID `bson:"finance_entry_id,omitempty" json:"financeEntryId,omitempty"`
	// MoveInBillID set once the reservation is converted.
	MoveInBillID *bson.ObjectID `bson:"move_in_bill_id,omitempty" json:"moveInBillId,omitempty"`

	TemplateSnapshot ReservationTemplateSnapshot `bson:"template_snapshot" json:"templateSnapshot"`

	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
	// CreatedByUserID — actor identity (see FinanceEntry comment).
	CreatedByUserID bson.ObjectID `bson:"created_by_user_id,omitempty" json:"createdByUserId,omitempty"`
}

type CreateReservationRequest struct {
	RoomID           string  `json:"roomId"`
	ProspectName     string  `json:"prospectName"`
	ProspectPhone    string  `json:"prospectPhone"`
	ReservationDate  string  `json:"reservationDate"`
	MoveInTargetDate string  `json:"moveInTargetDate"`
	// Items override the template defaults for this single reservation.
	// Empty → use template items as-is.
	Items []ReservationLine `json:"items"`
}

// UpdateReservationStatusRequest patches the lifecycle status of a reservation.
// "cancelled" voids the deposit finance entry; "forfeited" keeps the deposit
// as income (recategorized to "ค่ามัดจำริบ"). "converted" is set automatically
// by the move-in bill flow.
type UpdateReservationStatusRequest struct {
	Status ReservationStatus `json:"status"`
}
