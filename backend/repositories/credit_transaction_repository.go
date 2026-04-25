package repositories

import (
	"context"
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
