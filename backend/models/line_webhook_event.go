package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// LineWebhookEvent records the IDs of webhook events we've already
// processed, so LINE's "Webhook redelivery" feature can't make us double-
// process a single logical event (e.g. linking a room twice or sending the
// same AI reply twice).
//
// LINE includes a unique `webhookEventId` on each event in the payload.
// The repository uses an upsert against a unique index on event_id; the
// first writer wins, retries become no-ops.
//
// Records auto-purge after 7 days (TTL on received_at). LINE only
// redelivers within ~24 hours, so 7 days is comfortably safe.
type LineWebhookEvent struct {
	ID          bson.ObjectID `bson:"_id,omitempty"`
	EventID     string        `bson:"event_id"`
	ApartmentID bson.ObjectID `bson:"apartment_id"`
	EventType   string        `bson:"event_type"` // follow / unfollow / message / etc.
	ReceivedAt  time.Time     `bson:"received_at"`
}
