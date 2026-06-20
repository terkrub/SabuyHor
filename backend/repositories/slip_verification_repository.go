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

// HasCreditedTransRef reports whether another slip in this apartment already
// recorded the same bank transaction reference in a credited state
// (auto-verified-paid OR manually approved) — i.e. this is a re-sent duplicate
// of a payment that was already counted. An empty transRef always returns
// false (failed slips never read a reference, so we can't dedup them).
func (r *SlipVerificationRepository) HasCreditedTransRef(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
	transRef string,
	excludeID bson.ObjectID,
) (bool, error) {
	if transRef == "" {
		return false, nil
	}
	filter := bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
		"trans_ref":    transRef,
		"status": bson.M{"$in": bson.A{
			models.SlipVerifiedPaid,
			models.SlipManuallyApproved,
		}},
	}
	if !excludeID.IsZero() {
		filter["_id"] = bson.M{"$ne": excludeID}
	}
	n, err := r.coll.CountDocuments(ctx, filter)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// ListForReview returns an apartment's slips whose status is in `statuses`,
// newest first — used by the owner-side manual-review queue. The heavy image
// bytes are stripped from each row (fetch them via GetOwned), but HasImage is
// set so the UI knows whether a thumbnail exists.
func (r *SlipVerificationRepository) ListForReview(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
	statuses []models.SlipVerificationStatus,
	limit int,
) ([]models.SlipVerification, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	opts := options.Find().
		SetSort(bson.D{{Key: "created_at", Value: -1}}).
		SetLimit(int64(limit))
	cur, err := r.coll.Find(ctx, bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
		"status":       bson.M{"$in": statuses},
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
		v.HasImage = len(v.SlipImageData) > 0
		v.SlipImageData = nil // strip heavy bytes from the list payload
		out = append(out, v)
	}
	return out, cur.Err()
}

// GetOwned fetches one verification scoped to its owner — used for the image
// endpoint + manual approve/reject. Includes the image bytes.
func (r *SlipVerificationRepository) GetOwned(
	ctx context.Context,
	ownerID, id bson.ObjectID,
) (*models.SlipVerification, error) {
	var v models.SlipVerification
	err := r.coll.FindOne(ctx, bson.M{"_id": id, "owner_id": ownerID}).Decode(&v)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// UpdateOwned applies an owner-scoped $set. Returns ErrNotFound when the row
// doesn't exist or belongs to another owner.
func (r *SlipVerificationRepository) UpdateOwned(
	ctx context.Context,
	ownerID, id bson.ObjectID,
	set bson.M,
) error {
	set["updated_at"] = time.Now().UTC()
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": id, "owner_id": ownerID},
		bson.M{"$set": set})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// ResolveIfPending atomically moves a slip out of a review-pending state. The
// $set applies ONLY while the slip is still one of the pending-review statuses,
// so two concurrent approve/reject requests can never both succeed — the loser
// gets claimed=false (and must not re-notify the tenant). Returns whether this
// call won the transition.
func (r *SlipVerificationRepository) ResolveIfPending(
	ctx context.Context,
	ownerID, id bson.ObjectID,
	set bson.M,
) (bool, error) {
	set["updated_at"] = time.Now().UTC()
	res, err := r.coll.UpdateOne(ctx,
		bson.M{
			"_id":      id,
			"owner_id": ownerID,
			"status": bson.M{"$in": bson.A{
				models.SlipVerifiedUnmatched,
				models.SlipVerifiedWrongReceiver,
				models.SlipFailedFinal,
			}},
		},
		bson.M{"$set": set})
	if err != nil {
		return false, err
	}
	return res.MatchedCount > 0, nil
}
