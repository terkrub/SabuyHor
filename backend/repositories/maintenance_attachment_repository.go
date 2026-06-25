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

type MaintenanceAttachmentRepository struct {
	coll *mongo.Collection
}

func NewMaintenanceAttachmentRepository(db *mongo.Database) *MaintenanceAttachmentRepository {
	return &MaintenanceAttachmentRepository{coll: db.Collection("maintenance_attachments")}
}

func (r *MaintenanceAttachmentRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			// Admin: list a request's photos.
			Keys:    bson.D{{Key: "maintenance_request_id", Value: 1}, {Key: "created_at", Value: 1}},
			Options: options.Index().SetName("request_created"),
		},
		{
			// Orphan linking: find a tenant's not-yet-linked photos.
			Keys:    bson.D{{Key: "apartment_id", Value: 1}, {Key: "line_user_id", Value: 1}, {Key: "created_at", Value: -1}},
			Options: options.Index().SetName("apartment_line_recent"),
		},
		{
			// 180-day TTL. Repair photos are raw tenant PII (homes, faces,
			// belongings) with no accounting/legal need beyond the dispute
			// window — 6 months is generous. The request row (text + status +
			// owner note) stays the canonical record after the photo is gone.
			// Also reaps orphan photos that were uploaded but never linked to a
			// request. This is the only unbounded image collection without a
			// TTL otherwise; mirrors the slip_verifications 90-day TTL pattern.
			Keys:    bson.D{{Key: "created_at", Value: 1}},
			Options: options.Index().SetName("ttl_180d").SetExpireAfterSeconds(180 * 24 * 60 * 60),
		},
	})
	return err
}

// Create inserts a photo. A zero MaintenanceRequestID makes it an "orphan"
// (uploaded before the request was filed), linkable later via LinkOrphans.
func (r *MaintenanceAttachmentRepository) Create(
	ctx context.Context,
	att *models.MaintenanceAttachment,
) (*models.MaintenanceAttachment, error) {
	att.CreatedAt = time.Now().UTC()
	res, err := r.coll.InsertOne(ctx, att)
	if err != nil {
		return nil, err
	}
	if oid, ok := res.InsertedID.(bson.ObjectID); ok {
		att.ID = oid
	}
	return att, nil
}

// LinkOrphans attaches a tenant's recent orphan photos (uploaded since
// `since`) to a freshly-created request. Returns how many were linked.
func (r *MaintenanceAttachmentRepository) LinkOrphans(
	ctx context.Context,
	apartmentID bson.ObjectID,
	lineUserID string,
	requestID bson.ObjectID,
	since time.Time,
) (int, error) {
	res, err := r.coll.UpdateMany(ctx,
		bson.M{
			"apartment_id":           apartmentID,
			"line_user_id":           lineUserID,
			"maintenance_request_id": bson.M{"$exists": false},
			"created_at":             bson.M{"$gte": since},
		},
		bson.M{"$set": bson.M{"maintenance_request_id": requestID}},
	)
	if err != nil {
		return 0, err
	}
	return int(res.ModifiedCount), nil
}

// CountOrphans counts a tenant's recent not-yet-linked photos, so the AI can
// mention "พร้อมรูป" when filing a request.
func (r *MaintenanceAttachmentRepository) CountOrphans(
	ctx context.Context,
	apartmentID bson.ObjectID,
	lineUserID string,
	since time.Time,
) (int, error) {
	n, err := r.coll.CountDocuments(ctx, bson.M{
		"apartment_id":           apartmentID,
		"line_user_id":           lineUserID,
		"maintenance_request_id": bson.M{"$exists": false},
		"created_at":             bson.M{"$gte": since},
	})
	return int(n), err
}

// ListByRequest returns a request's photos (metadata only — bytes excluded)
// for the admin gallery. Owner-scoped.
func (r *MaintenanceAttachmentRepository) ListByRequest(
	ctx context.Context,
	ownerID, requestID bson.ObjectID,
) ([]models.MaintenanceAttachment, error) {
	opts := options.Find().
		SetProjection(bson.M{"data": 0}).
		SetSort(bson.D{{Key: "created_at", Value: 1}})
	cur, err := r.coll.Find(ctx, bson.M{
		"owner_id":               ownerID,
		"maintenance_request_id": requestID,
	}, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cur.Close(ctx) }()

	out := make([]models.MaintenanceAttachment, 0)
	for cur.Next(ctx) {
		var att models.MaintenanceAttachment
		if err := cur.Decode(&att); err != nil {
			return nil, err
		}
		out = append(out, att)
	}
	return out, cur.Err()
}

// GetOwned returns a single attachment WITH bytes, owner-scoped — for the
// protected image-serving endpoint.
func (r *MaintenanceAttachmentRepository) GetOwned(
	ctx context.Context,
	ownerID, id bson.ObjectID,
) (*models.MaintenanceAttachment, error) {
	var att models.MaintenanceAttachment
	err := r.coll.FindOne(ctx, bson.M{"_id": id, "owner_id": ownerID}).Decode(&att)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &att, nil
}

// DeleteByApartment removes every maintenance photo for an apartment
// (cascade on apartment delete).
func (r *MaintenanceAttachmentRepository) DeleteByApartment(
	ctx context.Context,
	apartmentID bson.ObjectID,
) (int64, error) {
	res, err := r.coll.DeleteMany(ctx, bson.M{"apartment_id": apartmentID})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}
