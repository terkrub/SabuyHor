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

// BillTemplateRepository persists per-apartment bill templates. There is at
// most one document per (owner_id, apartment_id) pair — an upsert is used to
// keep that invariant without an explicit transaction.
type BillTemplateRepository struct {
	coll *mongo.Collection
}

func NewBillTemplateRepository(db *mongo.Database) *BillTemplateRepository {
	return &BillTemplateRepository{coll: db.Collection("bill_templates")}
}

func (r *BillTemplateRepository) EnsureIndexes(ctx context.Context) error {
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

// GetByApartment returns the template for the given apartment (owner-scoped).
// Returns ErrNotFound when no template has been saved yet.
func (r *BillTemplateRepository) GetByApartment(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
) (*models.BillTemplate, error) {
	var tpl models.BillTemplate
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

// Upsert inserts-or-replaces the template for (ownerID, apartmentID). Returns
// the stored document so the controller can echo it back to the client.
func (r *BillTemplateRepository) Upsert(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
	tpl *models.BillTemplate,
) (*models.BillTemplate, error) {
	now := time.Now().UTC()
	tpl.OwnerID = ownerID
	tpl.ApartmentID = apartmentID
	tpl.UpdatedAt = now

	set := bson.M{
		"owner_id":               ownerID,
		"apartment_id":           apartmentID,
		"title":                  tpl.Title,
		"business_name":          tpl.BusinessName,
		"address":                tpl.Address,
		"contact_line":           tpl.ContactLine,
		"logo_data_url":          tpl.LogoDataURL,
		"logo_size":              tpl.LogoSize,
		"bank_account_name":      tpl.BankAccountName,
		"bank_account_name_en":   tpl.BankAccountNameEn,
		"bank_account_number":    tpl.BankAccountNumber,
		"bank_name":              tpl.BankName,
		"bank_id":                tpl.BankID,
		"due_notice":             tpl.DueNotice,
		"late_fee_notice":        tpl.LateFeeNotice,
		"qr_data_url":            tpl.QrDataURL,
		"qr_caption":             tpl.QrCaption,
		"prompt_pay_id":          tpl.PromptPayID,
		"prompt_pay_id_kind":     tpl.PromptPayIDKind,
		"slip_verify_enabled":    tpl.SlipVerifyEnabled,
		"items":                  tpl.Items,
		"updated_at":             now,
	}

	opts := options.FindOneAndUpdate().
		SetUpsert(true).
		SetReturnDocument(options.After)

	var stored models.BillTemplate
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

// UpdateRentPrice patches just the unit_price of the line item with id="rent"
// inside the apartment's bill template. Used to keep apartments.monthly_rate
// and the template's rent line in sync without rewriting the whole template.
//
// Silent no-op when:
//   - the apartment has no template yet (MatchedCount == 0)
//   - the template has no item with id="rent" (the owner deleted it)
func (r *BillTemplateRepository) UpdateRentPrice(
	ctx context.Context,
	ownerID, apartmentID bson.ObjectID,
	newPrice float64,
) error {
	filter := bson.M{
		"owner_id":     ownerID,
		"apartment_id": apartmentID,
		"items.id":     "rent",
	}
	update := bson.M{
		"$set": bson.M{
			"items.$.unit_price": newPrice,
			"updated_at":         time.Now().UTC(),
		},
	}
	_, err := r.coll.UpdateOne(ctx, filter, update)
	return err
}

// DeleteByApartment removes the saved template for an apartment. Used by the
// cascade-delete path when the apartment itself is removed. Returns the
// number of documents deleted (0 or 1).
func (r *BillTemplateRepository) DeleteByApartment(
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
