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

type ApartmentRepository struct {
	coll *mongo.Collection
}

func NewApartmentRepository(db *mongo.Database) *ApartmentRepository {
	return &ApartmentRepository{coll: db.Collection("apartments")}
}

// EnsureIndexes creates the indexes used to list and secure apartments.
func (r *ApartmentRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "owner_id", Value: 1}, {Key: "created_at", Value: -1}}, Options: options.Index().SetName("owner_created")},
	})
	return err
}

func (r *ApartmentRepository) Create(ctx context.Context, a *models.Apartment) error {
	now := time.Now().UTC()
	a.CreatedAt = now
	a.UpdatedAt = now
	res, err := r.coll.InsertOne(ctx, a)
	if err != nil {
		return err
	}
	if oid, ok := res.InsertedID.(bson.ObjectID); ok {
		a.ID = oid
	}
	return nil
}

// ListByOwner returns apartments owned by ownerID, newest first.
func (r *ApartmentRepository) ListByOwner(ctx context.Context, ownerID bson.ObjectID) ([]models.Apartment, error) {
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}})
	cur, err := r.coll.Find(ctx, bson.M{"owner_id": ownerID}, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	out := make([]models.Apartment, 0)
	for cur.Next(ctx) {
		var a models.Apartment
		if err := cur.Decode(&a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, cur.Err()
}

// GetOwned returns an apartment only if it belongs to ownerID.
func (r *ApartmentRepository) GetOwned(ctx context.Context, ownerID bson.ObjectID, id bson.ObjectID) (*models.Apartment, error) {
	var a models.Apartment
	err := r.coll.FindOne(ctx, bson.M{"_id": id, "owner_id": ownerID}).Decode(&a)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// UpdateOwned updates an apartment only if owned by ownerID.
func (r *ApartmentRepository) UpdateOwned(
	ctx context.Context,
	ownerID, id bson.ObjectID,
	set bson.M,
) (*models.Apartment, error) {
	if len(set) == 0 {
		return r.GetOwned(ctx, ownerID, id)
	}
	set["updated_at"] = time.Now().UTC()

	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var updated models.Apartment
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{"_id": id, "owner_id": ownerID},
		bson.M{"$set": set},
		opts,
	).Decode(&updated)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// DeleteOwned removes an apartment only if owned by ownerID.
func (r *ApartmentRepository) DeleteOwned(ctx context.Context, ownerID, id bson.ObjectID) error {
	res, err := r.coll.DeleteOne(ctx, bson.M{"_id": id, "owner_id": ownerID})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// CountByOwner returns how many apartments the user owns.
func (r *ApartmentRepository) CountByOwner(ctx context.Context, ownerID bson.ObjectID) (int64, error) {
	return r.coll.CountDocuments(ctx, bson.M{"owner_id": ownerID})
}
