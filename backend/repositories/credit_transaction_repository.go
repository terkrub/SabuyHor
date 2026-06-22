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

// ─── Admin dashboard aggregations ───────────────────────────────────────────

// SumSince returns the summed credits and baht for a transaction type at/after
// `since`. For charges (negative amounts) `credits` comes back negative — the
// caller decides the sign it wants.
func (r *CreditTransactionRepository) SumSince(ctx context.Context, txType models.CreditTxType, since time.Time) (credits int64, baht int64, err error) {
	cur, err := r.coll.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"type": txType, "created_at": bson.M{"$gte": since}}}},
		{{Key: "$group", Value: bson.M{"_id": nil,
			"credits": bson.M{"$sum": "$amount"},
			"baht":    bson.M{"$sum": "$baht"}}}},
	})
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = cur.Close(ctx) }()
	if cur.Next(ctx) {
		var row struct {
			Credits int64 `bson:"credits"`
			Baht    int64 `bson:"baht"`
		}
		if err := cur.Decode(&row); err != nil {
			return 0, 0, err
		}
		return row.Credits, row.Baht, cur.Err()
	}
	return 0, 0, cur.Err()
}

// MonthBucket is one (year, month) row of the dashboard trend chart.
type MonthBucket struct {
	Year      int   `json:"year"`
	Month     int   `json:"month"`
	ToppedUp  int64 `json:"toppedUp"` // credits added via topup
	Spent     int64 `json:"spent"`    // credits spent (positive)
	RevenueTH int64 `json:"revenue"`  // THB paid for topups
}

// MonthlyBuckets aggregates topup vs spend (and THB revenue) by calendar month
// at/after `since`. Uses UTC month boundaries (server tz). Caller fills any gap
// months. Drives the admin "top-up vs spend" chart.
func (r *CreditTransactionRepository) MonthlyBuckets(ctx context.Context, since time.Time) ([]MonthBucket, error) {
	cur, err := r.coll.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"created_at": bson.M{"$gte": since}}}},
		{{Key: "$group", Value: bson.M{
			"_id": bson.M{
				"y": bson.M{"$year": "$created_at"},
				"m": bson.M{"$month": "$created_at"},
				"t": "$type",
			},
			"credits": bson.M{"$sum": "$amount"},
			"baht":    bson.M{"$sum": "$baht"},
		}}},
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	type key struct{ y, m int }
	acc := map[key]*MonthBucket{}
	for cur.Next(ctx) {
		var row struct {
			ID struct {
				Y int                 `bson:"y"`
				M int                 `bson:"m"`
				T models.CreditTxType `bson:"t"`
			} `bson:"_id"`
			Credits int64 `bson:"credits"`
			Baht    int64 `bson:"baht"`
		}
		if err := cur.Decode(&row); err != nil {
			return nil, err
		}
		k := key{row.ID.Y, row.ID.M}
		b := acc[k]
		if b == nil {
			b = &MonthBucket{Year: row.ID.Y, Month: row.ID.M}
			acc[k] = b
		}
		switch row.ID.T {
		case models.CreditTxTypeTopup:
			b.ToppedUp += row.Credits
			b.RevenueTH += row.Baht
		case models.CreditTxTypeCharge:
			b.Spent += -row.Credits // charges are negative; report positive
		case models.CreditTxTypeBonus:
			b.ToppedUp += row.Credits
		}
	}
	out := make([]MonthBucket, 0, len(acc))
	for _, b := range acc {
		out = append(out, *b)
	}
	return out, cur.Err()
}

// ListRecent returns the newest transactions across ALL users, optionally
// filtered to one type (pass "" for any). Admin recent-activity feed.
func (r *CreditTransactionRepository) ListRecent(ctx context.Context, txType models.CreditTxType, limit int64) ([]models.CreditTransaction, error) {
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	filter := bson.M{}
	if txType != "" {
		filter["type"] = txType
	}
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}).SetLimit(limit)
	cur, err := r.coll.Find(ctx, filter, opts)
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
