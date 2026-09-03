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

type ReservationRepository struct {
	coll *mongo.Collection
	// Assets hydrates the deduped logo on read (see BillRepository.Assets).
	Assets *BillAssetRepository
}

func NewReservationRepository(db *mongo.Database) *ReservationRepository {
	return &ReservationRepository{coll: db.Collection("reservations")}
}

func (r *ReservationRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{
				{Key: "owner_id", Value: 1},
				{Key: "apartment_id", Value: 1},
				{Key: "status", Value: 1},
				{Key: "created_at", Value: -1},
			},
			Options: options.Index().SetName("owner_apt_status"),
		},
		{
			Keys: bson.D{
				{Key: "owner_id", Value: 1},
				{Key: "room_id", Value: 1},
				{Key: "status", Value: 1},
			},
			Options: options.Index().SetName("owner_room_status"),
		},
	})
	return err
}

func (r *ReservationRepository) Create(ctx context.Context, res *models.Reservation) error {
	now := time.Now().UTC()
	res.CreatedAt = now
	res.UpdatedAt = now
	out, err := r.coll.InsertOne(ctx, res)
	if err != nil {
		return err
	}
	if oid, ok := out.InsertedID.(bson.ObjectID); ok {
		res.ID = oid
	}
	return nil
}

// hydrate fills the deduped logo into a reservation's snapshot (no-op for old
// inline rows or when Assets is unset). Called by every read path.
func (r *ReservationRepository) hydrate(ctx context.Context, res *models.Reservation) {
	hydrateLogo(ctx, r.Assets, res.TemplateSnapshot.LogoAssetID, &res.TemplateSnapshot.LogoDataURL)
}

func (r *ReservationRepository) GetByID(
	ctx context.Context,
	ownerID, id bson.ObjectID,
) (*models.Reservation, error) {
	var res models.Reservation
	err := r.coll.FindOne(ctx, bson.M{"_id": id, "owner_id": ownerID}).Decode(&res)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.hydrate(ctx, &res)
	return &res, nil
}

// GetByIDUnscoped fetches a reservation by _id without owner-scoping.
// Used by controllers that operate on /reservations/{id} (no apartmentID
// in path): they need to read the reservation first to learn its
// apartment_id, then run the authz chokepoint against that. Never call
// directly from a handler without an authz check downstream.
func (r *ReservationRepository) GetByIDUnscoped(
	ctx context.Context, id bson.ObjectID,
) (*models.Reservation, error) {
	var res models.Reservation
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&res)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.hydrate(ctx, &res)
	return &res, nil
}

// GetActiveByRoom returns the most recent pending reservation for a room, if any.
// Returns (nil, nil) when no active reservation exists.
func (r *ReservationRepository) GetActiveByRoom(
	ctx context.Context,
	ownerID, roomID bson.ObjectID,
) (*models.Reservation, error) {
	opts := options.FindOne().SetSort(bson.D{{Key: "created_at", Value: -1}})
	var res models.Reservation
	err := r.coll.FindOne(ctx, bson.M{
		"owner_id": ownerID,
		"room_id":  roomID,
		"status":   models.ReservationStatusPending,
	}, opts).Decode(&res)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.hydrate(ctx, &res)
	return &res, nil
}

// ListActiveByApartment returns all pending reservations for an apartment —
// used by the rooms list to mark "reserved" rooms.
func (r *ReservationRepository) ListActiveByApartment(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
) ([]models.Reservation, error) {
	cur, err := r.coll.Find(ctx, bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
		"status":       models.ReservationStatusPending,
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	out := make([]models.Reservation, 0)
	for cur.Next(ctx) {
		var res models.Reservation
		if err := cur.Decode(&res); err != nil {
			return nil, err
		}
		r.hydrate(ctx, &res)
		out = append(out, res)
	}
	return out, cur.Err()
}

func (r *ReservationRepository) ListByApartment(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
) ([]models.Reservation, error) {
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}})
	cur, err := r.coll.Find(ctx, bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
	}, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	out := make([]models.Reservation, 0)
	for cur.Next(ctx) {
		var res models.Reservation
		if err := cur.Decode(&res); err != nil {
			return nil, err
		}
		r.hydrate(ctx, &res)
		out = append(out, res)
	}
	if err := cur.Err(); err != nil {
		return nil, err
	}
	// Rooms in natural order (A2 before A10), newest reservation first within
	// a room — same fix as bill_repository.ListByApartment, since Mongo can
	// only sort room_number strings lexically.
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].RoomNumber != out[j].RoomNumber {
			return textutil.NaturalLess(out[i].RoomNumber, out[j].RoomNumber)
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

func (r *ReservationRepository) UpdateStatus(
	ctx context.Context,
	ownerID, id bson.ObjectID,
	status models.ReservationStatus,
) (*models.Reservation, error) {
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var updated models.Reservation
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

func (r *ReservationRepository) SetFinanceEntryID(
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

// SetMoveInBillID links the reservation to the move-in bill that consumed it
// and flips its status to "converted" in a single update.
func (r *ReservationRepository) SetMoveInBillID(
	ctx context.Context,
	id, moveInBillID bson.ObjectID,
) error {
	_, err := r.coll.UpdateByID(ctx, id, bson.M{
		"$set": bson.M{
			"move_in_bill_id": moveInBillID,
			"status":          models.ReservationStatusConverted,
			"updated_at":      time.Now().UTC(),
		},
	})
	return err
}

func (r *ReservationRepository) DeleteByApartment(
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
