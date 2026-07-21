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

type ApartmentLineSettingsRepository struct {
	coll *mongo.Collection
}

func NewApartmentLineSettingsRepository(db *mongo.Database) *ApartmentLineSettingsRepository {
	return &ApartmentLineSettingsRepository{coll: db.Collection("apartment_line_settings")}
}

func (r *ApartmentLineSettingsRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{
				{Key: "owner_id", Value: 1},
				{Key: "apartment_id", Value: 1},
			},
			Options: options.Index().SetName("owner_apartment_unique").SetUnique(true),
		},
		{
			Keys:    bson.D{{Key: "apartment_id", Value: 1}},
			Options: options.Index().SetName("apartment_lookup"),
		},
	})
	return err
}

// GetByApartment returns settings owner-scoped. The full record (including
// secrets) is returned; callers are responsible for masking before responding.
func (r *ApartmentLineSettingsRepository) GetByApartment(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
) (*models.ApartmentLineSettings, error) {
	var s models.ApartmentLineSettings
	err := r.coll.FindOne(ctx, bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
	}).Decode(&s)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// GetByApartmentForWebhook is owner-agnostic — used inside the public webhook
// handler where we only know the apartment ID from the URL path.
func (r *ApartmentLineSettingsRepository) GetByApartmentForWebhook(
	ctx context.Context,
	apartmentID bson.ObjectID,
) (*models.ApartmentLineSettings, error) {
	var s models.ApartmentLineSettings
	err := r.coll.FindOne(ctx, bson.M{"apartment_id": apartmentID}).Decode(&s)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// Upsert applies a partial update. Empty token/secret in `set` mean "do not
// change" — caller controls which fields are present in the map.
func (r *ApartmentLineSettingsRepository) Upsert(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
	set bson.M,
) (*models.ApartmentLineSettings, error) {
	now := time.Now().UTC()
	set["owner_id"] = ownerID
	set["apartment_id"] = apartmentID
	set["updated_at"] = now

	opts := options.FindOneAndUpdate().
		SetUpsert(true).
		SetReturnDocument(options.After)

	var stored models.ApartmentLineSettings
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{"owner_id": ownerID, "apartment_id": apartmentID},
		bson.M{
			"$set":         set,
			"$setOnInsert": bson.M{"created_at": now},
		},
		opts,
	).Decode(&stored)
	if err != nil {
		return nil, err
	}
	return &stored, nil
}

// SetOwnerLineUserID binds (or clears, with "") the apartment owner's LINE
// account. Scoped by APARTMENT only, deliberately: the caller is the LINE
// webhook, which has no logged-in user — its authority is the HMAC signature
// verified against that apartment's channel secret, so the apartment id is the
// strongest identity available and re-deriving an owner id would add nothing.
func (r *ApartmentLineSettingsRepository) SetOwnerLineUserID(
	ctx context.Context,
	apartmentID bson.ObjectID,
	lineUserID string,
) error {
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"apartment_id": apartmentID},
		bson.M{"$set": bson.M{
			"owner_line_user_id": lineUserID,
			"updated_at":         time.Now().UTC(),
		}},
	)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *ApartmentLineSettingsRepository) DeleteByApartment(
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
