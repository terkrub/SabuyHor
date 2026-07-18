package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// ServiceConfig is the single editable "config table" row (key="default") that
// holds the credit cost of each chargeable action. Lives in service_config so
// the operator can retune pricing from the admin screen without a redeploy.
// Values are credits deducted from the apartment owner's wallet.
type ServiceConfig struct {
	ID  bson.ObjectID `bson:"_id,omitempty" json:"-"`
	Key string        `bson:"key" json:"-"` // always "default"

	// BillCharge — credits to create one room-month bill (idempotent per room-month).
	BillCharge int64 `bson:"bill_charge" json:"billCharge"`
	// LineSendCharge — credits to send a bill to a tenant via LINE.
	LineSendCharge int64 `bson:"line_send_charge" json:"lineSendCharge"`
	// LineSendVerifiedCharge — credits to send via LINE when slip auto-verify is
	// on for the apartment (the extra credit pre-pays slip processing).
	LineSendVerifiedCharge int64 `bson:"line_send_verified_charge" json:"lineSendVerifiedCharge"`

	// FreeCredits — sign-up bonus granted to a brand-new account at registration
	// (the promotional free wallet). Editable so the operator can run promos.
	FreeCredits int64 `bson:"free_credits" json:"freeCredits"`
	// FreeCreditsValidDays — how many days the registration free credits stay
	// valid before they expire. 0 = never expires.
	FreeCreditsValidDays int64 `bson:"free_credits_valid_days" json:"freeCreditsValidDays"`

	UpdatedAt time.Time `bson:"updated_at" json:"-"`
}

// DefaultServiceConfig mirrors the values that used to be hardcoded (1 / 1 / 2),
// so seeding changes nothing until an operator edits it.
func DefaultServiceConfig() ServiceConfig {
	return ServiceConfig{
		Key:                    "default",
		BillCharge:             1,
		LineSendCharge:         1,
		LineSendVerifiedCharge: 2,
		// Mirrors the historical STARTER_CREDITS=500 default, now with a 30-day
		// validity so the free wallet expires unless the account starts paying.
		FreeCredits:          500,
		FreeCreditsValidDays: 30,
	}
}

// Sanitize clamps the charge values to a sane range (>= 0, <= 100) so a bad
// admin edit can't make a single action cost a fortune or go negative.
func (c *ServiceConfig) Sanitize() {
	clamp := func(v int64) int64 {
		if v < 0 {
			return 0
		}
		if v > 100 {
			return 100
		}
		return v
	}
	c.BillCharge = clamp(c.BillCharge)
	c.LineSendCharge = clamp(c.LineSendCharge)
	c.LineSendVerifiedCharge = clamp(c.LineSendVerifiedCharge)

	// The free-credit policy has its own, wider ranges — a sign-up bonus is
	// legitimately much larger than a per-action charge, so it must NOT share the
	// 0..100 charge clamp (that would silently truncate a 500-credit promo).
	if c.FreeCredits < 0 {
		c.FreeCredits = 0
	} else if c.FreeCredits > 100000 {
		c.FreeCredits = 100000
	}
	if c.FreeCreditsValidDays < 0 {
		c.FreeCreditsValidDays = 0
	} else if c.FreeCreditsValidDays > 3650 {
		c.FreeCreditsValidDays = 3650
	}
}
