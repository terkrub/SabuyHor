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

type CreditTransactionRepository struct {
	coll *mongo.Collection
}

func NewCreditTransactionRepository(db *mongo.Database) *CreditTransactionRepository {
	return &CreditTransactionRepository{coll: db.Collection("credit_transactions")}
}

func (r *CreditTransactionRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "created_at", Value: -1}}, Options: options.Index().SetName("user_created")},
		// Idempotency guard: a given (user, ref) can have at most one CHARGE
		// row. Makes bill-creation charges safe against double-submits and
		// void→recreate (the ref survives even after the bill is voided).
		// Partial filter keeps topup/refund/bonus rows (and any ref-less
		// charge) out of the constraint so they're never blocked.
		{
			Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "ref", Value: 1}},
			Options: options.Index().
				SetName("uniq_user_charge_ref").
				SetUnique(true).
				SetPartialFilterExpression(bson.M{
					"type": string(models.CreditTxTypeCharge),
					"ref":  bson.M{"$exists": true},
				}),
		},
		// GLOBAL single-use guard for top-up slips: a given payment slip
		// (ref = "topup:<transRef>") can credit at most ONE account, ever —
		// the index is on ref alone (not user-scoped) so the same slip can't
		// be replayed across accounts.
		{
			Keys: bson.D{{Key: "ref", Value: 1}},
			Options: options.Index().
				SetName("uniq_topup_ref").
				SetUnique(true).
				SetPartialFilterExpression(bson.M{
					"type": string(models.CreditTxTypeTopup),
					"ref":  bson.M{"$exists": true},
				}),
		},
	})
	return err
}

// HasTopupRef reports whether a top-up slip (ref) has ALREADY been redeemed by
// anyone. Global on purpose — one bank transaction credits exactly one account.
func (r *CreditTransactionRepository) HasTopupRef(ctx context.Context, ref string) (bool, error) {
	if ref == "" {
		return false, nil
	}
	err := r.coll.FindOne(ctx, bson.M{
		"type": models.CreditTxTypeTopup,
		"ref":  ref,
	}).Err()
	if err == nil {
		return true, nil
	}
	if errors.Is(err, mongo.ErrNoDocuments) {
		return false, nil
	}
	return false, err
}

// HasCharge reports whether this owner has already been charged for the given
// ref (e.g. a specific room-month bill). Used to keep regenerate / void→recreate
// free without attempting a deduct-then-refund.
func (r *CreditTransactionRepository) HasCharge(
	ctx context.Context,
	userID bson.ObjectID,
	ref string,
) (bool, error) {
	if ref == "" {
		return false, nil
	}
	err := r.coll.FindOne(ctx, bson.M{
		"user_id": userID,
		"type":    models.CreditTxTypeCharge,
		"ref":     ref,
	}).Err()
	if err == nil {
		return true, nil
	}
	if errors.Is(err, mongo.ErrNoDocuments) {
		return false, nil
	}
	return false, err
}

// DeleteCharge removes the charge row for (user, ref). Called to unwind a
// charge when the bill insert that the charge was paying for fails — keeps
// "a charge row exists ⟺ this room-month is paid for" true so a retry charges
// correctly.
func (r *CreditTransactionRepository) DeleteCharge(
	ctx context.Context,
	userID bson.ObjectID,
	ref string,
) error {
	if ref == "" {
		return nil
	}
	_, err := r.coll.DeleteOne(ctx, bson.M{
		"user_id": userID,
		"type":    models.CreditTxTypeCharge,
		"ref":     ref,
	})
	return err
}

func (r *CreditTransactionRepository) Record(ctx context.Context, tx *models.CreditTransaction) error {
	if tx.CreatedAt.IsZero() {
		tx.CreatedAt = time.Now().UTC()
	}
	res, err := r.coll.InsertOne(ctx, tx)
	if err != nil {
		return err
	}
	if oid, ok := res.InsertedID.(bson.ObjectID); ok {
		tx.ID = oid
	}
	return nil
}

func (r *CreditTransactionRepository) ListByUser(
	ctx context.Context,
	userID bson.ObjectID,
	limit int64,
) ([]models.CreditTransaction, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	opts := options.Find().
		SetSort(bson.D{{Key: "created_at", Value: -1}}).
		SetLimit(limit)
	cur, err := r.coll.Find(ctx, bson.M{"user_id": userID}, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	out := make([]models.CreditTransaction, 0)
	for cur.Next(ctx) {
		var tx models.CreditTransaction
		if err := cur.Decode(&tx); err != nil {
			return nil, err
		}
		out = append(out, tx)
	}
	return out, cur.Err()
}
