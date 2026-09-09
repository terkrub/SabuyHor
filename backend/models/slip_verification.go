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
	// SlipPartialCredit — EasySlip verified and the money WAS credited, but it
	// didn't cover the bill in full (classically: the tenant paid grandTotal
	// while a late penalty was outstanding). The bill stays open with a
	// residual. This is a distinct state from SlipVerifiedPaid so the owner is
	// actually told there's an outstanding balance — previously it was filed
	// under "ดำเนินการแล้ว" and only the TENANT was informed.
	//
	// IMPORTANT: money was credited, so this status MUST be counted by
	// HasCreditedTransRef alongside the fully-paid ones. Leaving it out would
	// let a re-sent slip be credited a second time.
	SlipPartialCredit SlipVerificationStatus = "partial_credit"
	// SlipVerifiedWrongReceiver — EasySlip verified BUT receiver doesn't
	// match the apartment's account. Owner reviews; likely a tenant who
	// paid someone else by mistake.
	SlipVerifiedWrongReceiver SlipVerificationStatus = "verified_wrong_receiver"
	// SlipFailedFinal — exhausted retry window without a verification.
	// Could be invalid payload, slip from a non-supported bank, or
	// EasySlip being unable to find the transaction.
	SlipFailedFinal SlipVerificationStatus = "failed_final"
	// SlipManuallyApproved — the owner reviewed the slip on the website and
	// confirmed the payment, marking the chosen bill(s) paid by hand. The
	// terminal state for a successful manual review.
	SlipManuallyApproved SlipVerificationStatus = "manually_approved"
	// SlipDismissed — the owner reviewed the slip and rejected it (invalid,
	// duplicate, or not a real payment). No bills were marked paid.
	SlipDismissed SlipVerificationStatus = "dismissed"
	// SlipClosed — the owner cleared the slip out of the review queue without
	// judging the payment, typically because they had already settled it by
	// hand (marked the bill paid, took cash, sorted it over the phone) and the
	// row was just sitting there. No bills are touched and — unlike
	// SlipDismissed — the tenant is NOT told to re-send anything, because as
	// far as they are concerned the payment went through.
	SlipClosed SlipVerificationStatus = "closed"
	// SlipDuplicate — the slip's bank transaction reference was already
	// credited by an earlier slip. Auto-detected; no bills are marked paid so
	// one payment can never be counted twice.
	SlipDuplicate SlipVerificationStatus = "duplicate"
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

	// PaidBillIDs lists bills marked paid by this slip — auto-matched, or
	// chosen by the owner during manual review. Multiple when the tenant
	// paid for several months at once (split-pay reverse).
	PaidBillIDs []bson.ObjectID `bson:"paid_bill_ids,omitempty" json:"paidBillIds,omitempty"`

	// OverpaidAmount is the surplus when the slip exceeded everything the
	// room owed: the bills are settled and this much is refundable to the
	// tenant. Shown in the review history so the owner remembers to return it.
	OverpaidAmount float64 `bson:"overpaid_amount,omitempty" json:"overpaidAmount,omitempty"`

	// SlipImageData holds the raw slip image bytes so the owner can see the
	// slip during review and in the resolved history. Captured at intake and
	// retained for every state (auto-paid included) until the row's 90-day
	// TTL sweeps it. Never serialized — streamed via the image endpoint.
	SlipImageData []byte `bson:"slip_image_data,omitempty" json:"-"`
	SlipImageMime string `bson:"slip_image_mime,omitempty" json:"-"`

	// CreditStartedAt is set (once, atomically) immediately BEFORE this slip
	// credits any bill. It exists because crediting bills and recording the
	// slip's outcome are two separate writes: if the process dies between them
	// the row is still `pending`, and without this marker the retry worker
	// would credit the same bank transfer a second time. Presence means "money
	// may already have moved for this slip — do not credit again."
	CreditStartedAt *time.Time `bson:"credit_started_at,omitempty" json:"creditStartedAt,omitempty"`

	// DecidedAt / DecisionNote record an owner's manual approve/reject.
	DecidedAt    *time.Time `bson:"decided_at,omitempty"    json:"decidedAt,omitempty"`
	DecisionNote string     `bson:"decision_note,omitempty" json:"decisionNote,omitempty"`

	CreatedAt time.Time  `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time  `bson:"updated_at" json:"updatedAt"`
	SettledAt *time.Time `bson:"settled_at,omitempty"  json:"settledAt,omitempty"`

	// HasImage is computed at list time (not persisted) so the UI knows
	// whether a slip thumbnail exists without shipping the bytes.
	HasImage bool `bson:"-" json:"hasImage"`
}
