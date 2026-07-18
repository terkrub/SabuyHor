package models

import (
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type CreditTxType string

const (
	CreditTxTypeTopup  CreditTxType = "topup"
	CreditTxTypeCharge CreditTxType = "charge"
	CreditTxTypeRefund CreditTxType = "refund"
	CreditTxTypeBonus  CreditTxType = "bonus"
	// CreditTxTypeExpire records free/promo credits removed by the expiry sweep
	// (Amount negative). Distinct from a charge so reporting can separate credits
	// that lapsed unused from credits actually spent.
	CreditTxTypeExpire CreditTxType = "expire"
)

type CreditTransaction struct {
	ID           bson.ObjectID `bson:"_id,omitempty" json:"id"`
	UserID       bson.ObjectID `bson:"user_id" json:"userId"`
	Type         CreditTxType  `bson:"type" json:"type"`
	Amount       int64         `bson:"amount" json:"amount"`
	BalanceAfter int64         `bson:"balance_after" json:"balanceAfter"`
	Reason       string        `bson:"reason,omitempty" json:"reason,omitempty"`
	// Ref is an optional idempotency key that makes a charge unique. For
	// bill-creation charges it is "bill:<apartmentID>:<roomNumber>:<year>:<month>"
	// so a given room-month is charged at most once — regenerating, re-creating
	// a voided bill, OR deleting and re-creating the room itself (which mints a
	// new room ObjectID but keeps the same number) all reuse the same key and
	// stay free. Two racing requests can't double-charge either (enforced by a
	// unique partial index on {user_id, ref} over charge rows). Topup / refund /
	// bonus rows leave it empty.
	Ref string `bson:"ref,omitempty" json:"ref,omitempty"`
	// Baht is the THB actually paid for a top-up (so the admin dashboard can
	// report revenue exactly, since bonus makes credits > THB). Only set on
	// paid top-up rows; 0/absent elsewhere.
	Baht      int64     `bson:"baht,omitempty" json:"baht,omitempty"`
	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
}

// BillChargeRef builds the per-room-month idempotency key used for bill
// creation charges. Keyed on the STABLE (apartment, room number) slot rather
// than the room's ObjectID so a delete-and-recreate of the same room number in
// the same apartment doesn't incur a second charge for a month already paid.
// Centralized so the charge path and any lookups agree.
func BillChargeRef(apartmentID bson.ObjectID, roomNumber string, year, month int) string {
	return "bill:" + apartmentID.Hex() + ":" + strings.TrimSpace(roomNumber) +
		":" + strconv.Itoa(year) + ":" + strconv.Itoa(month)
}

// SendLineChargeRef builds the idempotency key for charging the LINE-send of a
// bill. Keyed on the bill's own ID so sending a given bill costs once and
// resending it (e.g. "tenant didn't get it") is free. Amount is decided by the
// caller (1 normally, 2 when slip auto-verify is enabled for the apartment).
func SendLineChargeRef(billID bson.ObjectID) string {
	return "sendline:" + billID.Hex()
}

type TopupRequest struct {
	Amount int64  `json:"amount"`
	Reason string `json:"reason"`
}
