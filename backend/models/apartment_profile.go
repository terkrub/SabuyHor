package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// ApartmentProfile is the single source of truth for the "identity + payment"
// fields that every per-apartment template (bill, move-in, reservation, lease)
// used to duplicate. One document per (owner_id, apartment_id). Templates inherit
// these values; a non-empty field on a template overrides its profile value.
//
// Note: this holds the SHARED fields only. Feature-specific settings (bill line
// items/notices, move-in/reservation/lease clauses, lease signature, and the
// bill-only slip-verify toggle) stay on their own templates.
type ApartmentProfile struct {
	ID          bson.ObjectID `bson:"_id,omitempty" json:"id,omitempty"`
	OwnerID     bson.ObjectID `bson:"owner_id" json:"ownerId"`
	ApartmentID bson.ObjectID `bson:"apartment_id" json:"apartmentId"`

	// Identity
	BusinessName string `bson:"business_name" json:"businessName"`
	Address      string `bson:"address" json:"address"`
	ContactLine  string `bson:"contact_line" json:"contactLine"`
	LogoDataURL  string `bson:"logo_data_url" json:"logoDataUrl"`
	LogoSize     int    `bson:"logo_size" json:"logoSize"`

	// Payment
	BankAccountName   string `bson:"bank_account_name" json:"bankAccountName"`
	BankAccountNameEn string `bson:"bank_account_name_en,omitempty" json:"bankAccountNameEn,omitempty"`
	BankAccountNumber string `bson:"bank_account_number" json:"bankAccountNumber"`
	BankName          string `bson:"bank_name" json:"bankName"`
	BankID            string `bson:"bank_id,omitempty" json:"bankId,omitempty"`
	QrDataURL         string `bson:"qr_data_url" json:"qrDataUrl"`
	QrCaption         string `bson:"qr_caption" json:"qrCaption"`
	// PromptPayID/Kind are derived server-side from QrDataURL (same as the bill
	// template) — the client doesn't set them.
	PromptPayID     string `bson:"prompt_pay_id,omitempty" json:"promptPayId,omitempty"`
	PromptPayIDKind string `bson:"prompt_pay_id_kind,omitempty" json:"promptPayIdKind,omitempty"`

	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
}

// UpsertApartmentProfileRequest is the PUT body. PromptPay fields are derived from
// the QR, not accepted from the client.
type UpsertApartmentProfileRequest struct {
	BusinessName      string `json:"businessName"`
	Address           string `json:"address"`
	ContactLine       string `json:"contactLine"`
	LogoDataURL       string `json:"logoDataUrl"`
	LogoSize          int    `json:"logoSize"`
	BankAccountName   string `json:"bankAccountName"`
	BankAccountNameEn string `json:"bankAccountNameEn"`
	BankAccountNumber string `json:"bankAccountNumber"`
	BankName          string `json:"bankName"`
	BankID            string `json:"bankId"`
	QrDataURL         string `json:"qrDataUrl"`
	QrCaption         string `json:"qrCaption"`
}

// pick returns the override when it's set (non-empty), else the base value.
func pick(override, base string) string {
	if override != "" {
		return override
	}
	return base
}

// MergeProfile fills the bill template's empty shared fields from the profile, so
// the effective value is the template's own (override) if set, else the profile's.
// The bill-only fields (Title, notices, Items, SlipVerifyEnabled) are untouched.
func (t *BillTemplate) MergeProfile(p *ApartmentProfile) {
	if t == nil || p == nil {
		return
	}
	t.BusinessName = pick(t.BusinessName, p.BusinessName)
	t.Address = pick(t.Address, p.Address)
	t.ContactLine = pick(t.ContactLine, p.ContactLine)
	if t.LogoDataURL == "" {
		t.LogoDataURL = p.LogoDataURL
		if t.LogoSize == 0 {
			t.LogoSize = p.LogoSize
		}
	}
	t.BankAccountName = pick(t.BankAccountName, p.BankAccountName)
	t.BankAccountNameEn = pick(t.BankAccountNameEn, p.BankAccountNameEn)
	t.BankAccountNumber = pick(t.BankAccountNumber, p.BankAccountNumber)
	t.BankName = pick(t.BankName, p.BankName)
	t.BankID = pick(t.BankID, p.BankID)
	// QR + PromptPay travel together: only inherit them when the template has no
	// QR of its own, so a template's overriding QR keeps its own PromptPay.
	if t.QrDataURL == "" {
		t.QrDataURL = p.QrDataURL
		t.QrCaption = pick(t.QrCaption, p.QrCaption)
		t.PromptPayID = pick(t.PromptPayID, p.PromptPayID)
		t.PromptPayIDKind = pick(t.PromptPayIDKind, p.PromptPayIDKind)
	}
}

// MergeProfile fills the move-in template's empty shared fields from the profile.
func (t *MoveInTemplate) MergeProfile(p *ApartmentProfile) {
	if t == nil || p == nil {
		return
	}
	t.BusinessName = pick(t.BusinessName, p.BusinessName)
	t.Address = pick(t.Address, p.Address)
	t.ContactLine = pick(t.ContactLine, p.ContactLine)
	if t.LogoDataURL == "" {
		t.LogoDataURL = p.LogoDataURL
		if t.LogoSize == 0 {
			t.LogoSize = p.LogoSize
		}
	}
	t.BankAccountName = pick(t.BankAccountName, p.BankAccountName)
	t.BankAccountNumber = pick(t.BankAccountNumber, p.BankAccountNumber)
	t.BankName = pick(t.BankName, p.BankName)
	if t.QrDataURL == "" {
		t.QrDataURL = p.QrDataURL
		t.QrCaption = pick(t.QrCaption, p.QrCaption)
	}
}

// MergeProfile fills the reservation template's empty shared fields from the profile.
func (t *ReservationTemplate) MergeProfile(p *ApartmentProfile) {
	if t == nil || p == nil {
		return
	}
	t.BusinessName = pick(t.BusinessName, p.BusinessName)
	t.Address = pick(t.Address, p.Address)
	t.ContactLine = pick(t.ContactLine, p.ContactLine)
	if t.LogoDataURL == "" {
		t.LogoDataURL = p.LogoDataURL
		if t.LogoSize == 0 {
			t.LogoSize = p.LogoSize
		}
	}
	t.BankAccountName = pick(t.BankAccountName, p.BankAccountName)
	t.BankAccountNumber = pick(t.BankAccountNumber, p.BankAccountNumber)
	t.BankName = pick(t.BankName, p.BankName)
	if t.QrDataURL == "" {
		t.QrDataURL = p.QrDataURL
		t.QrCaption = pick(t.QrCaption, p.QrCaption)
	}
}

// MergeProfile fills the lease template's empty shared fields (identity only — a
// lease has no payment section) from the profile.
func (t *LeaseTemplate) MergeProfile(p *ApartmentProfile) {
	if t == nil || p == nil {
		return
	}
	t.BusinessName = pick(t.BusinessName, p.BusinessName)
	t.Address = pick(t.Address, p.Address)
	if t.LogoDataURL == "" {
		t.LogoDataURL = p.LogoDataURL
		if t.LogoSize == 0 {
			t.LogoSize = p.LogoSize
		}
	}
}
