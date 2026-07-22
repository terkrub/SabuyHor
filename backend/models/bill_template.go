package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// BillItem is a single row inside a bill template (e.g. "ค่าน้ำ", "ค่าไฟ",
// "ค่าเช่าห้อง"). The template stores defaults that the bill issuer can
// override when generating an actual invoice.
type BillItem struct {
	ID         string  `bson:"id" json:"id"`
	Label      string  `bson:"label" json:"label"`
	HasMeter   bool    `bson:"has_meter" json:"hasMeter"`
	UnitPrice  float64 `bson:"unit_price" json:"unitPrice"`
	DefaultQty float64 `bson:"default_qty" json:"defaultQty"`
	// MinCharge is optional. We store as a pointer so the JSON omits it when
	// not set; the frontend treats nil as "no minimum".
	MinCharge *float64 `bson:"min_charge,omitempty" json:"minCharge,omitempty"`
}

// BillTemplate is the per-apartment customisation used to generate bills.
// One document per apartment; owner-scoped so queries can never cross owners.
type BillTemplate struct {
	ID          bson.ObjectID `bson:"_id,omitempty" json:"id,omitempty"`
	OwnerID     bson.ObjectID `bson:"owner_id" json:"ownerId"`
	ApartmentID bson.ObjectID `bson:"apartment_id" json:"apartmentId"`

	Title        string `bson:"title" json:"title"`
	BusinessName string `bson:"business_name" json:"businessName"`
	Address      string `bson:"address" json:"address"`
	ContactLine  string `bson:"contact_line" json:"contactLine"`
	// LogoDataURL is a data:image/...;base64 string. Kept tiny — the frontend
	// downscales the image before saving.
	LogoDataURL string `bson:"logo_data_url" json:"logoDataUrl"`
	// LogoSize is the rendered max-height (pixels) on the printed bill. The
	// frontend renderer treats 0 as "use default" so older docs keep working.
	LogoSize int `bson:"logo_size" json:"logoSize"`

	BankAccountName string `bson:"bank_account_name" json:"bankAccountName"`
	// BankAccountNameEn — slip OCR sometimes returns the English form
	// (e.g. "MR. SOMCHAI..."); we match against either when verifying.
	BankAccountNameEn string `bson:"bank_account_name_en,omitempty" json:"bankAccountNameEn,omitempty"`
	BankAccountNumber string `bson:"bank_account_number" json:"bankAccountNumber"`
	BankName          string `bson:"bank_name" json:"bankName"`
	// BankID is the numeric Thai bank code (e.g. "014" SCB, "002" BBL).
	// EasySlip's `receiver.bank.id` uses this — required for the full
	// Bank+Account+Name pairing.
	BankID string `bson:"bank_id,omitempty" json:"bankId,omitempty"`

	DueNotice     string `bson:"due_notice" json:"dueNotice"`
	LateFeeNotice string `bson:"late_fee_notice" json:"lateFeeNotice"`

	QrDataURL string `bson:"qr_data_url" json:"qrDataUrl"`
	QrCaption string `bson:"qr_caption" json:"qrCaption"`
	// PromptPayID is auto-derived from QrDataURL when the template is
	// saved (we decode the EMV TLV inside the QR). Owner doesn't enter
	// this — the controller overwrites whatever the client sent so it
	// stays in sync with the QR.
	PromptPayID     string `bson:"prompt_pay_id,omitempty" json:"promptPayId,omitempty"`
	PromptPayIDKind string `bson:"prompt_pay_id_kind,omitempty" json:"promptPayIdKind,omitempty"`

	// SlipVerifyEnabled is the master switch for the paid auto-verify
	// feature. When false (default), inbound slip images still get the
	// "ขอบคุณค่ะ ได้รับสลิปแล้ว" ack + AI pause, but no EasySlip call
	// is made and no bill is auto-marked. Owners explicitly opt in.
	SlipVerifyEnabled bool `bson:"slip_verify_enabled" json:"slipVerifyEnabled"`

	Items []BillItem `bson:"items" json:"items"`

	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
}

// UpsertBillTemplateRequest is the payload for PUT
// /api/apartments/{apartmentId}/bill-template — every customizable field is
// included so the client can replace the template wholesale.
type UpsertBillTemplateRequest struct {
	Title             string     `json:"title"`
	BusinessName      string     `json:"businessName"`
	Address           string     `json:"address"`
	ContactLine       string     `json:"contactLine"`
	LogoDataURL       string     `json:"logoDataUrl"`
	LogoSize          int        `json:"logoSize"`
	BankAccountName   string     `json:"bankAccountName"`
	BankAccountNameEn string     `json:"bankAccountNameEn"`
	BankAccountNumber string     `json:"bankAccountNumber"`
	BankName          string     `json:"bankName"`
	BankID            string     `json:"bankId"`
	DueNotice         string     `json:"dueNotice"`
	LateFeeNotice     string     `json:"lateFeeNotice"`
	QrDataURL         string     `json:"qrDataUrl"`
	QrCaption         string     `json:"qrCaption"`
	SlipVerifyEnabled bool       `json:"slipVerifyEnabled"`
	Items             []BillItem `json:"items"`
}

// ─── Bill generation ────────────────────────────────────────────────────────

// MeterReading holds the before/after values the user enters for a metered
// item (water, electric).
type MeterReading struct {
	ItemID string  `json:"itemId"`
	Before float64 `json:"before"`
	After  float64 `json:"after"`
}

// ItemOverride lets the caller override the default quantity or unit price
// for a specific line item when generating a bill.
type ItemOverride struct {
	ItemID    string   `json:"itemId"`
	Qty       *float64 `json:"qty,omitempty"`
	UnitPrice *float64 `json:"unitPrice,omitempty"`
}

// SaveMeterReadingsRequest is the payload for PUT
// /api/apartments/{apartmentId}/meter-readings — persists typed meter values
// for a room+month WITHOUT creating a bill ("จดมิเตอร์ไว้ก่อน").
type SaveMeterReadingsRequest struct {
	RoomID   string         `json:"roomId"`
	Year     int            `json:"year"`
	Month    int            `json:"month"` // 1-12
	Readings []MeterReading `json:"readings"`
}

// GenerateBillRequest is the payload for POST
// /api/apartments/{apartmentId}/bill-template/generate
type GenerateBillRequest struct {
	RoomNumber   string         `json:"roomNumber"`
	TenantName   string         `json:"tenantName"`
	Month        int            `json:"month"`
	Year         int            `json:"year"`
	BillDate     string         `json:"billDate"`
	MeterReadings []MeterReading `json:"meterReadings"`
	ItemOverrides []ItemOverride `json:"itemOverrides"`
}

// GeneratedBillLine is a single row in the generated bill output.
type GeneratedBillLine struct {
	ItemID     string  `json:"itemId"`
	Label      string  `json:"label"`
	HasMeter   bool    `json:"hasMeter"`
	Before     float64 `json:"before,omitempty"`
	After      float64 `json:"after,omitempty"`
	Qty        float64 `json:"qty"`
	UnitPrice  float64 `json:"unitPrice"`
	Amount     float64 `json:"amount"`
}

// GeneratedBill is the response returned by the generate endpoint.
type GeneratedBill struct {
	// Template metadata (echoed so the frontend can render a stand-alone bill)
	Title        string `json:"title"`
	BusinessName string `json:"businessName"`
	Address      string `json:"address"`
	ContactLine  string `json:"contactLine"`
	LogoDataURL  string `json:"logoDataUrl"`
	LogoSize     int    `json:"logoSize"`

	BankAccountName   string `json:"bankAccountName"`
	BankAccountNumber string `json:"bankAccountNumber"`
	BankName          string `json:"bankName"`

	DueNotice     string `json:"dueNotice"`
	LateFeeNotice string `json:"lateFeeNotice"`

	QrDataURL string `json:"qrDataUrl"`
	QrCaption string `json:"qrCaption"`

	// Per-bill details
	RoomNumber string `json:"roomNumber"`
	TenantName string `json:"tenantName"`
	Month      int    `json:"month"`
	Year       int    `json:"year"`
	BillDate   string `json:"billDate"`
	BillNumber string `json:"billNumber"`

	Lines      []GeneratedBillLine `json:"lines"`
	GrandTotal float64             `json:"grandTotal"`
}
