package repositories

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"sabuyhor/backend/models"
)

// LineChatMessageRepository — short-term per-tenant memory for the LINE
// AI assistant. TTL 30 minutes. Indexed for "give me the last N messages
// for this (apartment, line_user)" reads.
type LineChatMessageRepository struct {
	coll *mongo.Collection
}

func NewLineChatMessageRepository(db *mongo.Database) *LineChatMessageRepository {
	return &LineChatMessageRepository{coll: db.Collection("line_chat_messages")}
}

func (r *LineChatMessageRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{
				{Key: "apartment_id", Value: 1},
				{Key: "line_user_id", Value: 1},
				{Key: "created_at", Value: -1},
			},
			Options: options.Index().SetName("by_user_recent"),
		},
		{
			// Auto-expire 24 hours after a message is recorded. Long enough
			// that a tenant can come back the next morning and continue a
			// conversation (e.g. cancel a request they made yesterday)
			// without us bloating context with week-old chatter.
			Keys:    bson.D{{Key: "created_at", Value: 1}},
			Options: options.Index().SetName("ttl_24h").SetExpireAfterSeconds(24 * 60 * 60),
		},
	})
	return err
}

// Append records one turn (user or assistant). Best-effort — failures
// log/return but don't block the agent from replying.
func (r *LineChatMessageRepository) Append(
	ctx context.Context,
	apartmentID bson.ObjectID,
	lineUserID, role, content string,
) error {
	_, err := r.coll.InsertOne(ctx, &models.LineChatMessage{
		ApartmentID: apartmentID,
		LineUserID:  lineUserID,
		Role:        role,
		Content:     content,
		CreatedAt:   time.Now().UTC(),
	})
	return err
}

// RecentByUser returns the last `limit` messages for this user, ordered
// chronologically (oldest first) so the caller can paste them straight
// into the LLM messages array. Limit is capped at 30 internally.
func (r *LineChatMessageRepository) RecentByUser(
	ctx context.Context,
	apartmentID bson.ObjectID,
	lineUserID string,
	limit int,
) ([]models.LineChatMessage, error) {
	if limit <= 0 || limit > 30 {
		limit = 10
	}
	// Find newest first, then reverse to chronological order before returning.
	opts := options.Find().
		SetSort(bson.D{{Key: "created_at", Value: -1}}).
		SetLimit(int64(limit))
	cur, err := r.coll.Find(ctx, bson.M{
		"apartment_id": apartmentID,
		"line_user_id": lineUserID,
	}, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	desc := make([]models.LineChatMessage, 0, limit)
	for cur.Next(ctx) {
		var m models.LineChatMessage
		if err := cur.Decode(&m); err != nil {
			return nil, err
		}
		desc = append(desc, m)
	}
	if err := cur.Err(); err != nil {
		return nil, err
	}

	// Reverse to chronological (oldest → newest).
	out := make([]models.LineChatMessage, len(desc))
	for i, m := range desc {
		out[len(desc)-1-i] = m
	}
	return out, nil
}
