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
