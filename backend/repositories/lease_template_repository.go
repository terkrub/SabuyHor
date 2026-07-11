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

type LeaseTemplateRepository struct {
	coll *mongo.Collection
}

func NewLeaseTemplateRepository(db *mongo.Database) *LeaseTemplateRepository {
	return &LeaseTemplateRepository{coll: db.Collection("lease_templates")}
}

func (r *LeaseTemplateRepository) EnsureIndexes(ctx context.Context) error {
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

func (r *LeaseTemplateRepository) GetByApartment(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
) (*models.LeaseTemplate, error) {
	var tpl models.LeaseTemplate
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

func (r *LeaseTemplateRepository) Upsert(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
	tpl *models.LeaseTemplate,
) (*models.LeaseTemplate, error) {
	now := time.Now().UTC()
	tpl.OwnerID = ownerID
	tpl.ApartmentID = apartmentID
	tpl.UpdatedAt = now

	set := bson.M{
		"owner_id":                 ownerID,
		"apartment_id":             apartmentID,
		"mode":                     tpl.Mode,
		"title":                    tpl.Title,
		"business_name":            tpl.BusinessName,
		"address":                  tpl.Address,
		"logo_data_url":            tpl.LogoDataURL,
		"logo_size":                tpl.LogoSize,
		"lessor_name":              tpl.LessorName,
		"owner_signature_data_url": tpl.OwnerSignatureDataURL,
		"clauses":                  tpl.Clauses,
		// PDF-mode fields — MUST be persisted or the whole uploaded-PDF flow
		// silently vanishes on save (explicit $set omits anything not listed).
		"pdf_data_url":            tpl.PdfDataURL,
		"pdf_file_name":           tpl.PdfFileName,
		"signature_fields":        tpl.SignatureFields,
		"default_contract_months": tpl.DefaultContractMonths,
		"penalty_text":            tpl.PenaltyText,
		"reminder_enabled":        tpl.ReminderEnabled,
		"reminder_lead_days":      tpl.ReminderLeadDays,
		"updated_at":              now,
	}

	opts := options.FindOneAndUpdate().
		SetUpsert(true).
		SetReturnDocument(options.After)

	var stored models.LeaseTemplate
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

func (r *LeaseTemplateRepository) DeleteByApartment(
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
