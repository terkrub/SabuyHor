package repositories

import (
	"context"
	"errors"
	"sort"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"sabuyhor/backend/models"
	"sabuyhor/backend/textutil"
)

type MoveInBillRepository struct {
	coll *mongo.Collection
	// Assets hydrates the deduped logo on read (see BillRepository.Assets).
	Assets *BillAssetRepository
}

func NewMoveInBillRepository(db *mongo.Database) *MoveInBillRepository {
	return &MoveInBillRepository{coll: db.Collection("move_in_bills")}
}

func (r *MoveInBillRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{
				{Key: "owner_id", Value: 1},
				{Key: "apartment_id", Value: 1},
				{Key: "created_at", Value: -1},
			},
			Options: options.Index().SetName("owner_apt_created"),
		},
		{
			Keys: bson.D{
				{Key: "owner_id", Value: 1},
				{Key: "room_id", Value: 1},
			},
			Options: options.Index().SetName("owner_room"),
		},
	})
	return err
}

func (r *MoveInBillRepository) Create(ctx context.Context, b *models.MoveInBill) error {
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

// hydrate fills the deduped logo into a move-in bill's snapshot (no-op for old
// inline bills or when Assets is unset). Called by every read path.
func (r *MoveInBillRepository) hydrate(ctx context.Context, b *models.MoveInBill) {
	hydrateLogo(ctx, r.Assets, b.TemplateSnapshot.LogoAssetID, &b.TemplateSnapshot.LogoDataURL)
}

func (r *MoveInBillRepository) GetByID(
	ctx context.Context,
	ownerID, id bson.ObjectID,
) (*models.MoveInBill, error) {
	var b models.MoveInBill
	err := r.coll.FindOne(ctx, bson.M{"_id": id, "owner_id": ownerID}).Decode(&b)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.hydrate(ctx, &b)
	return &b, nil
}

// GetByIDPublic fetches without the owner-scope check. ONLY for the
// public bill-share route which guards access via signed token.
func (r *MoveInBillRepository) GetByIDPublic(
	ctx context.Context,
	id bson.ObjectID,
) (*models.MoveInBill, error) {
	var b models.MoveInBill
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&b)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.hydrate(ctx, &b)
	return &b, nil
}

// GetByIDUnscoped fetches a move-in bill by _id without owner-scoping.
// Used by controllers that operate on /move-in-bills/{id} (no apartment
// in path): they need to read the bill first to learn its apartment_id,
// then run the authz chokepoint against that. Never call directly from
// a handler without an authz check downstream.
func (r *MoveInBillRepository) GetByIDUnscoped(
	ctx context.Context,
	id bson.ObjectID,
) (*models.MoveInBill, error) {
	var b models.MoveInBill
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&b)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.hydrate(ctx, &b)
	return &b, nil
}

func (r *MoveInBillRepository) ListByApartment(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
) ([]models.MoveInBill, error) {
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}})
	cur, err := r.coll.Find(ctx, bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
	}, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	out := make([]models.MoveInBill, 0)
	for cur.Next(ctx) {
		var b models.MoveInBill
		if err := cur.Decode(&b); err != nil {
			return nil, err
		}
		r.hydrate(ctx, &b)
		out = append(out, b)
	}
	if err := cur.Err(); err != nil {
		return nil, err
	}
	// Rooms in natural order (A2 before A10), newest bill first within a
	// room — same fix as bill_repository.ListByApartment, since Mongo can
	// only sort room_number strings lexically.
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].RoomNumber != out[j].RoomNumber {
			return textutil.NaturalLess(out[i].RoomNumber, out[j].RoomNumber)
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

func (r *MoveInBillRepository) UpdateStatus(
	ctx context.Context,
	ownerID, id bson.ObjectID,
	status models.BillStatus,
) (*models.MoveInBill, error) {
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var updated models.MoveInBill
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
	r.hydrate(ctx, &updated)
	return &updated, nil
}

func (r *MoveInBillRepository) SetFinanceEntryID(
	ctx context.Context,
	id, financeEntryID bson.ObjectID,
) error {
	_, err := r.coll.UpdateByID(ctx, id, bson.M{
		"$set": bson.M{
			"finance_entry_id": financeEntryID,
			"updated_at":       time.Now().UTC(),
		},
	})
	return err
}

func (r *MoveInBillRepository) DeleteByApartment(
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
