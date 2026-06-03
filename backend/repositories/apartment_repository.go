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

// ListAccessible returns apartments the user can access — owned + ones
// they're a member of. The membership IDs come from the member repo
// (the apartments controller fans the fetch out). Sorted newest-first.
// Returns an empty slice (not nil) when the user has no apartments.
func (r *ApartmentRepository) ListAccessible(
	ctx context.Context,
	ownerID bson.ObjectID,
	memberApartmentIDs []bson.ObjectID,
) ([]models.Apartment, error) {
	filter := bson.M{
		"$or": []bson.M{
			{"owner_id": ownerID},
			{"_id": bson.M{"$in": memberApartmentIDs}},
		},
	}
	// Skip the $in branch entirely when the user has no memberships —
	// keeps the query plan simple.
	if len(memberApartmentIDs) == 0 {
		filter = bson.M{"owner_id": ownerID}
	}
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}})
	cur, err := r.coll.Find(ctx, filter, opts)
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

// GetByIDUnscoped fetches an apartment by _id without any ownership
// filter. Used by the AuthorizeApartment chokepoint helper which
// resolves owner-or-member access itself. Do NOT call this directly
// from a controller — go through the authz helper so the membership
// check isn't skipped.
func (r *ApartmentRepository) GetByIDUnscoped(ctx context.Context, id bson.ObjectID) (*models.Apartment, error) {
	var a models.Apartment
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&a)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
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

// ListWithAutoReminder returns every apartment that has the auto-
// reminder worker turned on. Used by the BillReminderWorker's daily
// sweep — no owner scoping because the worker operates server-wide.
// Returns rows whose flag is explicitly true OR missing (so legacy
// apartments without the field still get reminders, matching the
// "default true on create" semantics).
func (r *ApartmentRepository) ListWithAutoReminder(ctx context.Context) ([]models.Apartment, error) {
	filter := bson.M{"$or": []bson.M{
		{"auto_reminder_enabled": true},
		{"auto_reminder_enabled": bson.M{"$exists": false}},
	}}
	cur, err := r.coll.Find(ctx, filter)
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
