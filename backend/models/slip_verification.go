package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// SlipVerificationStatus tracks the lifecycle of a single tenant slip
// upload as it moves through EasySlip verification + bill matching.
type SlipVerificationStatus string

const (
	// SlipPending means EasySlip hasn't yet returned a verifiable
	// transaction. We retry every 10 min until the deadline.
	SlipPending SlipVerificationStatus = "pending"
	// SlipVerifiedPaid — EasySlip verified, receiver matches, and we
	// auto-marked one or more bills paid.
	SlipVerifiedPaid SlipVerificationStatus = "verified_paid"
	// SlipVerifiedUnmatched — EasySlip verified BUT no bill amount
	// matched the slip amount (or sum-of-bills). Owner credits manually.
	SlipVerifiedUnmatched SlipVerificationStatus = "verified_unmatched"
	// SlipVerifiedWrongReceiver — EasySlip verified BUT receiver doesn't
	// match the apartment's account. Owner reviews; likely a tenant who
	// paid someone else by mistake.
	SlipVerifiedWrongReceiver SlipVerificationStatus = "verified_wrong_receiver"
	// SlipFailedFinal — exhausted retry window without a verification.
	// Could be invalid payload, slip from a non-supported bank, or
	// EasySlip being unable to find the transaction.
	SlipFailedFinal SlipVerificationStatus = "failed_final"
)

// SlipVerification records every inbound slip image (or rather: every
// inbound image whose QR decoded successfully). One document per
// LINE-message — `MessageID` uniques per channel so re-deliveries dedup.
type SlipVerification struct {
	ID          bson.ObjectID `bson:"_id,omitempty"  json:"id"`
	OwnerID     bson.ObjectID `bson:"owner_id"       json:"ownerId"`
	ApartmentID bson.ObjectID `bson:"apartment_id"   json:"apartmentId"`
	RoomID      bson.ObjectID `bson:"room_id"        json:"roomId"`
	LineUserID  string        `bson:"line_user_id"   json:"lineUserId"`
	MessageID   string        `bson:"message_id"     json:"messageId"`

	QRPayload string `bson:"qr_payload"     json:"qrPayload"`

	Status        SlipVerificationStatus `bson:"status"           json:"status"`
	Amount        float64                `bson:"amount,omitempty" json:"amount,omitempty"`
	TransRef      string                 `bson:"trans_ref,omitempty" json:"transRef,omitempty"`
	ReceiverName  string                 `bson:"receiver_name,omitempty" json:"receiverName,omitempty"`
	VerifyReason  string                 `bson:"verify_reason,omitempty" json:"verifyReason,omitempty"`
	LastError     string                 `bson:"last_error,omitempty"    json:"lastError,omitempty"`
	Attempts      int                    `bson:"attempts"                json:"attempts"`
	LastAttemptAt time.Time              `bson:"last_attempt_at"         json:"lastAttemptAt"`
	NextAttemptAt time.Time              `bson:"next_attempt_at"         json:"nextAttemptAt"`
	DeadlineAt    time.Time              `bson:"deadline_at"             json:"deadlineAt"`

	// PaidBillIDs lists bills auto-marked paid by this slip. Multiple
	// when the tenant paid for several months at once (split-pay
	// reverse: one slip clears N bills oldest-first).
	PaidBillIDs []bson.ObjectID `bson:"paid_bill_ids,omitempty" json:"paidBillIds,omitempty"`

	CreatedAt  time.Time  `bson:"created_at" json:"createdAt"`
	UpdatedAt  time.Time  `bson:"updated_at" json:"updatedAt"`
	SettledAt  *time.Time `bson:"settled_at,omitempty"  json:"settledAt,omitempty"`
}
