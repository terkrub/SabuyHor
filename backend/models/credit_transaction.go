package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type CreditTxType string

const (
	CreditTxTypeTopup  CreditTxType = "topup"
	CreditTxTypeCharge CreditTxType = "charge"
	CreditTxTypeRefund CreditTxType = "refund"
	CreditTxTypeBonus  CreditTxType = "bonus"
)

type CreditTransaction struct {
	ID           bson.ObjectID `bson:"_id,omitempty" json:"id"`
	UserID       bson.ObjectID `bson:"user_id" json:"userId"`
	Type         CreditTxType  `bson:"type" json:"type"`
	Amount       int64         `bson:"amount" json:"amount"`
	BalanceAfter int64         `bson:"balance_after" json:"balanceAfter"`
	Reason       string        `bson:"reason,omitempty" json:"reason,omitempty"`
	CreatedAt    time.Time     `bson:"created_at" json:"createdAt"`
}

type TopupRequest struct {
	Amount int64  `json:"amount"`
	Reason string `json:"reason"`
}
