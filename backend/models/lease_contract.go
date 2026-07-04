package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// LeaseClause is one numbered clause of the lease. Template clauses hold
// `{placeholder}` variables; contract clauses hold the RENDERED text frozen
// at issue time.
type LeaseClause struct {
	ID    string `bson:"id"    json:"id"`
	Title string `bson:"title" json:"title"`
	Body  string `bson:"body"  json:"body"`
}

// LeaseTemplate is the per-apartment lease-contract template. One per
// (owner_id, apartment_id), upserted wholesale like MoveInTemplate. The
// standard Thai clause set is seeded on the FRONTEND (DEFAULT_LEASE_TEMPLATE)
// — the server stores whatever the owner saved.
type LeaseTemplate struct {
	ID          bson.ObjectID `bson:"_id,omitempty"  json:"id,omitempty"`
	OwnerID     bson.ObjectID `bson:"owner_id"       json:"ownerId"`
	ApartmentID bson.ObjectID `bson:"apartment_id"   json:"apartmentId"`

	Title        string `bson:"title"         json:"title"`
	BusinessName string `bson:"business_name" json:"businessName"`
	Address      string `bson:"address"       json:"address"`
	LogoDataURL  string `bson:"logo_data_url" json:"logoDataUrl"`
	LogoSize     int    `bson:"logo_size"     json:"logoSize"`

	// LessorName is printed under the ผู้ให้เช่า signature line.
	LessorName string `bson:"lessor_name" json:"lessorName"`
	// OwnerSignatureDataURL — the owner's signature drawn/uploaded once in
	// settings, auto-stamped on every issued contract. PNG data URL.
	OwnerSignatureDataURL string `bson:"owner_signature_data_url" json:"ownerSignatureDataUrl"`

	// Clauses render in order. Bodies may contain {placeholder} variables —
	// see leaseVars in the controller for the supported set.
	Clauses []LeaseClause `bson:"clauses" json:"clauses"`

	// DefaultContractMonths pre-fills the issue modal (typically 12).
	DefaultContractMonths int `bson:"default_contract_months" json:"defaultContractMonths"`
	// PenaltyText is the free-text value substituted for {ค่าปรับ}.
	PenaltyText string `bson:"penalty_text" json:"penaltyText"`

	// Contract-end reminder settings: when enabled, the lease reminder
	// worker pushes a LINE message to the tenant ReminderLeadDays before
	// EndDate (plus a fixed 7-day final nudge).
	ReminderEnabled  bool `bson:"reminder_enabled"   json:"reminderEnabled"`
	ReminderLeadDays int  `bson:"reminder_lead_days" json:"reminderLeadDays"`

	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
}

type UpsertLeaseTemplateRequest struct {
	Title                 string        `json:"title"`
	BusinessName          string        `json:"businessName"`
	Address               string        `json:"address"`
	LogoDataURL           string        `json:"logoDataUrl"`
	LogoSize              int           `json:"logoSize"`
	LessorName            string        `json:"lessorName"`
	OwnerSignatureDataURL string        `json:"ownerSignatureDataUrl"`
	Clauses               []LeaseClause `json:"clauses"`
	DefaultContractMonths int           `json:"defaultContractMonths"`
	PenaltyText           string        `json:"penaltyText"`
	ReminderEnabled       bool          `json:"reminderEnabled"`
	ReminderLeadDays      int           `json:"reminderLeadDays"`
}

// ─── Lease contract records ─────────────────────────────────────────────────

type LeaseContractStatus string

const (
	// LeaseDraft — created, not yet delivered to the tenant.
	LeaseDraft LeaseContractStatus = "draft"
	// LeaseSent — sign link delivered via LINE (or copied); awaiting signature.
	LeaseSent LeaseContractStatus = "sent"
	// LeaseSigned — tenant signed. Terminal except for cancel (void).
	// "หมดอายุ" is DERIVED at display time (signed && endDate < today),
	// never stored.
	LeaseSigned LeaseContractStatus = "signed"
	// LeaseCancelled — voided by the owner. Terminal. Signature evidence,
	// if any, is retained for audit.
	LeaseCancelled LeaseContractStatus = "cancelled"
)

// LeaseHeaderSnapshot freezes the template header + owner signature at issue
// time. Logo and owner signature are deduped into bill_assets (same
// content-hash store the bill snapshots use) — the *AssetID fields hold the
// hash and the data-URL fields are hydrated on read.
type LeaseHeaderSnapshot struct {
	Title                 string `bson:"title"         json:"title"`
	BusinessName          string `bson:"business_name" json:"businessName"`
	Address               string `bson:"address"       json:"address"`
	LogoDataURL           string `bson:"logo_data_url"           json:"logoDataUrl"`
	LogoAssetID           string `bson:"logo_asset_id,omitempty" json:"logoAssetId,omitempty"`
	LogoSize              int    `bson:"logo_size"     json:"logoSize"`
	LessorName            string `bson:"lessor_name"   json:"lessorName"`
	OwnerSignatureDataURL string `bson:"owner_signature_data_url"           json:"ownerSignatureDataUrl"`
	OwnerSignatureAssetID string `bson:"owner_signature_asset_id,omitempty" json:"ownerSignatureAssetId,omitempty"`
}

// LeaseContract is one issued lease. Immutable after creation — changing
// terms means cancelling and issuing a new contract, so the signature
// evidence always refers to exactly the stored text.
type LeaseContract struct {
	ID          bson.ObjectID `bson:"_id,omitempty" json:"id"`
	OwnerID     bson.ObjectID `bson:"owner_id"      json:"ownerId"`
	ApartmentID bson.ObjectID `bson:"apartment_id"  json:"apartmentId"`
	RoomID      bson.ObjectID `bson:"room_id"       json:"roomId"`
	RoomNumber  string        `bson:"room_number"   json:"roomNumber"`

	// ContractNumber: "CT-" + room number + "-" + start date.
	ContractNumber string `bson:"contract_number" json:"contractNumber"`

	TenantName  string `bson:"tenant_name"  json:"tenantName"`
	TenantPhone string `bson:"tenant_phone" json:"tenantPhone"`
	// TenantIDCard is OPTIONAL and PDPA-sensitive — excluded from list
	// projections, returned only on the detail/public views.
	TenantIDCard  string `bson:"tenant_id_card,omitempty" json:"tenantIdCard,omitempty"`
	TenantAddress string `bson:"tenant_address,omitempty" json:"tenantAddress,omitempty"`

	RentAmount     int64  `bson:"rent_amount"     json:"rentAmount"`
	DepositAmount  int64  `bson:"deposit_amount"  json:"depositAmount"`
	ContractMonths int    `bson:"contract_months" json:"contractMonths"`
	StartDate      string `bson:"start_date"      json:"startDate"` // "2006-01-02"
	EndDate        string `bson:"end_date"        json:"endDate"`   // "2006-01-02"
	DueDay         int    `bson:"due_day"         json:"dueDay"`
	PenaltyText    string `bson:"penalty_text"    json:"penaltyText"`

	// Clauses hold the RENDERED text (placeholders substituted at issue).
	Clauses        []LeaseClause       `bson:"clauses"          json:"clauses"`
	HeaderSnapshot LeaseHeaderSnapshot `bson:"header_snapshot"  json:"headerSnapshot"`

	Status LeaseContractStatus `bson:"status" json:"status"`

	SentAt *time.Time `bson:"sent_at,omitempty" json:"sentAt,omitempty"`
	// SentToLineUserID / SentToDisplayName — audit of WHO the sign link was
	// delivered to. The owner picks the recipient explicitly from the
	// apartment's LINE users (NOT auto-resolved by room, because a room may
	// still be linked to the previous tenant when a new lease is signed).
	SentToLineUserID  string `bson:"sent_to_line_user_id,omitempty" json:"sentToLineUserId,omitempty"`
	SentToDisplayName string `bson:"sent_to_display_name,omitempty" json:"sentToDisplayName,omitempty"`

	SignedAt    *time.Time `bson:"signed_at,omitempty"    json:"signedAt,omitempty"`
	CancelledAt *time.Time `bson:"cancelled_at,omitempty" json:"cancelledAt,omitempty"`
	CancelReason string    `bson:"cancel_reason,omitempty" json:"cancelReason,omitempty"`

	// Signature evidence (Thai ETA §9 ordinary e-signature): the drawn
	// signature image plus capture context. ConsentText stores the exact
	// consent wording the tenant accepted.
	TenantSignatureDataURL string `bson:"tenant_signature_data_url,omitempty" json:"tenantSignatureDataUrl,omitempty"`
	SignedIP               string `bson:"signed_ip,omitempty"         json:"signedIp,omitempty"`
	SignedUserAgent        string `bson:"signed_user_agent,omitempty" json:"signedUserAgent,omitempty"`
	ConsentText            string `bson:"consent_text,omitempty"      json:"consentText,omitempty"`

	// ContentHash = hex SHA-256 over the contract's identifying fields +
	// every rendered clause, computed at issue. First 16 chars print in the
	// evidence footer so a paper copy can be matched to this record.
	ContentHash string `bson:"content_hash" json:"contentHash"`

	CreatedAt       time.Time     `bson:"created_at" json:"createdAt"`
	UpdatedAt       time.Time     `bson:"updated_at" json:"updatedAt"`
	CreatedByUserID bson.ObjectID `bson:"created_by_user_id,omitempty" json:"createdByUserId,omitempty"`
}

type CreateLeaseContractRequest struct {
	RoomID        string `json:"roomId"`
	TenantName    string `json:"tenantName"`
	TenantPhone   string `json:"tenantPhone"`
	TenantIDCard  string `json:"tenantIdCard"`
	TenantAddress string `json:"tenantAddress"`
	// Optional overrides — fall back to room/apartment/template values.
	RentAmount     *int64 `json:"rentAmount"`
	DepositAmount  *int64 `json:"depositAmount"`
	ContractMonths *int   `json:"contractMonths"`
	// StartDate is required, "2006-01-02".
	StartDate string `json:"startDate"`
}

type UpdateLeaseContractStatusRequest struct {
	Status LeaseContractStatus `json:"status"`
	Reason string              `json:"reason"`
}

// SendLeaseContractRequest — the owner chooses the recipient explicitly.
type SendLeaseContractRequest struct {
	LineUserID    string `json:"lineUserId"`
	CustomMessage string `json:"customMessage"`
}

type SignLeaseContractRequest struct {
	SignatureDataURL string `json:"signatureDataUrl"`
	ConsentAccepted  bool   `json:"consentAccepted"`
}

// ─── Lease reminder ledger ──────────────────────────────────────────────────

// LeaseReminder is one "contract ending soon" LINE push, deduped by the
// unique (contract_id, sent_on_day) index — mirror of BillReminder.
type LeaseReminder struct {
	ID           bson.ObjectID `bson:"_id,omitempty" json:"id"`
	OwnerID      bson.ObjectID `bson:"owner_id"      json:"ownerId"`
	ApartmentID  bson.ObjectID `bson:"apartment_id"  json:"apartmentId"`
	ContractID   bson.ObjectID `bson:"contract_id"   json:"contractId"`
	SentOnDay    string        `bson:"sent_on_day"   json:"sentOnDay"` // YYYY-MM-DD Bangkok
	DaysUntilEnd int           `bson:"days_until_end" json:"daysUntilEnd"`
	LineUserID   string        `bson:"line_user_id"  json:"lineUserId"`
	CreatedAt    time.Time     `bson:"created_at"    json:"createdAt"`
}
