package repositories

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"sabuyhor/backend/models"
)

type ExternalAPIKeyRepository struct {
	coll *mongo.Collection
}

func NewExternalAPIKeyRepository(db *mongo.Database) *ExternalAPIKeyRepository {
	return &ExternalAPIKeyRepository{coll: db.Collection("external_api_keys")}
}

func (r *ExternalAPIKeyRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			// The auth lookup path — must be fast and unique.
			Keys:    bson.D{{Key: "key_hash", Value: 1}},
			Options: options.Index().SetName("key_hash_unique").SetUnique(true),
		},
		{
			Keys: bson.D{
				{Key: "apartment_id", Value: 1},
				{Key: "scope", Value: 1},
				{Key: "active", Value: 1},
			},
			Options: options.Index().SetName("apartment_scope_active"),
		},
	})
	return err
}

// Rotate revokes any active key for the apartment+scope and inserts the new
// one. The caller passes a fully-populated key (hash, prefix).
func (r *ExternalAPIKeyRepository) Rotate(ctx context.Context, k *models.ExternalAPIKey) error {
	now := time.Now().UTC()
	_, err := r.coll.UpdateMany(ctx,
		bson.M{"apartment_id": k.ApartmentID, "scope": k.Scope, "active": true},
		bson.M{"$set": bson.M{"active": false, "revoked_at": now}})
	if err != nil {
		return err
	}
	k.ID = bson.NewObjectID()
	k.Active = true
	k.CreatedAt = now
	_, err = r.coll.InsertOne(ctx, k)
	return err
}

// FindActiveByHash resolves an incoming raw-key hash to its key record.
// Returns (nil, nil) when no active key matches.
func (r *ExternalAPIKeyRepository) FindActiveByHash(ctx context.Context, hash string) (*models.ExternalAPIKey, error) {
	var k models.ExternalAPIKey
	err := r.coll.FindOne(ctx, bson.M{"key_hash": hash, "active": true}).Decode(&k)
	if err == mongo.ErrNoDocuments {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &k, nil
}

// GetActiveByApartment returns the active key metadata for the settings UI
// (prefix + timestamps — never the hash path to a usable key).
func (r *ExternalAPIKeyRepository) GetActiveByApartment(
	ctx context.Context, ownerID, apartmentID bson.ObjectID, scope string,
) (*models.ExternalAPIKey, error) {
	var k models.ExternalAPIKey
	err := r.coll.FindOne(ctx, bson.M{
		"owner_id": ownerID, "apartment_id": apartmentID, "scope": scope, "active": true,
	}).Decode(&k)
	if err == mongo.ErrNoDocuments {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &k, nil
}

// Revoke deactivates the active key for the apartment+scope.
func (r *ExternalAPIKeyRepository) Revoke(
	ctx context.Context, ownerID, apartmentID bson.ObjectID, scope string,
) (int64, error) {
	res, err := r.coll.UpdateMany(ctx,
		bson.M{"owner_id": ownerID, "apartment_id": apartmentID, "scope": scope, "active": true},
		bson.M{"$set": bson.M{"active": false, "revoked_at": time.Now().UTC()}})
	if err != nil {
		return 0, err
	}
	return res.ModifiedCount, nil
}

// TouchLastUsed stamps last_used_at (best-effort; callers ignore errors).
func (r *ExternalAPIKeyRepository) TouchLastUsed(ctx context.Context, id bson.ObjectID) {
	_, _ = r.coll.UpdateByID(ctx, id, bson.M{"$set": bson.M{"last_used_at": time.Now().UTC()}})
}

// DeleteByApartment removes all keys for an apartment (cascade delete).
func (r *ExternalAPIKeyRepository) DeleteByApartment(
	ctx context.Context, ownerID, apartmentID bson.ObjectID,
) (int64, error) {
	res, err := r.coll.DeleteMany(ctx, bson.M{"owner_id": ownerID, "apartment_id": apartmentID})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}
