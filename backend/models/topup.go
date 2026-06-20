package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// TopupPackage is one purchasable credit bundle. The user pays Amount THB and
// receives Amount + the bonus in credits. Bonus is server-defined so a client
// can never claim a bigger one.
type TopupPackage struct {
	Amount   int64 `bson:"amount"    json:"amount"`   // THB paid
	BonusPct int   `bson:"bonus_pct" json:"bonusPct"` // % extra credits
}

// Credits is what the buyer actually receives: base (1 credit per THB) plus the
// bonus, floored to a whole credit.
func (p TopupPackage) Credits() int64 {
	return p.Amount + p.Amount*int64(p.BonusPct)/100
}

// TopupConfig is the single editable "config table" row that drives the top-up
// page: which packages are offered and where the money must land for a slip to
// verify. Lives in the topup_config collection (one doc, key="default") so it
// can be changed without a redeploy.
type TopupConfig struct {
	ID  bson.ObjectID `bson:"_id,omitempty" json:"-"`
	Key string        `bson:"key"           json:"-"` // always "default"

	// ReceivingPromptPayID + ReceivingName are SabuyHor's own account — the
	// slip's receiver must match these or the top-up is rejected. REQUIRED for
	// top-ups to work (an empty expected receiver would verify anything).
	ReceivingPromptPayID string `bson:"receiving_promptpay_id" json:"receivingPromptPayId"`
	ReceivingName        string `bson:"receiving_name"         json:"receivingName"`
	// ReceivingQRDataURL is an optional static PromptPay QR image to show on the
	// page (the buyer enters the amount themselves; EasySlip checks it).
	ReceivingQRDataURL string `bson:"receiving_qr_data_url,omitempty" json:"receivingQrDataUrl,omitempty"`

	Packages  []TopupPackage `bson:"packages" json:"packages"`
	UpdatedAt time.Time      `bson:"updated_at" json:"-"`
}

// DefaultTopupConfig is seeded on first run. The receiving account is left blank
// on purpose — an operator fills it in (DB or a future admin screen) with the
// real SabuyHor PromptPay before top-ups can verify.
func DefaultTopupConfig() TopupConfig {
	return TopupConfig{
		Key:                  "default",
		ReceivingPromptPayID: "",
		ReceivingName:        "",
		Packages: []TopupPackage{
			{Amount: 100, BonusPct: 0},
			{Amount: 300, BonusPct: 3},
			{Amount: 500, BonusPct: 5},
			{Amount: 1000, BonusPct: 10},
		},
	}
}

// FindPackage returns the configured package for an amount, or nil.
func (c *TopupConfig) FindPackage(amount int64) *TopupPackage {
	for i := range c.Packages {
		if c.Packages[i].Amount == amount {
			return &c.Packages[i]
		}
	}
	return nil
}
