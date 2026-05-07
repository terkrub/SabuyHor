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

type BillRepository struct {
	coll *mongo.Collection
}

func NewBillRepository(db *mongo.Database) *BillRepository {
	return &BillRepository{coll: db.Collection("bills")}
}

// EnsureIndexes creates indexes for common access patterns.
func (r *BillRepository) EnsureIndexes(ctx context.Context) error {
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
				{Key: "room_id", Value: 1},
				{Key: "year", Value: -1},
				{Key: "month", Value: -1},
			},
			Options: options.Index().SetName("owner_room_period"),
		},
	})
	return err
}

func (r *BillRepository) Create(ctx context.Context, b *models.Bill) error {
	now := time.Now().UTC()
	b.CreatedAt = now
	b.UpdatedAt = now
	res, err := r.coll.InsertOne(ctx, b)
	if err != nil {
		return err
	}
	if oid, ok := res.InsertedID.(bson.ObjectID); ok {
		b.ID = oid
	}
	return nil
}

func (r *BillRepository) GetByID(
	ctx context.Context,
	ownerID, id bson.ObjectID,
) (*models.Bill, error) {
	var b models.Bill
	err := r.coll.FindOne(ctx, bson.M{"_id": id, "owner_id": ownerID}).Decode(&b)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// GetByIDPublic fetches a bill without the owner-scope check. ONLY use this
// when the caller has otherwise proven authority — the public bill-share
// route guards access via an HMAC-signed token tied to this bill ID.
func (r *BillRepository) GetByIDPublic(
	ctx context.Context,
	id bson.ObjectID,
) (*models.Bill, error) {
	var b models.Bill
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&b)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// ListByApartment returns bills for an apartment, optionally filtered by
// year and month.
func (r *BillRepository) ListByApartment(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
	year, month int,
) ([]models.Bill, error) {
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
		{Key: "room_number", Value: 1},
	})
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	out := make([]models.Bill, 0)
	for cur.Next(ctx) {
		var b models.Bill
		if err := cur.Decode(&b); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, cur.Err()
}

// ListByRoom returns the most recent bills for a single room, optionally
// filtered by status. Used by the LINE AI assistant when a tenant asks
// "ดูบิลของฉัน". `limit` capped at 24 to keep the AI prompt small.
func (r *BillRepository) ListByRoom(
	ctx context.Context,
	ownerID, roomID bson.ObjectID,
	statusFilter string,
	limit int,
) ([]models.Bill, error) {
	if limit <= 0 || limit > 24 {
		limit = 6
	}
	filter := bson.M{
		"owner_id": ownerID,
		"room_id":  roomID,
	}
	switch statusFilter {
	case "pending":
		filter["status"] = models.BillStatusPending
	case "paid":
		filter["status"] = models.BillStatusPaid
	default:
		// "all" or unknown — exclude void since they're not actionable.
		filter["status"] = bson.M{"$ne": models.BillStatusVoid}
	}
	opts := options.Find().
		SetSort(bson.D{{Key: "year", Value: -1}, {Key: "month", Value: -1}}).
		SetLimit(int64(limit))
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	out := make([]models.Bill, 0)
	for cur.Next(ctx) {
		var b models.Bill
		if err := cur.Decode(&b); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, cur.Err()
}

// GetByRoomAndMonth finds an existing non-void bill for the same room in the
// same period. Returns nil (not ErrNotFound) when nothing matches so the caller
// can distinguish "no bill yet" from a real error.
func (r *BillRepository) GetByRoomAndMonth(
	ctx context.Context,
	ownerID, roomID bson.ObjectID,
	year, month int,
) (*models.Bill, error) {
	filter := bson.M{
		"owner_id": ownerID,
		"room_id":  roomID,
		"year":     year,
		"month":    month,
		"status":   bson.M{"$ne": models.BillStatusVoid},
	}
	var b models.Bill
	err := r.coll.FindOne(ctx, filter).Decode(&b)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil // no existing bill — not an error
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// UpdateStatus sets the bill's status and updated_at timestamp.
func (r *BillRepository) UpdateStatus(
	ctx context.Context,
	ownerID, id bson.ObjectID,
	status models.BillStatus,
) (*models.Bill, error) {
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var updated models.Bill
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{"_id": id, "owner_id": ownerID},
		bson.M{"$set": bson.M{
			"status":     status,
			"updated_at": time.Now().UTC(),
		}},
		opts,
	).Decode(&updated)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// SetFinanceEntryID links a bill to its corresponding finance entry after
// the entry has been created.
func (r *BillRepository) SetFinanceEntryID(
	ctx context.Context,
	billID, financeEntryID bson.ObjectID,
) error {
	_, err := r.coll.UpdateByID(ctx, billID, bson.M{
		"$set": bson.M{
			"finance_entry_id": financeEntryID,
			"updated_at":       time.Now().UTC(),
		},
	})
	return err
}
