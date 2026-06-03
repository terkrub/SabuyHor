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

type FinanceRepository struct {
	coll *mongo.Collection
}

func NewFinanceRepository(db *mongo.Database) *FinanceRepository {
	return &FinanceRepository{coll: db.Collection("finance_entries")}
}

// EnsureIndexes creates lookup indexes for the common access patterns:
// list by apartment + year/month (ledger view) and aggregate by owner + year
// (dashboard summary).
func (r *FinanceRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{
				{Key: "owner_id", Value: 1},
				{Key: "apartment_id", Value: 1},
				{Key: "year", Value: -1},
				{Key: "month", Value: -1},
			},
			Options: options.Index().SetName("owner_apt_period"),
		},
		{
			Keys: bson.D{
				{Key: "owner_id", Value: 1},
				{Key: "year", Value: -1},
			},
			Options: options.Index().SetName("owner_year"),
		},
	})
	return err
}

func (r *FinanceRepository) Create(ctx context.Context, e *models.FinanceEntry) error {
	now := time.Now().UTC()
	e.CreatedAt = now
	e.UpdatedAt = now
	res, err := r.coll.InsertOne(ctx, e)
	if err != nil {
		return err
	}
	if oid, ok := res.InsertedID.(bson.ObjectID); ok {
		e.ID = oid
	}
	return nil
}

// ListByApartment returns entries for a given apartment, newest first.
// If year > 0, filters by year; if month > 0 (1-12), further restricts.
func (r *FinanceRepository) ListByApartment(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
	year, month int,
) ([]models.FinanceEntry, error) {
	filter := bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
	}
	if year > 0 {
		filter["year"] = year
	}
	if month >= 1 && month <= 12 {
		filter["month"] = month
	}
	opts := options.Find().SetSort(bson.D{
		{Key: "year", Value: -1},
		{Key: "month", Value: -1},
		{Key: "occurred_at", Value: -1},
	})
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	out := make([]models.FinanceEntry, 0)
	for cur.Next(ctx) {
		var e models.FinanceEntry
		if err := cur.Decode(&e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, cur.Err()
}

func (r *FinanceRepository) GetOwned(
	ctx context.Context,
	ownerID, id bson.ObjectID,
) (*models.FinanceEntry, error) {
	var e models.FinanceEntry
	err := r.coll.FindOne(ctx, bson.M{"_id": id, "owner_id": ownerID}).Decode(&e)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// GetByIDUnscoped fetches a finance entry by _id without owner-scoping.
// Used by controllers that operate on /finance/{id} (no apartmentID in
// path): they need to read the entry first to learn its apartment_id,
// then run the authz chokepoint against that. Never call directly from
// a handler without an authz check downstream.
func (r *FinanceRepository) GetByIDUnscoped(
	ctx context.Context, id bson.ObjectID,
) (*models.FinanceEntry, error) {
	var e models.FinanceEntry
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&e)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

func (r *FinanceRepository) UpdateOwned(
	ctx context.Context,
	ownerID, id bson.ObjectID,
	set bson.M,
) (*models.FinanceEntry, error) {
	if len(set) == 0 {
		return r.GetOwned(ctx, ownerID, id)
	}
	set["updated_at"] = time.Now().UTC()
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var updated models.FinanceEntry
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{"_id": id, "owner_id": ownerID},
		bson.M{"$set": set}, opts,
	).Decode(&updated)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

func (r *FinanceRepository) DeleteOwned(
	ctx context.Context,
	ownerID, id bson.ObjectID,
) error {
	res, err := r.coll.DeleteOne(ctx, bson.M{"_id": id, "owner_id": ownerID})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteByApartment removes every ledger entry for an apartment.
// Used by cascade-delete when the apartment itself is removed.
func (r *FinanceRepository) DeleteByApartment(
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

// aggregationBucket is the shape returned by the aggregation pipeline; it
// mirrors the $group _id composite so we can re-assemble MonthlyFinanceBucket.
type aggregationBucket struct {
	ID struct {
		Type   models.FinanceEntryType   `bson:"type"`
		Status models.FinanceEntryStatus `bson:"status"`
		Month  int                       `bson:"month"`
	} `bson:"_id"`
	Total int64 `bson:"total"`
}

// YearlyBuckets returns a 12-element slice of MonthlyFinanceBucket (one per
// month) for the given year, scoped to ownerID. Optionally filter by apartment.
func (r *FinanceRepository) YearlyBuckets(
	ctx context.Context,
	ownerID bson.ObjectID,
	apartmentID *bson.ObjectID,
	year int,
) ([]models.MonthlyFinanceBucket, error) {
	match := bson.M{"owner_id": ownerID, "year": year}
	if apartmentID != nil {
		match["apartment_id"] = *apartmentID
	}

	pipeline := mongo.Pipeline{
		bson.D{{Key: "$match", Value: match}},
		bson.D{{Key: "$group", Value: bson.M{
			"_id": bson.M{
				"type":   "$type",
				"status": "$status",
				"month":  "$month",
			},
			"total": bson.M{"$sum": "$amount"},
		}}},
	}

	cur, err := r.coll.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	months := make([]models.MonthlyFinanceBucket, 12)
	for i := range months {
		months[i].Month = i + 1
	}

	for cur.Next(ctx) {
		var b aggregationBucket
		if err := cur.Decode(&b); err != nil {
			return nil, err
		}
		if b.ID.Month < 1 || b.ID.Month > 12 {
			continue
		}
		bucket := &months[b.ID.Month-1]
		switch b.ID.Type {
		case models.FinanceTypeIncome:
			if b.ID.Status == models.FinanceStatusPaid {
				bucket.Income += b.Total
			} else {
				bucket.Outstanding += b.Total
			}
		case models.FinanceTypeExpense:
			// Paid or pending expense both count — a scheduled bill still
			// represents a committed outflow.
			bucket.Expense += b.Total
		}
	}
	if err := cur.Err(); err != nil {
		return nil, err
	}

	// Derive net per bucket.
	for i := range months {
		months[i].Net = months[i].Income - months[i].Expense
	}
	return months, nil
}
