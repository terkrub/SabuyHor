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

type BillAttachmentRepository struct {
	coll *mongo.Collection
}

func NewBillAttachmentRepository(db *mongo.Database) *BillAttachmentRepository {
	return &BillAttachmentRepository{coll: db.Collection("bill_attachments")}
}

func (r *BillAttachmentRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{
				{Key: "bill_id", Value: 1},
				{Key: "kind", Value: 1},
				{Key: "mime_type", Value: 1},
			},
			Options: options.Index().SetName("bill_kind_mime"),
		},
		{
			Keys:    bson.D{{Key: "expires_at", Value: 1}},
			Options: options.Index().SetName("ttl").SetExpireAfterSeconds(0),
		},
	})
	return err
}

// Create inserts a new attachment. Returns the freshly-allocated ID.
func (r *BillAttachmentRepository) Create(
	ctx context.Context,
	a *models.BillAttachment,
) error {
	now := time.Now().UTC()
	a.CreatedAt = now
	res, err := r.coll.InsertOne(ctx, a)
	if err != nil {
		return err
	}
	if oid, ok := res.InsertedID.(bson.ObjectID); ok {
		a.ID = oid
	}
	return nil
}

// GetByIDPublic looks up an attachment without owner scoping. ONLY use this
// from the public attachment-serving route, which guards access via signed
// token over the attachment ID.
func (r *BillAttachmentRepository) GetByIDPublic(
	ctx context.Context,
	id bson.ObjectID,
) (*models.BillAttachment, error) {
	var a models.BillAttachment
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&a)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// FindReusable returns the newest unexpired attachment for (billID, kind),
// or ErrNotFound. Used to avoid re-storing the identical payment-QR bytes
// on every resend / overdue reminder — the QR is frozen on the bill's
// template snapshot, so one stored copy serves every send.
func (r *BillAttachmentRepository) FindReusable(
	ctx context.Context,
	billID bson.ObjectID,
	kind string,
) (*models.BillAttachment, error) {
	var a models.BillAttachment
	err := r.coll.FindOne(ctx,
		bson.M{
			"bill_id":    billID,
			"kind":       kind,
			"expires_at": bson.M{"$gt": time.Now().UTC()},
		},
		options.FindOne().SetSort(bson.D{{Key: "created_at", Value: -1}}),
	).Decode(&a)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// ExtendExpiry pushes an attachment's TTL out to `until` (never shortens).
// Keeps a reused QR alive as long as the freshly-signed link that points
// at it.
func (r *BillAttachmentRepository) ExtendExpiry(
	ctx context.Context,
	id bson.ObjectID,
	until time.Time,
) error {
	_, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": id, "expires_at": bson.M{"$lt": until}},
		bson.M{"$set": bson.M{"expires_at": until}},
	)
	return err
}

// DeleteByApartment is part of the apartment-cascade-delete path.
func (r *BillAttachmentRepository) DeleteByApartment(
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
