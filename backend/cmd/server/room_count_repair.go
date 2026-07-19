package main

import (
	"context"
	"log"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

const roomCountRepairMarker = "apartment_room_counts_repair_v1"

// repairApartmentRoomCounts recomputes each apartment's denormalized
// total_rooms / available_rooms from the rooms collection, ONCE.
//
// The drift: completing a move-in stamps a tenant onto a room (vacant →
// occupied) but did not resync the apartment's counters — only room CRUD did.
// So an apartment whose rooms were all filled through move-ins kept reporting
// every room as available, and its card read "0/63 (0%)" while the rooms page
// correctly showed 63/63 occupied. The write gap is fixed in
// move_in_bill_controller; this repairs apartments that already drifted.
//
// CRITICAL GUARD — only apartments that actually HAVE room records are touched.
// total_rooms is also a plain number an owner can type into the apartment form
// before creating any room documents; recomputing those would silently reset it
// to 0 and destroy what they entered. An apartment with zero room records has
// nothing authoritative to recompute FROM, so it is left alone.
//
// One-shot for the same reason as the finance repair: available_rooms is
// editable in the apartment form, so an unconditional every-boot recompute
// would quietly revert an owner's manual correction, forever.
func repairApartmentRoomCounts(ctx context.Context, db *mongo.Database) (int, error) {
	migrations := db.Collection("migrations")

	// Claim the run atomically; duplicate key = a previous boot already did it.
	_, err := migrations.InsertOne(ctx, bson.M{
		"_id":    roomCountRepairMarker,
		"ran_at": time.Now().UTC(),
		"note":   "one-shot: recompute apartment room counters from the rooms collection",
	})
	if err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return 0, nil
		}
		return 0, err
	}

	n, rerr := applyRoomCountRepair(ctx, db)
	if rerr != nil {
		if _, derr := migrations.DeleteOne(ctx, bson.M{"_id": roomCountRepairMarker}); derr != nil {
			log.Printf("warning: could not release room-count repair marker: %v", derr)
		}
		return 0, rerr
	}
	return n, nil
}

func applyRoomCountRepair(ctx context.Context, db *mongo.Database) (int, error) {
	// One pass over rooms: per apartment, how many total and how many vacant.
	// "Vacant" must match RoomRepository.CountVacantByApartment exactly —
	// tenant_name empty or absent — or the repair would write a different
	// answer than the live sync and the two would fight.
	cur, err := db.Collection("rooms").Aggregate(ctx, mongo.Pipeline{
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
		return 0, err
	}
	defer func() { _ = cur.Close(ctx) }()

	fixed := 0
	for cur.Next(ctx) {
		var row struct {
			ID     bson.ObjectID `bson:"_id"`
			Total  int           `bson:"total"`
			Vacant int           `bson:"vacant"`
		}
		if derr := cur.Decode(&row); derr != nil {
			return fixed, derr
		}
		if row.ID.IsZero() || row.Total == 0 {
			continue // nothing authoritative to recompute from
		}
		// Only write when the stored values actually disagree, so the count
		// reports real repairs rather than rows that were already correct.
		res, uerr := db.Collection("apartments").UpdateOne(ctx,
			bson.M{"_id": row.ID, "$or": bson.A{
				bson.M{"total_rooms": bson.M{"$ne": row.Total}},
				bson.M{"available_rooms": bson.M{"$ne": row.Vacant}},
			}},
			bson.M{"$set": bson.M{
				"total_rooms":     row.Total,
				"available_rooms": row.Vacant,
				"updated_at":      time.Now().UTC(),
			}},
		)
		if uerr != nil {
			return fixed, uerr
		}
		if res.ModifiedCount > 0 {
			log.Printf("room-count repair: apartment=%s → total=%d available=%d",
				row.ID.Hex(), row.Total, row.Vacant)
			fixed++
		}
	}
	return fixed, cur.Err()
}
