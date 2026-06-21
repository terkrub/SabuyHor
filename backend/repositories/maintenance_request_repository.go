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

type MaintenanceRequestRepository struct {
	coll *mongo.Collection
}

func NewMaintenanceRequestRepository(db *mongo.Database) *MaintenanceRequestRepository {
	return &MaintenanceRequestRepository{coll: db.Collection("maintenance_requests")}
}

func (r *MaintenanceRequestRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			// Owner inbox: newest first within a status filter.
			Keys: bson.D{
				{Key: "owner_id", Value: 1},
				{Key: "apartment_id", Value: 1},
				{Key: "status", Value: 1},
				{Key: "created_at", Value: -1},
			},
			Options: options.Index().SetName("owner_apartment_status_recent"),
		},
		{
			// "Latest open request for this tenant" — used to attach incoming
			// photos to the request the tenant is actively reporting.
			Keys: bson.D{
				{Key: "apartment_id", Value: 1},
				{Key: "line_user_id", Value: 1},
				{Key: "status", Value: 1},
				{Key: "updated_at", Value: -1},
			},
			Options: options.Index().SetName("apartment_line_status_recent"),
		},
	})
	return err
}

// Create inserts a new request, forcing status to pending so callers can't
// short-circuit the owner's workflow.
func (r *MaintenanceRequestRepository) Create(
	ctx context.Context,
	req *models.MaintenanceRequest,
) (*models.MaintenanceRequest, error) {
	now := time.Now().UTC()
	req.Status = models.MaintPending
	if req.ImageCount < 0 {
		req.ImageCount = 0
	}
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

// GetLatestOpenByLineUser returns the most-recently-updated still-open
// (pending/in_progress) request for a tenant in an apartment, or nil. Used
// by the webhook image handler to attach photos to the request the tenant
// is actively reporting.
func (r *MaintenanceRequestRepository) GetLatestOpenByLineUser(
	ctx context.Context,
	apartmentID bson.ObjectID,
	lineUserID string,
) (*models.MaintenanceRequest, error) {
	var req models.MaintenanceRequest
	opts := options.FindOne().SetSort(bson.D{{Key: "updated_at", Value: -1}})
	err := r.coll.FindOne(ctx, bson.M{
		"apartment_id": apartmentID,
		"line_user_id": lineUserID,
		"status":       bson.M{"$in": []models.MaintenanceRequestStatus{models.MaintPending, models.MaintInProgress}},
	}, opts).Decode(&req)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &req, nil
}

// IncImageCount bumps the denormalised photo count (and touches updated_at
// so the request floats to the top of the tenant's open-request list, which
// keeps subsequent photos attaching to it). Owner-scoped.
func (r *MaintenanceRequestRepository) IncImageCount(
	ctx context.Context,
	id bson.ObjectID,
	delta int,
) error {
	if delta == 0 {
		return nil
	}
	_, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": id},
		bson.M{
			"$inc": bson.M{"image_count": delta},
			"$set": bson.M{"updated_at": time.Now().UTC()},
		},
	)
	return err
}

// ListByLineUser — tenant-facing (AI get_my_requests). This tenant's own
// requests across the apartment, newest first.
func (r *MaintenanceRequestRepository) ListByLineUser(
	ctx context.Context,
	apartmentID bson.ObjectID,
	lineUserID string,
	statusFilter string,
	limit int,
) ([]models.MaintenanceRequest, error) {
	if limit <= 0 || limit > 30 {
		limit = 10
	}
	filter := bson.M{
		"apartment_id": apartmentID,
		"line_user_id": lineUserID,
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

	out := make([]models.MaintenanceRequest, 0)
	for cur.Next(ctx) {
		var req models.MaintenanceRequest
		if err := cur.Decode(&req); err != nil {
			return nil, err
		}
		out = append(out, req)
	}
	return out, cur.Err()
}

// CancelByTenant transitions a pending/in_progress request to cancelled, but
// only if it belongs to this LINE user. Terminal requests can't be cancelled.
func (r *MaintenanceRequestRepository) CancelByTenant(
	ctx context.Context,
	apartmentID bson.ObjectID,
	requestID bson.ObjectID,
	lineUserID string,
) (*models.MaintenanceRequest, error) {
	now := time.Now().UTC()
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var updated models.MaintenanceRequest
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{
			"_id":          requestID,
			"apartment_id": apartmentID,
			"line_user_id": lineUserID,
			"status":       bson.M{"$in": []models.MaintenanceRequestStatus{models.MaintPending, models.MaintInProgress}},
		},
		bson.M{"$set": bson.M{
			"status":     models.MaintCancelled,
			"owner_note": "ผู้เช่ายกเลิกผ่าน LINE",
			"done_at":    now,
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

// ListByApartment returns all requests for an apartment, optionally filtered
// by status. Newest first.
func (r *MaintenanceRequestRepository) ListByApartment(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
	statusFilter string,
) ([]models.MaintenanceRequest, error) {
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

	out := make([]models.MaintenanceRequest, 0)
	for cur.Next(ctx) {
		var req models.MaintenanceRequest
		if err := cur.Decode(&req); err != nil {
			return nil, err
		}
		out = append(out, req)
	}
	return out, cur.Err()
}

// CountPendingByApartment — for the "X รอรับเรื่อง" badge.
func (r *MaintenanceRequestRepository) CountPendingByApartment(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
) (int64, error) {
	return r.coll.CountDocuments(ctx, bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
		"status":       models.MaintPending,
	})
}

// GetByIDUnscoped fetches a request by _id without owner-scoping, for the
// authz chokepoint on /maintenance-requests/{id}. Never use without a
// downstream authz check.
func (r *MaintenanceRequestRepository) GetByIDUnscoped(
	ctx context.Context,
	id bson.ObjectID,
) (*models.MaintenanceRequest, error) {
	var req models.MaintenanceRequest
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&req)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &req, nil
}

// UpdateStatus transitions the request and stamps the note. Owner-only path.
// Sets done_at when moving to a terminal state.
func (r *MaintenanceRequestRepository) UpdateStatus(
	ctx context.Context,
	ownerID, id bson.ObjectID,
	status models.MaintenanceRequestStatus,
	ownerNote string,
) (*models.MaintenanceRequest, error) {
	now := time.Now().UTC()
	set := bson.M{
		"status":     status,
		"owner_note": ownerNote,
		"updated_at": now,
	}
	if status == models.MaintDone || status == models.MaintRejected {
		set["done_at"] = now
	}
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var updated models.MaintenanceRequest
	// Status guard in the filter makes the open→closed transition atomic:
	// a concurrent request that already closed this one yields ErrNotFound
	// instead of resurrecting a terminal request back to in_progress.
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{
			"_id":      id,
			"owner_id": ownerID,
			"status":   bson.M{"$in": []models.MaintenanceRequestStatus{models.MaintPending, models.MaintInProgress}},
		},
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

// DeleteByApartment removes every maintenance request for an apartment
// (cascade on apartment delete). Apartment-scoped only.
func (r *MaintenanceRequestRepository) DeleteByApartment(
	ctx context.Context,
	apartmentID bson.ObjectID,
) (int64, error) {
	res, err := r.coll.DeleteMany(ctx, bson.M{"apartment_id": apartmentID})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}
