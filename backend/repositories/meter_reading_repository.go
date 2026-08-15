package repositories

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"sabuyhor/backend/models"
)

type MeterReadingRepository struct {
	coll *mongo.Collection
}

func NewMeterReadingRepository(db *mongo.Database) *MeterReadingRepository {
	return &MeterReadingRepository{coll: db.Collection("meter_readings")}
}

// EnsureIndexes creates a unique compound index that guarantees one reading
// per owner+apartment+room+item+year+month combination.
func (r *MeterReadingRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{
				{Key: "owner_id", Value: 1},
				{Key: "apartment_id", Value: 1},
				{Key: "room_id", Value: 1},
				{Key: "item_id", Value: 1},
				{Key: "year", Value: -1},
				{Key: "month", Value: -1},
			},
			Options: options.Index().
				SetName("owner_apt_room_item_period").
				SetUnique(true),
		},
	})
	return err
}

// UpsertBatch inserts or updates meter readings for all items in a single
// billing period. Called when a bill is created.
func (r *MeterReadingRepository) UpsertBatch(
	ctx context.Context,
	readings []models.MeterSnapshot,
) error {
	if len(readings) == 0 {
		return nil
	}
	now := time.Now().UTC()
	for _, rd := range readings {
		filter := bson.M{
			"owner_id":     rd.OwnerID,
			"apartment_id": rd.ApartmentID,
			"room_id":      rd.RoomID,
			"item_id":      rd.ItemID,
			"year":         rd.Year,
			"month":        rd.Month,
		}
		// Clamp stored usage at 0 — a meter swap/reset can make after <
		// before, and bills already charge 0 in that case; the persisted
		// consumption must agree with what was billed.
		usage := rd.After - rd.Before
		if usage < 0 {
			usage = 0
		}
		update := bson.M{
			"$set": bson.M{
				"before":     rd.Before,
				"after":      rd.After,
				"usage":      usage,
				"updated_at": now,
			},
			"$setOnInsert": bson.M{
				"created_at": now,
			},
		}
		opts := options.UpdateOne().SetUpsert(true)
		if _, err := r.coll.UpdateOne(ctx, filter, update, opts); err != nil {
			return err
		}
	}
	return nil
}

// GetPreviousReadings returns meter readings from the previous billing period
// for a specific room. The caller passes the *target* year/month and this
// function computes the previous month automatically.
//
// Example: target May 2026 → returns April 2026 readings.
// Example: target January 2026 → returns December 2025 readings.
func (r *MeterReadingRepository) GetPreviousReadings(
	ctx context.Context,
	ownerID, apartmentID, roomID bson.ObjectID,
	year, month int,
) ([]models.MeterSnapshot, error) {
	prevYear, prevMonth := previousPeriod(year, month)
	filter := bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
		"room_id":      roomID,
		"year":         prevYear,
		"month":        prevMonth,
	}
	cur, err := r.coll.Find(ctx, filter)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	out := make([]models.MeterSnapshot, 0)
	for cur.Next(ctx) {
		var s models.MeterSnapshot
		if err := cur.Decode(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, cur.Err()
}

// GetReadingsByPeriod returns meter readings for a specific billing period.
func (r *MeterReadingRepository) GetReadingsByPeriod(
	ctx context.Context,
	ownerID, apartmentID, roomID bson.ObjectID,
	year, month int,
) ([]models.MeterSnapshot, error) {
	filter := bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
		"room_id":      roomID,
		"year":         year,
		"month":        month,
	}
	cur, err := r.coll.Find(ctx, filter)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	out := make([]models.MeterSnapshot, 0)
	for cur.Next(ctx) {
		var s models.MeterSnapshot
		if err := cur.Decode(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, cur.Err()
}

// ListByRoom returns all meter readings for a room in a given year, useful
// for auditing the full history.
func (r *MeterReadingRepository) ListByRoom(
	ctx context.Context,
	ownerID, roomID bson.ObjectID,
	year int,
) ([]models.MeterSnapshot, error) {
	filter := bson.M{
		"owner_id": ownerID,
		"room_id":  roomID,
	}
	if year > 0 {
		filter["year"] = year
	}
	opts := options.Find().SetSort(bson.D{
		{Key: "year", Value: -1},
		{Key: "month", Value: -1},
		{Key: "item_id", Value: 1},
	})
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	out := make([]models.MeterSnapshot, 0)
	for cur.Next(ctx) {
		var s models.MeterSnapshot
		if err := cur.Decode(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, cur.Err()
}

func previousPeriod(year, month int) (int, int) {
	if month <= 1 {
		return year - 1, 12
	}
	return year, month - 1
}

// DeleteByApartment removes every meter reading for an apartment.
// Used by the apartment cascade-delete path.
func (r *MeterReadingRepository) DeleteByApartment(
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
