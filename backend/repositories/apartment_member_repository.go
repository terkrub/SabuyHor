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

// ApartmentMemberRepository persists non-owner membership rows. The
// canonical Owner of each apartment lives on apartments.owner_id and is
// NOT stored here — see AuthorizeApartment for the resolution logic.
//
// Indexes:
//   - Unique (apartment_id, user_id): each user gets one role per apartment
//   - (user_id, created_at): "list all apartments user X belongs to"
//   - (apartment_id, role, created_at): "list members of apartment Y"
type ApartmentMemberRepository struct {
	coll *mongo.Collection
}

func NewApartmentMemberRepository(db *mongo.Database) *ApartmentMemberRepository {
	return &ApartmentMemberRepository{coll: db.Collection("apartment_members")}
}

func (r *ApartmentMemberRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{
				{Key: "apartment_id", Value: 1},
				{Key: "user_id", Value: 1},
			},
			Options: options.Index().SetName("uniq_apartment_user").SetUnique(true),
		},
		{
			Keys: bson.D{
				{Key: "user_id", Value: 1},
				{Key: "created_at", Value: -1},
			},
			Options: options.Index().SetName("by_user"),
		},
		{
			Keys: bson.D{
				{Key: "apartment_id", Value: 1},
				{Key: "role", Value: 1},
				{Key: "created_at", Value: 1},
			},
			Options: options.Index().SetName("by_apartment_role"),
		},
	})
	return err
}

// Add inserts a new member row. Returns ErrDuplicate when the (apartment, user)
// pair already has a role — caller should treat that as "already a member".
func (r *ApartmentMemberRepository) Add(
	ctx context.Context,
	apartmentID, userID, invitedBy bson.ObjectID,
	role models.ApartmentRole,
) (*models.ApartmentMember, error) {
	now := time.Now().UTC()
	m := &models.ApartmentMember{
		ApartmentID: apartmentID,
		UserID:      userID,
		Role:        role,
		InvitedBy:   invitedBy,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	res, err := r.coll.InsertOne(ctx, m)
	if mongo.IsDuplicateKeyError(err) {
		return nil, ErrDuplicate
	}
	if err != nil {
		return nil, err
	}
	if oid, ok := res.InsertedID.(bson.ObjectID); ok {
		m.ID = oid
	}
	return m, nil
}

// UpdateRole changes a member's role. Returns ErrNotFound if no row
// matches (apartmentID, memberID).
func (r *ApartmentMemberRepository) UpdateRole(
	ctx context.Context,
	apartmentID, memberID bson.ObjectID,
	role models.ApartmentRole,
) (*models.ApartmentMember, error) {
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var updated models.ApartmentMember
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{"_id": memberID, "apartment_id": apartmentID},
		bson.M{"$set": bson.M{"role": role, "updated_at": time.Now().UTC()}},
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

// Remove deletes one member row. ErrNotFound when no match.
func (r *ApartmentMemberRepository) Remove(
	ctx context.Context,
	apartmentID, memberID bson.ObjectID,
) error {
	res, err := r.coll.DeleteOne(ctx, bson.M{
		"_id":          memberID,
		"apartment_id": apartmentID,
	})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// GetByID fetches one membership row by its _id, scoped to a specific
// apartment so a forged member ID from another apartment is rejected.
// Returns ErrNotFound when no row matches.
func (r *ApartmentMemberRepository) GetByID(
	ctx context.Context,
	apartmentID, memberID bson.ObjectID,
) (*models.ApartmentMember, error) {
	var m models.ApartmentMember
	err := r.coll.FindOne(ctx, bson.M{
		"_id":          memberID,
		"apartment_id": apartmentID,
	}).Decode(&m)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// GetByApartmentAndUser fetches the membership row for a (apartment, user)
// pair. Returns (nil, nil) when the user has no row — meaning the caller
// must then check apartments.owner_id to see if they're the Owner.
//
// This is the hot path for AuthorizeApartment — called on every request
// to a protected endpoint, so the unique index on (apartment_id, user_id)
// matters.
func (r *ApartmentMemberRepository) GetByApartmentAndUser(
	ctx context.Context,
	apartmentID, userID bson.ObjectID,
) (*models.ApartmentMember, error) {
	var m models.ApartmentMember
	err := r.coll.FindOne(ctx, bson.M{
		"apartment_id": apartmentID,
		"user_id":      userID,
	}).Decode(&m)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// ListByApartment returns every member row for an apartment, ordered by
// role then creation time. Owners are NOT included (they live on
// apartments.owner_id) — caller adds the owner row to the API response.
func (r *ApartmentMemberRepository) ListByApartment(
	ctx context.Context,
	apartmentID bson.ObjectID,
) ([]models.ApartmentMember, error) {
	opts := options.Find().SetSort(bson.D{
		{Key: "role", Value: 1},
		{Key: "created_at", Value: 1},
	})
	cur, err := r.coll.Find(ctx, bson.M{"apartment_id": apartmentID}, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	out := make([]models.ApartmentMember, 0)
	for cur.Next(ctx) {
		var m models.ApartmentMember
		if err := cur.Decode(&m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, cur.Err()
}

// ListApartmentIDsForUser returns every apartment ID the user belongs to
// (excluding apartments they own — the apartments repo handles that side).
// Used to expand the apartment-listing query to "owned OR member of".
func (r *ApartmentMemberRepository) ListApartmentIDsForUser(
	ctx context.Context,
	userID bson.ObjectID,
) ([]bson.ObjectID, error) {
	cur, err := r.coll.Find(ctx, bson.M{"user_id": userID})
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	out := make([]bson.ObjectID, 0)
	for cur.Next(ctx) {
		var m models.ApartmentMember
		if err := cur.Decode(&m); err != nil {
			return nil, err
		}
		out = append(out, m.ApartmentID)
	}
	return out, cur.Err()
}

// ListRolesForUser is the same as ListApartmentIDsForUser but returns
// full membership rows so the caller gets (apartmentID, role) in one
// query — used by the apartment-listing controller to stamp MyRole on
// every accessible apartment without N+1 lookups. Sorted newest first.
func (r *ApartmentMemberRepository) ListRolesForUser(
	ctx context.Context,
	userID bson.ObjectID,
) ([]models.ApartmentMember, error) {
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}})
	cur, err := r.coll.Find(ctx, bson.M{"user_id": userID}, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()
	out := make([]models.ApartmentMember, 0)
	for cur.Next(ctx) {
		var m models.ApartmentMember
		if err := cur.Decode(&m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, cur.Err()
}

// DeleteByApartment removes all member rows for an apartment. Called
// during apartment cascade-delete so we don't leave orphan memberships.
func (r *ApartmentMemberRepository) DeleteByApartment(
	ctx context.Context,
	apartmentID bson.ObjectID,
) (int64, error) {
	res, err := r.coll.DeleteMany(ctx, bson.M{"apartment_id": apartmentID})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}

// DeleteByUser removes a user's memberships across every apartment.
// Called during user deletion (not implemented yet but the hook is here
// so the next person doesn't forget).
func (r *ApartmentMemberRepository) DeleteByUser(
	ctx context.Context,
	userID bson.ObjectID,
) (int64, error) {
	res, err := r.coll.DeleteMany(ctx, bson.M{"user_id": userID})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}
