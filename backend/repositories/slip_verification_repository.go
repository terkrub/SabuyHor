package repositories

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"sabuyhor/backend/models"
)

// SlipVerificationRepository persists tenant slip uploads + their
// EasySlip-verification lifecycle. Indexed so the retry worker can
// quickly find rows due for another attempt.
type SlipVerificationRepository struct {
	coll *mongo.Collection
}

func NewSlipVerificationRepository(db *mongo.Database) *SlipVerificationRepository {
	return &SlipVerificationRepository{coll: db.Collection("slip_verifications")}
}

func (r *SlipVerificationRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			// Unique per LINE message — natural dedup against webhook
			// redelivery. A single tenant message can only ever spawn
			// one verification record.
			Keys: bson.D{
				{Key: "apartment_id", Value: 1},
				{Key: "message_id", Value: 1},
			},
			Options: options.Index().SetName("uniq_apartment_message").SetUnique(true),
		},
		{
			// Retry worker filter — only inspect pending rows.
			Keys: bson.D{
				{Key: "status", Value: 1},
				{Key: "next_attempt_at", Value: 1},
			},
			Options: options.Index().SetName("status_next_attempt"),
		},
		{
			// Owner dashboard — "recent slips".
			Keys: bson.D{
				{Key: "apartment_id", Value: 1},
				{Key: "created_at", Value: -1},
			},
			Options: options.Index().SetName("by_apartment_recent"),
		},
		{
			// 90-day TTL — slip history doesn't need to live forever;
			// the paid bills themselves are the canonical record.
			Keys:    bson.D{{Key: "created_at", Value: 1}},
			Options: options.Index().SetName("ttl_90d").SetExpireAfterSeconds(90 * 24 * 60 * 60),
		},
	})
	return err
}

// Create inserts a new verification record. Returns ErrDuplicate when
// this (apartment, message_id) pair already exists — caller should treat
// as "we already saw this webhook, ignore".
func (r *SlipVerificationRepository) Create(ctx context.Context, v *models.SlipVerification) error {
	now := time.Now().UTC()
	if v.CreatedAt.IsZero() {
		v.CreatedAt = now
	}
	v.UpdatedAt = now
	_, err := r.coll.InsertOne(ctx, v)
	if mongo.IsDuplicateKeyError(err) {
		return ErrDuplicate
	}
	return err
}

// UpdateAfterAttempt records the outcome of one EasySlip call. Stores
// new status, attempt counter, timestamps, and (optionally) the slip
// data we extracted. Returns ErrNotFound when the row was deleted in
// between (TTL expiry, manual cleanup).
func (r *SlipVerificationRepository) UpdateAfterAttempt(
	ctx context.Context,
	id bson.ObjectID,
	update bson.M,
) error {
	update["updated_at"] = time.Now().UTC()
	res, err := r.coll.UpdateByID(ctx, id, bson.M{"$set": update})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// ListReadyForRetry returns pending rows whose next_attempt_at has
// passed. Capped at `limit` to keep one tick bounded; the worker calls
// repeatedly when many slips are queued.
func (r *SlipVerificationRepository) ListReadyForRetry(
	ctx context.Context,
	now time.Time,
	limit int,
) ([]models.SlipVerification, error) {
	if limit <= 0 {
		limit = 20
	}
	opts := options.Find().
		SetSort(bson.D{{Key: "next_attempt_at", Value: 1}}).
		SetLimit(int64(limit))
	cur, err := r.coll.Find(ctx, bson.M{
		"status":          models.SlipPending,
		"next_attempt_at": bson.M{"$lte": now.UTC()},
	}, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	out := make([]models.SlipVerification, 0)
	for cur.Next(ctx) {
		var v models.SlipVerification
		if err := cur.Decode(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, cur.Err()
}

// GetByID fetches one record. Used by tests + admin views.
func (r *SlipVerificationRepository) GetByID(
	ctx context.Context,
	id bson.ObjectID,
) (*models.SlipVerification, error) {
	var v models.SlipVerification
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&v)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}
