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

type MoveOutRequestRepository struct {
	coll *mongo.Collection
}

func NewMoveOutRequestRepository(db *mongo.Database) *MoveOutRequestRepository {
	return &MoveOutRequestRepository{coll: db.Collection("move_out_requests")}
}

func (r *MoveOutRequestRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			// Owner inbox: list pending requests fastest (most common
			// query). Newest pending first.
			Keys: bson.D{
				{Key: "owner_id", Value: 1},
				{Key: "apartment_id", Value: 1},
				{Key: "status", Value: 1},
				{Key: "created_at", Value: -1},
			},
			Options: options.Index().SetName("owner_apartment_status_recent"),
		},
		{
			// "Does this room already have a pending request?" guard used
			// by the AI tool to avoid duplicate submissions.
			Keys: bson.D{
				{Key: "room_id", Value: 1},
				{Key: "status", Value: 1},
			},
			Options: options.Index().SetName("room_status"),
		},
	})
	return err
}

// Create inserts a new request and stamps timestamps. Status is forced
// to "pending" — callers should not be able to short-circuit approval.
func (r *MoveOutRequestRepository) Create(
	ctx context.Context,
	req *models.MoveOutRequest,
) (*models.MoveOutRequest, error) {
	now := time.Now().UTC()
	req.Status = models.MoveOutPending
	req.CreatedAt = now
	req.UpdatedAt = now
	res, err := r.coll.InsertOne(ctx, req)
	if err != nil {
		return nil, err
	}
	if oid, ok := res.InsertedID.(bson.ObjectID); ok {
		req.ID = oid
	}
	return req, nil
}

// GetPendingByRoom returns the active pending request for a room, if any.
// Used by the AI tool to short-circuit duplicate submissions ("you already
// have a request waiting").
func (r *MoveOutRequestRepository) GetPendingByRoom(
	ctx context.Context,
	roomID bson.ObjectID,
) (*models.MoveOutRequest, error) {
	var req models.MoveOutRequest
	err := r.coll.FindOne(ctx, bson.M{
		"room_id": roomID,
		"status":  models.MoveOutPending,
	}).Decode(&req)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &req, nil
}

// ListByLineUser — tenant-facing. Returns only this LINE user's requests
// across the apartment. Used by the AI's `get_my_requests` tool so a
// tenant can see "my pending / approved / rejected requests".
//
// Privacy: callers must already have established (apartmentID, lineUserID)
// from the linked LINE-user record. Repository scopes again here as
// defence in depth.
func (r *MoveOutRequestRepository) ListByLineUser(
	ctx context.Context,
	apartmentID bson.ObjectID,
	lineUserID string,
	statusFilter string,
	limit int,
) ([]models.MoveOutRequest, error) {
	if limit <= 0 || limit > 30 {
		limit = 10
	}
	filter := bson.M{
		"apartment_id":  apartmentID,
		"line_user_id":  lineUserID,
	}
	if statusFilter != "" && statusFilter != "all" {
		filter["status"] = statusFilter
	}
	opts := options.Find().
		SetSort(bson.D{{Key: "created_at", Value: -1}}).
		SetLimit(int64(limit))
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	out := make([]models.MoveOutRequest, 0)
	for cur.Next(ctx) {
		var req models.MoveOutRequest
		if err := cur.Decode(&req); err != nil {
			return nil, err
		}
		out = append(out, req)
	}
	return out, cur.Err()
}

// CancelByTenant transitions a pending request to "cancelled" — but only
// if (a) the request belongs to this LINE user, and (b) it's currently
// pending. Anything else (already approved/rejected, or someone else's
// request) returns an error so the AI tool can give the tenant a useful
// reply without leaking information about other rooms.
func (r *MoveOutRequestRepository) CancelByTenant(
	ctx context.Context,
	apartmentID bson.ObjectID,
	requestID bson.ObjectID,
	lineUserID string,
) (*models.MoveOutRequest, error) {
	now := time.Now().UTC()
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var updated models.MoveOutRequest
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{
			"_id":           requestID,
			"apartment_id":  apartmentID,
			"line_user_id":  lineUserID,
			"status":        models.MoveOutPending, // only pending can be tenant-cancelled
		},
		bson.M{"$set": bson.M{
			"status":     models.MoveOutCancelled,
			"owner_note": "ผู้เช่ายกเลิกผ่าน LINE",
			"decided_at": now,
			"updated_at": now,
		}},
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

// ListByApartment returns all requests for an apartment, optionally
// filtered by status. Newest first.
func (r *MoveOutRequestRepository) ListByApartment(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
	statusFilter string,
) ([]models.MoveOutRequest, error) {
	filter := bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
	}
	if statusFilter != "" && statusFilter != "all" {
		filter["status"] = statusFilter
	}
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}})
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	out := make([]models.MoveOutRequest, 0)
	for cur.Next(ctx) {
		var req models.MoveOutRequest
		if err := cur.Decode(&req); err != nil {
			return nil, err
		}
		out = append(out, req)
	}
	return out, cur.Err()
}

// CountPendingByApartment — used to render the "X pending" badge in the
// rooms page header without paying for the full list.
func (r *MoveOutRequestRepository) CountPendingByApartment(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
) (int64, error) {
	return r.coll.CountDocuments(ctx, bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
		"status":       models.MoveOutPending,
	})
}

// GetByIDUnscoped fetches a request by _id without owner-scoping. Used
// by controllers that operate on /move-out-requests/{id} (no apartmentID
// in path): they need to read the request first to learn its
// apartment_id, then run the authz chokepoint against that. Never call
// directly from a handler without an authz check downstream.
func (r *MoveOutRequestRepository) GetByIDUnscoped(
	ctx context.Context,
	id bson.ObjectID,
) (*models.MoveOutRequest, error) {
	var req models.MoveOutRequest
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&req)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &req, nil
}

// Get returns a single request by ID, scoped to owner so cross-owner
// access is impossible at the repo layer.
func (r *MoveOutRequestRepository) Get(
	ctx context.Context,
	ownerID, id bson.ObjectID,
) (*models.MoveOutRequest, error) {
	var req models.MoveOutRequest
	err := r.coll.FindOne(ctx, bson.M{
		"_id":      id,
		"owner_id": ownerID,
	}).Decode(&req)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &req, nil
}

// UpdateStatus transitions the request and stamps decision time + note.
// Only used by the owner approve/reject endpoint — the AI tool does NOT
// have permission to set anything other than "pending" on creation.
func (r *MoveOutRequestRepository) UpdateStatus(
	ctx context.Context,
	ownerID, id bson.ObjectID,
	status models.MoveOutRequestStatus,
	ownerNote string,
) (*models.MoveOutRequest, error) {
	now := time.Now().UTC()
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var updated models.MoveOutRequest
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{"_id": id, "owner_id": ownerID},
		bson.M{"$set": bson.M{
			"status":     status,
			"owner_note": ownerNote,
			"decided_at": now,
			"updated_at": now,
		}},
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

// DeleteByApartment removes every move-out request for an apartment.
// Apartment-scoped only (no owner filter): the apartment_id alone is
// enough, and tenant-created requests may not have a meaningful
// owner_id stamp depending on the AI handler version.
func (r *MoveOutRequestRepository) DeleteByApartment(
	ctx context.Context,
	apartmentID bson.ObjectID,
) (int64, error) {
	res, err := r.coll.DeleteMany(ctx, bson.M{"apartment_id": apartmentID})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}
