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

type RoomLineLinkCodeRepository struct {
	coll *mongo.Collection
}

func NewRoomLineLinkCodeRepository(db *mongo.Database) *RoomLineLinkCodeRepository {
	return &RoomLineLinkCodeRepository{coll: db.Collection("room_line_link_codes")}
}

func (r *RoomLineLinkCodeRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{
				{Key: "apartment_id", Value: 1},
				{Key: "code", Value: 1},
			},
			Options: options.Index().SetName("apartment_code_unique").SetUnique(true),
		},
		{
			Keys:    bson.D{{Key: "expires_at", Value: 1}},
			Options: options.Index().SetName("ttl").SetExpireAfterSeconds(0),
		},
	})
	return err
}

// Replace removes any existing code for the room and inserts a fresh one.
// Only one active code per room at a time so the displayed code matches what
// the tenant types.
func (r *RoomLineLinkCodeRepository) Replace(
	ctx context.Context,
	c *models.RoomLineLinkCode,
) error {
	now := time.Now().UTC()
	c.CreatedAt = now
	if _, err := r.coll.DeleteMany(ctx, bson.M{
		"apartment_id": c.ApartmentID,
		"room_id":      c.RoomID,
	}); err != nil {
		return err
	}
	_, err := r.coll.InsertOne(ctx, c)
	return err
}

// ReplaceOwnerCode rotates the apartment's single OWNER link code.
//
// Deliberately NOT reusing Replace: that deletes by (apartment_id, room_id),
// and an owner code has no room — room_id is `omitempty`, so the field is
// absent from the document and a zero-ObjectID filter would match nothing,
// silently leaving stale owner codes behind. Matching on kind is exact.
func (r *RoomLineLinkCodeRepository) ReplaceOwnerCode(
	ctx context.Context,
	c *models.RoomLineLinkCode,
) error {
	c.Kind = models.LinkCodeOwner
	c.CreatedAt = time.Now().UTC()
	if _, err := r.coll.DeleteMany(ctx, bson.M{
		"apartment_id": c.ApartmentID,
		"kind":         models.LinkCodeOwner,
	}); err != nil {
		return err
	}
	_, err := r.coll.InsertOne(ctx, c)
	return err
}

// GetActiveOwnerCode returns the apartment's current owner code, or (nil, nil).
func (r *RoomLineLinkCodeRepository) GetActiveOwnerCode(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
) (*models.RoomLineLinkCode, error) {
	var c models.RoomLineLinkCode
	err := r.coll.FindOne(ctx, bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
		"kind":         models.LinkCodeOwner,
	}).Decode(&c)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// Consume looks up + atomically deletes a code so it's single-use.
// Returns ErrNotFound if the code doesn't exist. We no longer filter
// by expires_at — codes are issued with a 100-year horizon and are
// considered "valid until owner-rotated or tenant-consumed".
func (r *RoomLineLinkCodeRepository) Consume(
	ctx context.Context,
	apartmentID bson.ObjectID,
	code string,
) (*models.RoomLineLinkCode, error) {
	var found models.RoomLineLinkCode
	err := r.coll.FindOneAndDelete(ctx, bson.M{
		"apartment_id": apartmentID,
		"code":         code,
	}).Decode(&found)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &found, nil
}

// GetActiveByRoom returns the current code for a room (for displaying
// it back to the owner) or (nil, nil) if none. No expires_at filter —
// see comment on Consume above.
func (r *RoomLineLinkCodeRepository) GetActiveByRoom(
	ctx context.Context,
	ownerID, apartmentID, roomID bson.ObjectID,
) (*models.RoomLineLinkCode, error) {
	var c models.RoomLineLinkCode
	err := r.coll.FindOne(ctx, bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
		"room_id":      roomID,
	}).Decode(&c)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// DeleteByRoom removes the active code (if any) for a single room.
// Called when the room changes tenants — the old code shouldn't be
// usable by the incoming tenant, who'll need a freshly-generated one.
// Returns the number of codes deleted (0 or 1).
func (r *RoomLineLinkCodeRepository) DeleteByRoom(
	ctx context.Context,
	ownerID, apartmentID, roomID bson.ObjectID,
) (int64, error) {
	res, err := r.coll.DeleteMany(ctx, bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
		"room_id":      roomID,
	})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}

func (r *RoomLineLinkCodeRepository) DeleteByApartment(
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
