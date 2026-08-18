package repositories

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"sabuyhor/backend/models"
)

type BillDraftRepository struct {
	coll *mongo.Collection
}

func NewBillDraftRepository(db *mongo.Database) *BillDraftRepository {
	return &BillDraftRepository{coll: db.Collection("bill_drafts")}
}

func (r *BillDraftRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{
				{Key: "owner_id", Value: 1},
				{Key: "apartment_id", Value: 1},
				{Key: "room_id", Value: 1},
				{Key: "year", Value: -1},
				{Key: "month", Value: -1},
			},
			Options: options.Index().SetName("owner_apt_room_period_draft").SetUnique(true),
		},
		{
			// Drafts are working state, not records: expire 120 days after
			// the last touch so abandoned months don't accumulate forever.
			Keys:    bson.D{{Key: "updated_at", Value: 1}},
			Options: options.Index().SetName("draft_ttl").SetExpireAfterSeconds(120 * 24 * 3600),
		},
	})
	return err
}

// Upsert writes the draft for (owner, apartment, room, period). An empty
// draft (no rent override, no fees) DELETES the row instead — "nothing
// typed" must not shadow a later device's view with an empty override.
func (r *BillDraftRepository) Upsert(ctx context.Context, d *models.BillDraft) error {
	filter := bson.M{
		"owner_id": d.OwnerID, "apartment_id": d.ApartmentID, "room_id": d.RoomID,
		"year": d.Year, "month": d.Month,
	}
	if d.RentOverride == nil && len(d.CustomFees) == 0 {
		_, err := r.coll.DeleteOne(ctx, filter)
		return err
	}
	set := bson.M{"custom_fees": d.CustomFees, "updated_at": time.Now().UTC()}
	unset := bson.M{}
	if d.RentOverride != nil {
		set["rent_override"] = *d.RentOverride
	} else {
		unset["rent_override"] = ""
	}
	update := bson.M{"$set": set}
	if len(unset) > 0 {
		update["$unset"] = unset
	}
	_, err := r.coll.UpdateOne(ctx, filter, update, options.UpdateOne().SetUpsert(true))
	return err
}

// ListByPeriod returns every draft for the apartment in one period.
func (r *BillDraftRepository) ListByPeriod(
	ctx context.Context, ownerID, apartmentID bson.ObjectID, year, month int,
) ([]models.BillDraft, error) {
	cur, err := r.coll.Find(ctx, bson.M{
		"owner_id": ownerID, "apartment_id": apartmentID, "year": year, "month": month,
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	out := make([]models.BillDraft, 0)
	for cur.Next(ctx) {
		var d models.BillDraft
		if err := cur.Decode(&d); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, cur.Err()
}

// DeleteForRoomPeriod removes the draft once its bill exists (the bill is
// now the record; the draft would otherwise re-prefill stale fees onto a
// regenerate that the owner meant to start clean).
func (r *BillDraftRepository) DeleteForRoomPeriod(
	ctx context.Context, ownerID, apartmentID, roomID bson.ObjectID, year, month int,
) error {
	_, err := r.coll.DeleteOne(ctx, bson.M{
		"owner_id": ownerID, "apartment_id": apartmentID, "room_id": roomID, "year": year, "month": month,
	})
	return err
}

// DeleteByApartment — cascade on apartment delete.
func (r *BillDraftRepository) DeleteByApartment(ctx context.Context, ownerID, apartmentID bson.ObjectID) (int64, error) {
	res, err := r.coll.DeleteMany(ctx, bson.M{"owner_id": ownerID, "apartment_id": apartmentID})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}
