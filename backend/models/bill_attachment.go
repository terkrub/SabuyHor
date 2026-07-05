package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// BillAttachment is a temporary store for image / PDF renderings of a bill,
// used to back the public URLs LINE Flex Messages point at.
//
// Lifecycle: created when the owner sends a bill to LINE; expires after
// the configured TTL so the chat history link is meaningful for ~3 months
// then quietly disappears.
type BillAttachment struct {
	ID          bson.ObjectID `bson:"_id,omitempty" json:"id"`
	OwnerID     bson.ObjectID `bson:"owner_id"      json:"ownerId"`
	ApartmentID bson.ObjectID `bson:"apartment_id"  json:"apartmentId"`
	BillID      bson.ObjectID `bson:"bill_id"       json:"billId"`
	// Kind narrows which collection the bill came from:
	//   "monthly" → bills, "moveIn" → move_in_bills
	Kind string `bson:"kind" json:"kind"`
	// MimeType is "image/png" or "application/pdf".
	MimeType string `bson:"mime_type" json:"mimeType"`
	// ContentHash is the hex SHA-256 of Data. Only set for reusable
	// attachments (currently kind "qr") — it's how storeBillQRAttachment
	// decides a stored copy still matches the bill's CURRENT snapshot QR.
	// A bill regenerate replaces the snapshot in place (same _id) and can
	// swap the payment QR, so matching on (bill_id, kind) alone would serve
	// an outdated QR; the hash guards against that. Empty on legacy /
	// image / pdf attachments.
	ContentHash string `bson:"content_hash,omitempty" json:"-"`
	// Data holds the raw bytes. BSON binary, max 16MB per document — typical
	// renderings are well under 1MB so this is fine.
	Data []byte `bson:"data" json:"-"`

	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	ExpiresAt time.Time `bson:"expires_at" json:"expiresAt"`
}
