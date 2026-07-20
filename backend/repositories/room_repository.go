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

type RoomRepository struct {
	coll *mongo.Collection
}

func NewRoomRepository(db *mongo.Database) *RoomRepository {
	return &RoomRepository{coll: db.Collection("rooms")}
}

// EnsureIndexes creates indexes for lookup and tenant isolation.
// - (apartment_id, number) unique so two rooms can't share a number.
// - (owner_id, apartment_id, number) for fast owner-scoped listing.
// - (apartment_id, tenant_name) for counting vacancies.
func (r *RoomRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{
				{Key: "apartment_id", Value: 1},
				{Key: "number", Value: 1},
			},
			Options: options.Index().SetUnique(true).SetName("uniq_apartment_number"),
		},
		{
			Keys: bson.D{
				{Key: "owner_id", Value: 1},
				{Key: "apartment_id", Value: 1},
				{Key: "number", Value: 1},
			},
			Options: options.Index().SetName("owner_apartment_number"),
		},
		{
			Keys: bson.D{
				{Key: "apartment_id", Value: 1},
				{Key: "tenant_name", Value: 1},
			},
			Options: options.Index().SetName("apartment_tenant"),
		},
	})
	return err
}

// ListByApartment returns rooms owned by ownerID in the given apartment,
// sorted by number.
func (r *RoomRepository) ListByApartment(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
) ([]models.Room, error) {
	// Mongo can only sort these strings lexically, which puts A10 before A2.
	// Fetch in a stable order and re-sort naturally below — every room list in
	// the app (this page, dropdowns, bill generation, LINE messages) reads
	// through here, so fixing the order once fixes all of them.
	opts := options.Find().SetSort(bson.D{{Key: "number", Value: 1}})
	cur, err := r.coll.Find(ctx, bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
	}, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	out := make([]models.Room, 0)
	for cur.Next(ctx) {
		var rm models.Room
		if err := cur.Decode(&rm); err != nil {
			return nil, err
		}
		out = append(out, rm)
	}
	if err := cur.Err(); err != nil {
		return nil, err
	}
	// Natural order: A1, A2 … A10 rather than A1, A10, A2. Done in Go because
	// Mongo has no natural string collation; room counts per apartment are
	// small (tens), so the cost is negligible.
	sort.SliceStable(out, func(i, j int) bool {
		return textutil.NaturalLess(out[i].Number, out[j].Number)
	})
	return out, nil
}

// RoomCounts is the live occupancy for one apartment.
type RoomCounts struct{ Total, Vacant int }

// CountsByApartments returns live total/vacant counts for many apartments in a
// SINGLE aggregation, keyed by apartment id.
//
// Occupancy is derived data: the rooms collection is the only thing that knows
// it. The apartment document also carries denormalized total_rooms /
// available_rooms counters, but they drift the moment ANY code path changes a
// room's tenant without resyncing — completing a move-in did exactly that, and
// an apartment with every room occupied reported "0/50 (0%)". Serving the count
// live removes that whole failure mode: there is no counter left to go stale.
//
// "Vacant" matches CountVacantByApartment exactly (tenant_name empty or absent)
// so every occupancy number in the app agrees.
func (r *RoomRepository) CountsByApartments(
	ctx context.Context,
	apartmentIDs []bson.ObjectID,
) (map[bson.ObjectID]RoomCounts, error) {
	out := make(map[bson.ObjectID]RoomCounts, len(apartmentIDs))
	if len(apartmentIDs) == 0 {
		return out, nil
	}
	cur, err := r.coll.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"apartment_id": bson.M{"$in": apartmentIDs}}}},
		{{Key: "$group", Value: bson.M{
			"_id":   "$apartment_id",
			"total": bson.M{"$sum": 1},
			"vacant": bson.M{"$sum": bson.M{"$cond": bson.A{
				bson.M{"$in": bson.A{
					bson.M{"$ifNull": bson.A{"$tenant_name", ""}},
					bson.A{"", nil},
				}},
				1, 0,
			}}},
		}}},
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	for cur.Next(ctx) {
		var row struct {
			ID     bson.ObjectID `bson:"_id"`
			Total  int           `bson:"total"`
			Vacant int           `bson:"vacant"`
		}
		if err := cur.Decode(&row); err != nil {
			return nil, err
		}
		out[row.ID] = RoomCounts{Total: row.Total, Vacant: row.Vacant}
	}
	return out, cur.Err()
}

// GetByIDUnscoped fetches a room by _id without owner-scoping. Used
// by controllers that operate on /rooms/{id} (no apartmentID in path):
// they need to read the room first to learn its apartment_id, then run
// the authz chokepoint against that. Never call directly from a
// handler without an authz check downstream.
func (r *RoomRepository) GetByIDUnscoped(ctx context.Context, id bson.ObjectID) (*models.Room, error) {
	var rm models.Room
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&rm)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &rm, nil
}

func (r *RoomRepository) GetOwned(
	ctx context.Context,
	ownerID, id bson.ObjectID,
) (*models.Room, error) {
	var rm models.Room
	err := r.coll.FindOne(ctx, bson.M{"_id": id, "owner_id": ownerID}).Decode(&rm)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &rm, nil
}

func (r *RoomRepository) Create(ctx context.Context, rm *models.Room) error {
	now := time.Now().UTC()
	rm.CreatedAt = now
	rm.UpdatedAt = now
	res, err := r.coll.InsertOne(ctx, rm)
	if err != nil {
		return err
	}
	if oid, ok := res.InsertedID.(bson.ObjectID); ok {
		rm.ID = oid
	}
	return nil
}

// BulkCreate inserts many rooms at once. It first checks which numbers
// already exist in the target apartment and skips them, returning the list
// of skipped numbers to the caller. Inserts are unordered so one failure
// doesn't abort the rest.
func (r *RoomRepository) BulkCreate(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
	rooms []models.Room,
) (inserted int, duplicates []string, err error) {
	if len(rooms) == 0 {
		return 0, nil, nil
	}

	numbers := make([]string, len(rooms))
	for i, rm := range rooms {
		numbers[i] = rm.Number
	}

	cur, err := r.coll.Find(ctx, bson.M{
		"apartment_id": apartmentID,
		"number":       bson.M{"$in": numbers},
	}, options.Find().SetProjection(bson.M{"number": 1}))
	if err != nil {
		return 0, nil, err
	}
	existing := make(map[string]bool)
	for cur.Next(ctx) {
		var tmp struct {
			Number string `bson:"number"`
		}
		if e := cur.Decode(&tmp); e == nil {
			existing[tmp.Number] = true
		}
	}
	_ = cur.Close(ctx)

	now := time.Now().UTC()
	docs := make([]any, 0, len(rooms))
	for i := range rooms {
		if existing[rooms[i].Number] {
			duplicates = append(duplicates, rooms[i].Number)
			continue
		}
		rooms[i].OwnerID = ownerID
		rooms[i].ApartmentID = apartmentID
		rooms[i].CreatedAt = now
		rooms[i].UpdatedAt = now
		docs = append(docs, rooms[i])
	}

	if len(docs) == 0 {
		return 0, duplicates, nil
	}

	res, err := r.coll.InsertMany(ctx, docs, options.InsertMany().SetOrdered(false))
	if err != nil {
		// Treat pure-duplicate race as soft failure, propagate other errors.
		if !mongo.IsDuplicateKeyError(err) {
			return 0, duplicates, err
		}
	}
	if res == nil {
		return 0, duplicates, nil
	}
	return len(res.InsertedIDs), duplicates, nil
}

// UpdateOwned patches a room only if owned by ownerID.
func (r *RoomRepository) UpdateOwned(
	ctx context.Context,
	ownerID, id bson.ObjectID,
	set bson.M,
	unset bson.M,
) (*models.Room, error) {
	if len(set) == 0 && len(unset) == 0 {
		return r.GetOwned(ctx, ownerID, id)
	}
	set["updated_at"] = time.Now().UTC()

	update := bson.M{"$set": set}
	if len(unset) > 0 {
		update["$unset"] = unset
	}

	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var updated models.Room
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{"_id": id, "owner_id": ownerID},
		update, opts,
	).Decode(&updated)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

func (r *RoomRepository) DeleteOwned(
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

// DeleteByApartment deletes every room belonging to the given apartment,
// scoped to ownerID for safety. Used by cascade-delete when an apartment
// itself is removed.
func (r *RoomRepository) DeleteByApartment(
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

// CountByApartment returns the total rooms in an apartment.
func (r *RoomRepository) CountByApartment(
	ctx context.Context,
	apartmentID bson.ObjectID,
) (int64, error) {
	return r.coll.CountDocuments(ctx, bson.M{"apartment_id": apartmentID})
}

// CountVacantByApartment returns rooms with no tenant.
func (r *RoomRepository) CountVacantByApartment(
	ctx context.Context,
	apartmentID bson.ObjectID,
) (int64, error) {
	return r.coll.CountDocuments(ctx, bson.M{
		"apartment_id": apartmentID,
		"$or": bson.A{
			bson.M{"tenant_name": ""},
			bson.M{"tenant_name": bson.M{"$exists": false}},
		},
	})
}
