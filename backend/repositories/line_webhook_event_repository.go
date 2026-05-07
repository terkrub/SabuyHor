package repositories

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"sabuyhor/backend/models"
)

// LineWebhookEventRepository is a tiny dedup table for LINE webhook events.
// One unique index on event_id + a TTL on received_at → seven days of
// dedup history at zero ongoing maintenance.
type LineWebhookEventRepository struct {
	coll *mongo.Collection
}

func NewLineWebhookEventRepository(db *mongo.Database) *LineWebhookEventRepository {
	return &LineWebhookEventRepository{coll: db.Collection("line_webhook_events")}
}

func (r *LineWebhookEventRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: "event_id", Value: 1}},
			Options: options.Index().SetName("event_id_unique").SetUnique(true),
		},
		{
			// Auto-expire 7 days after received_at. LINE redelivers within
			// ~24h, so this is plenty of margin.
			Keys:    bson.D{{Key: "received_at", Value: 1}},
			Options: options.Index().SetName("ttl_7d").SetExpireAfterSeconds(7 * 24 * 60 * 60),
		},
	})
	return err
}

// MarkProcessed records that we've handled an event. Returns:
//
//   - true  → first time we've seen this event_id, caller should process it
//   - false → already seen (this is a redelivery), caller should skip
//
// Errors are returned as-is. The function uses an InsertOne and treats a
// duplicate-key error as the dedup signal — atomic, no race possible.
func (r *LineWebhookEventRepository) MarkProcessed(
	ctx context.Context,
	eventID, eventType string,
	apartmentID bson.ObjectID,
) (bool, error) {
	_, err := r.coll.InsertOne(ctx, &models.LineWebhookEvent{
		EventID:     eventID,
		ApartmentID: apartmentID,
		EventType:   eventType,
		ReceivedAt:  time.Now().UTC(),
	})
	if err == nil {
		return true, nil
	}
	if mongo.IsDuplicateKeyError(err) {
		return false, nil
	}
	return false, err
}
