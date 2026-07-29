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

// MoveOutDraftRepository stores the auto-saved move-out modal state — one
// document per (owner, room), TTL-expired 14 days after the last save.
type MoveOutDraftRepository struct {
	coll *mongo.Collection
}

func NewMoveOutDraftRepository(db *mongo.Database) *MoveOutDraftRepository {
	return &MoveOutDraftRepository{coll: db.Collection("move_out_drafts")}
}

func (r *MoveOutDraftRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{
				{Key: "owner_id", Value: 1},
				{Key: "room_id", Value: 1},
			},
			Options: options.Index().SetName("uniq_owner_room").SetUnique(true),
		},
		{
			// Abandoned drafts self-clean; every save bumps updated_at.
			Keys:    bson.D{{Key: "updated_at", Value: 1}},
			Options: options.Index().SetName("ttl_updated").SetExpireAfterSeconds(14 * 24 * 3600),
		},
	})
	return err
}

// Upsert replaces the room's draft with the given state (insert on first save).
func (r *MoveOutDraftRepository) Upsert(ctx context.Context, d *models.MoveOutDraft) error {
	now := time.Now().UTC()
	d.UpdatedAt = now
	_, err := r.coll.UpdateOne(ctx,
		bson.M{"owner_id": d.OwnerID, "room_id": d.RoomID},
		bson.M{
			"$set": bson.M{
				"apartment_id":  d.ApartmentID,
				"move_out_date": d.MoveOutDate,
				"deposit":       d.Deposit,
				"key_count":     d.KeyCount,
				"key_fee":       d.KeyFee,
				"meter_lines":   d.MeterLines,
				"deductions":    d.Deductions,
				"extra_refunds": d.ExtraRefunds,
				"note":          d.Note,
				"updated_at":    now,
			},
			"$setOnInsert": bson.M{"created_at": now},
		},
		options.UpdateOne().SetUpsert(true),
	)
	return err
}

// GetByRoom returns the room's draft, or (nil, nil) when there is none.
func (r *MoveOutDraftRepository) GetByRoom(
	ctx context.Context,
	ownerID, roomID bson.ObjectID,
) (*models.MoveOutDraft, error) {
	var d models.MoveOutDraft
	err := r.coll.FindOne(ctx, bson.M{"owner_id": ownerID, "room_id": roomID}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// DeleteByRoom removes the room's draft (after the real bill is created, or
// when the owner explicitly starts over).
func (r *MoveOutDraftRepository) DeleteByRoom(
	ctx context.Context,
	ownerID, roomID bson.ObjectID,
) error {
	_, err := r.coll.DeleteMany(ctx, bson.M{"owner_id": ownerID, "room_id": roomID})
	return err
}

// DeleteByApartment removes every draft for an apartment (cascade delete).
func (r *MoveOutDraftRepository) DeleteByApartment(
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
