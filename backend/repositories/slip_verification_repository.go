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
	res, err := r.coll.InsertOne(ctx, v)
	if mongo.IsDuplicateKeyError(err) {
		return ErrDuplicate
	}
	if err != nil {
		return err
	}
	// Capture the generated _id back onto the struct. Without this the caller
	// holds a ZERO ObjectID, so the first attempt's UpdateAfterAttempt matches
	// nothing ("slip persist-final error id=000000000000000000000000: not found")
	// and that attempt's outcome — including a SUCCESS — is silently dropped.
	if oid, ok := res.InsertedID.(bson.ObjectID); ok {
		v.ID = oid
	}
	return nil
}

// ClaimForCredit atomically marks a row as "crediting has begun", returning
// true only for the caller that won the claim. It is the last line of defence
// against crediting one bank transfer twice.
//
// Why it's needed even though the terminal write is now detached: crediting
// bills and recording the slip's outcome are two separate writes and cannot be
// made atomic without a transaction. If the process dies between them, the row
// is still `pending` and the retry worker would happily credit the same
// transfer again — the transRef dedupe can't see it, because that only counts
// OTHER rows in a credited state. The claim closes that window: it is written
// BEFORE any money moves, so a re-entry finds it set and refuses.
//
// The $exists guard is the compare-and-set; Mongo applies it atomically to the
// single document, so two concurrent attempts cannot both win.
func (r *SlipVerificationRepository) ClaimForCredit(
	ctx context.Context,
	id bson.ObjectID,
) (bool, error) {
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": id, "credit_started_at": bson.M{"$exists": false}},
		bson.M{"$set": bson.M{"credit_started_at": time.Now().UTC()}},
	)
	if err != nil {
		return false, err
	}
	return res.MatchedCount > 0, nil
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
		// SlipPartialCredit belongs here: money WAS credited, so a re-sent
		// slip carrying the same transRef must be caught as a duplicate.
		"status": bson.M{"$in": bson.A{
			models.SlipVerifiedPaid,
			models.SlipPartialCredit,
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

// HasCreditedDuplicate reports whether ANOTHER slip in this apartment already
// credited the same payment, matching on the bank transaction reference OR the
// slip's own QR payload.
//
// Why the QR payload matters: HasCreditedTransRef alone returns false the
// instant trans_ref is empty — and it IS empty whenever verification failed
// before EasySlip could read it. Production hit exactly that: one payment
// produced three rows from the same slip image, one credited and one with no
// trans_ref at all. The transRef-only guard could not see the second, so the
// owner could approve it from the review queue and credit the same money twice.
//
// The slip's QR encodes its own transaction reference (it literally contains
// the transRef digits), so it is unique per payment and survives a failed
// verification — it is captured at intake, before EasySlip is ever called.
// That makes it the right fallback key.
func (r *SlipVerificationRepository) HasCreditedDuplicate(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
	transRef, qrPayload string,
	excludeID bson.ObjectID,
) (bool, error) {
	keys := bson.A{}
	if transRef != "" {
		keys = append(keys, bson.M{"trans_ref": transRef})
	}
	if qrPayload != "" {
		keys = append(keys, bson.M{"qr_payload": qrPayload})
	}
	if len(keys) == 0 {
		return false, nil
	}
	filter := bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
		"$or":          keys,
		"status": bson.M{"$in": bson.A{
			models.SlipVerifiedPaid,
			models.SlipPartialCredit,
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

// CountForReview counts slips in the given statuses — the sidebar badge for
// ตรวจสอบสลิป. Takes the same status list the review queue filters on so the
// badge and the page can never disagree about what "pending" means.
func (r *SlipVerificationRepository) CountForReview(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
	statuses []models.SlipVerificationStatus,
) (int64, error) {
	if len(statuses) == 0 {
		return 0, nil
	}
	return r.coll.CountDocuments(ctx, bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
		"status":       bson.M{"$in": statuses},
	})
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

// DeleteByApartment removes every slip-verification row for an apartment
// (cascade on apartment delete), owner-scoped. Without this the rows — and
// their tenant bank-slip image PII — would linger until the 90-day TTL even
// though the apartment they belong to is gone.
func (r *SlipVerificationRepository) DeleteByApartment(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
) (int64, error) {
	res, err := r.coll.DeleteMany(ctx, bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
	})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}

// PurgeResolvedImages strips the heavy slip image bytes from slips that have
// reached a settled terminal state and haven't been touched since `before`
// (updated_at is bumped on every state change, so this means "decided ≥14d ago
// and nothing has happened since"). The bill marked paid + the parsed slip
// fields (amount, trans_ref, receiver) remain the canonical record — only the
// sensitive, PII-heavy pixels are dropped. Slips still under review (pending,
// verified_unmatched, verified_wrong_receiver, failed_final) keep their image
// until the 90-day TTL sweeps the whole row. Returns how many rows were
// stripped. Idempotent: the slip_image_data $exists guard skips already-purged
// rows so re-runs are cheap.
func (r *SlipVerificationRepository) PurgeResolvedImages(
	ctx context.Context,
	before time.Time,
) (int64, error) {
	res, err := r.coll.UpdateMany(ctx,
		bson.M{
			"status": bson.M{"$in": bson.A{
				models.SlipVerifiedPaid,
				models.SlipManuallyApproved,
				models.SlipDismissed,
				models.SlipClosed,
				models.SlipDuplicate,
			}},
			"updated_at":      bson.M{"$lt": before},
			"slip_image_data": bson.M{"$exists": true},
		},
		bson.M{"$unset": bson.M{"slip_image_data": "", "slip_image_mime": ""}},
	)
	if err != nil {
		return 0, err
	}
	return res.ModifiedCount, nil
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
				models.SlipPartialCredit,
			}},
		},
		bson.M{"$set": set})
	if err != nil {
		return false, err
	}
	return res.MatchedCount > 0, nil
}
