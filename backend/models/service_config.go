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
}
