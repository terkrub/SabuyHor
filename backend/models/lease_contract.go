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

// Lease template modes.
const (
	// LeaseModeClauses — the built-in structured Thai-clause editor
	// (default; the original lease flow).
	LeaseModeClauses = "clauses"
	// LeaseModePDF — the owner uploads their OWN contract PDF and places
	// one or more signature fields on it; the tenant's drawn signature is
	// stamped into every field at view/download time.
	LeaseModePDF = "pdf"
)

// Signature-field roles (who gets stamped into the box).
const (
	LeaseSignRoleTenant = "tenant" // the tenant's drawn signature
	LeaseSignRoleOwner  = "owner"  // the owner's pre-set signature
)

// Placed-field types on an uploaded PDF.
const (
	// LeaseFieldSignature — a drawn-signature box (Role tenant|owner).
	// Default/empty for back-compat with the signature-only first version.
	LeaseFieldSignature = "signature"
	// LeaseFieldAutofill — text auto-filled from the contract's own data
	// (Variable names which value, e.g. ชื่อผู้เช่า / ห้อง / วันเริ่มสัญญา).
	LeaseFieldAutofill = "autofill"
	// LeaseFieldInput — free text the TENANT types on the sign page
	// (Label is what the tenant sees, e.g. "เลขบัตรประชาชน").
	LeaseFieldInput = "input"
)

// LeaseSignatureField is one placed field on the uploaded PDF (signature,
// auto-filled text, or tenant-typed text — Type selects which). Coordinates
// are NORMALISED (0..1) relative to the page so stamping is resolution-
// independent: X/Y are the box's top-left as a fraction of page width/height
// (top-left origin, matching the browser overlay), W/H its size. The stamp
// step flips Y for pdf-lib's bottom-left origin.
type LeaseSignatureField struct {
	ID   string  `bson:"id"    json:"id"`
	Page int     `bson:"page"  json:"page"` // 1-based
	X    float64 `bson:"x"     json:"x"`
	Y    float64 `bson:"y"     json:"y"`
	W    float64 `bson:"w"     json:"w"`
	H    float64 `bson:"h"     json:"h"`
	// Type is "signature" (default/empty), "autofill", or "input".
	Type string `bson:"type,omitempty" json:"type,omitempty"`
	// Role applies to signature fields: tenant | owner.
	Role string `bson:"role,omitempty" json:"role,omitempty"`
	// Variable applies to autofill fields: the placeholder key to fill.
	Variable string `bson:"variable,omitempty" json:"variable,omitempty"`
	// Label applies to input fields: what the tenant sees on the sign page.
	Label string `bson:"label,omitempty" json:"label,omitempty"`
}

// FieldType returns the effective type, defaulting empty → signature so the
// original signature-only contracts keep working.
func (f LeaseSignatureField) FieldType() string {
	if f.Type == "" {
		return LeaseFieldSignature
	}
	return f.Type
}

// LeaseTemplate is the per-apartment lease-contract template. One per
// (owner_id, apartment_id), upserted wholesale like MoveInTemplate. The
// standard Thai clause set is seeded on the FRONTEND (DEFAULT_LEASE_TEMPLATE)
// — the server stores whatever the owner saved.
type LeaseTemplate struct {
	ID          bson.ObjectID `bson:"_id,omitempty"  json:"id,omitempty"`
	OwnerID     bson.ObjectID `bson:"owner_id"       json:"ownerId"`
	ApartmentID bson.ObjectID `bson:"apartment_id"   json:"apartmentId"`

	// Mode selects the contract source: LeaseModeClauses (built-in editor,
	// default) or LeaseModePDF (owner-uploaded PDF + placed signature
	// fields). Empty is treated as LeaseModeClauses for back-compat.
	Mode string `bson:"mode,omitempty" json:"mode"`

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
	// see leaseVars in the controller for the supported set. (LeaseModeClauses)
	Clauses []LeaseClause `bson:"clauses" json:"clauses"`

	// ─── LeaseModePDF fields ──────────────────────────────────────────────
	// PdfDataURL is the owner's uploaded contract PDF (data:application/pdf).
	// Stored deduped in bill_assets via PdfAssetID; the data URL is hydrated
	// on read and left empty on write once deduped (same pattern as the logo).
	PdfDataURL  string `bson:"pdf_data_url,omitempty"  json:"pdfDataUrl,omitempty"`
	PdfAssetID  string `bson:"pdf_asset_id,omitempty"  json:"pdfAssetId,omitempty"`
	PdfFileName string `bson:"pdf_file_name,omitempty" json:"pdfFileName,omitempty"`
	// SignatureFields are the owner-placed boxes the tenant (and owner)
	// signature stamp into. At least one tenant field is required to save a
	// PDF-mode template.
	SignatureFields []LeaseSignatureField `bson:"signature_fields,omitempty" json:"signatureFields,omitempty"`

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
	Mode                  string                `json:"mode"`
	Title                 string                `json:"title"`
	BusinessName          string                `json:"businessName"`
	Address               string                `json:"address"`
	LogoDataURL           string                `json:"logoDataUrl"`
	LogoSize              int                   `json:"logoSize"`
	LessorName            string                `json:"lessorName"`
	OwnerSignatureDataURL string                `json:"ownerSignatureDataUrl"`
	Clauses               []LeaseClause         `json:"clauses"`
	PdfDataURL            string                `json:"pdfDataUrl"`
	PdfFileName           string                `json:"pdfFileName"`
	SignatureFields       []LeaseSignatureField `json:"signatureFields"`
	DefaultContractMonths int                   `json:"defaultContractMonths"`
	PenaltyText           string                `json:"penaltyText"`
	ReminderEnabled       bool                  `json:"reminderEnabled"`
	ReminderLeadDays      int                   `json:"reminderLeadDays"`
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

// LeasePDFSnapshot freezes the uploaded contract PDF + placed signature
// fields at issue time (LeaseModePDF). The PDF is deduped into bill_assets
// via PdfAssetID; PdfDataURL is hydrated on read.
type LeasePDFSnapshot struct {
	PdfDataURL      string                `bson:"pdf_data_url,omitempty"  json:"pdfDataUrl,omitempty"`
	PdfAssetID      string                `bson:"pdf_asset_id,omitempty"  json:"pdfAssetId,omitempty"`
	PdfFileName     string                `bson:"pdf_file_name,omitempty" json:"pdfFileName,omitempty"`
	SignatureFields []LeaseSignatureField `bson:"signature_fields,omitempty" json:"signatureFields,omitempty"`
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

	// Mode mirrors the template mode this contract was issued from
	// (LeaseModeClauses default). PDF-mode contracts carry PDFSnapshot
	// instead of Clauses.
	Mode string `bson:"mode,omitempty" json:"mode"`

	// Clauses hold the RENDERED text (placeholders substituted at issue).
	// (LeaseModeClauses)
	Clauses        []LeaseClause       `bson:"clauses"          json:"clauses"`
	HeaderSnapshot LeaseHeaderSnapshot `bson:"header_snapshot"  json:"headerSnapshot"`
	// PDFSnapshot carries the frozen uploaded PDF + placed fields.
	// (LeaseModePDF)
	PDFSnapshot LeasePDFSnapshot `bson:"pdf_snapshot,omitempty" json:"pdfSnapshot,omitempty"`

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
	// FieldValues holds the text the tenant typed into LeaseFieldInput fields
	// on the sign page (keyed by field ID). Captured at sign, stamped into the
	// PDF at view/download. PDF-mode only.
	FieldValues map[string]string `bson:"field_values,omitempty" json:"fieldValues,omitempty"`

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
	// FieldValues are the tenant-typed values for LeaseFieldInput fields
	// (keyed by field ID). Optional; validated + filtered server-side.
	FieldValues map[string]string `json:"fieldValues"`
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
