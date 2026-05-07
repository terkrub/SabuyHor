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

type ReservationTemplateRepository struct {
	coll *mongo.Collection
}

func NewReservationTemplateRepository(db *mongo.Database) *ReservationTemplateRepository {
	return &ReservationTemplateRepository{coll: db.Collection("reservation_templates")}
}

func (r *ReservationTemplateRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{
				{Key: "owner_id", Value: 1},
				{Key: "apartment_id", Value: 1},
			},
			Options: options.Index().
				SetName("owner_apartment_unique").
				SetUnique(true),
		},
	})
	return err
}

func (r *ReservationTemplateRepository) GetByApartment(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
) (*models.ReservationTemplate, error) {
	var tpl models.ReservationTemplate
	err := r.coll.FindOne(ctx, bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
	}).Decode(&tpl)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &tpl, nil
}

func (r *ReservationTemplateRepository) Upsert(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
	tpl *models.ReservationTemplate,
) (*models.ReservationTemplate, error) {
	now := time.Now().UTC()
	tpl.OwnerID = ownerID
	tpl.ApartmentID = apartmentID
	tpl.UpdatedAt = now

	set := bson.M{
		"owner_id":            ownerID,
		"apartment_id":        apartmentID,
		"title":               tpl.Title,
		"business_name":       tpl.BusinessName,
		"address":             tpl.Address,
		"contact_line":        tpl.ContactLine,
		"logo_data_url":       tpl.LogoDataURL,
		"logo_size":           tpl.LogoSize,
		"bank_account_name":   tpl.BankAccountName,
		"bank_account_number": tpl.BankAccountNumber,
		"bank_name":           tpl.BankName,
		"qr_data_url":         tpl.QrDataURL,
		"qr_caption":          tpl.QrCaption,
		"notice":              tpl.Notice,
		"items":               tpl.Items,
		"updated_at":          now,
	}

	opts := options.FindOneAndUpdate().
		SetUpsert(true).
		SetReturnDocument(options.After)

	var stored models.ReservationTemplate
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

func (r *ReservationTemplateRepository) DeleteByApartment(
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
