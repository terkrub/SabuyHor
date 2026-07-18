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

// ApartmentProfileRepository persists the single shared identity+payment profile
// per (owner_id, apartment_id). Mirrors the template repositories.
type ApartmentProfileRepository struct {
	coll *mongo.Collection
}

func NewApartmentProfileRepository(db *mongo.Database) *ApartmentProfileRepository {
	return &ApartmentProfileRepository{coll: db.Collection("apartment_profiles")}
}

func (r *ApartmentProfileRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "owner_id", Value: 1}, {Key: "apartment_id", Value: 1}},
		Options: options.Index().SetName("owner_apartment_unique").SetUnique(true),
	})
	return err
}

// GetByApartment returns the profile for the apartment (owner-scoped), or
// ErrNotFound if none has been saved yet.
func (r *ApartmentProfileRepository) GetByApartment(ctx context.Context, ownerID, apartmentID bson.ObjectID) (*models.ApartmentProfile, error) {
	var p models.ApartmentProfile
	err := r.coll.FindOne(ctx, bson.M{"owner_id": ownerID, "apartment_id": apartmentID}).Decode(&p)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// Upsert inserts-or-replaces the profile. The $set lists EVERY field explicitly
// (the known repo gotcha — a missing field would silently never persist).
func (r *ApartmentProfileRepository) Upsert(ctx context.Context, ownerID, apartmentID bson.ObjectID, p *models.ApartmentProfile) (*models.ApartmentProfile, error) {
	now := time.Now().UTC()
	set := bson.M{
		"owner_id":             ownerID,
		"apartment_id":         apartmentID,
		"business_name":        p.BusinessName,
		"address":              p.Address,
		"contact_line":         p.ContactLine,
		"logo_data_url":        p.LogoDataURL,
		"logo_size":            p.LogoSize,
		"bank_account_name":    p.BankAccountName,
		"bank_account_name_en": p.BankAccountNameEn,
		"bank_account_number":  p.BankAccountNumber,
		"bank_name":            p.BankName,
		"bank_id":              p.BankID,
		"qr_data_url":          p.QrDataURL,
		"qr_caption":           p.QrCaption,
		"prompt_pay_id":        p.PromptPayID,
		"prompt_pay_id_kind":   p.PromptPayIDKind,
		"updated_at":           now,
	}
	opts := options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After)
	var stored models.ApartmentProfile
	err := r.coll.FindOneAndUpdate(ctx,
		bson.M{"owner_id": ownerID, "apartment_id": apartmentID},
		bson.M{"$set": set, "$setOnInsert": bson.M{"created_at": now}},
		opts,
	).Decode(&stored)
	if err != nil {
		return nil, err
	}
	return &stored, nil
}

// GetOrEmpty returns the profile or an empty (zero) profile when none exists, so
// callers can always merge without a nil check.
func (r *ApartmentProfileRepository) GetOrEmpty(ctx context.Context, ownerID, apartmentID bson.ObjectID) *models.ApartmentProfile {
	if p, err := r.GetByApartment(ctx, ownerID, apartmentID); err == nil {
		return p
	}
	return &models.ApartmentProfile{}
}

// DeleteByApartment removes the profile (cascade on apartment delete).
func (r *ApartmentProfileRepository) DeleteByApartment(ctx context.Context, ownerID, apartmentID bson.ObjectID) (int64, error) {
	res, err := r.coll.DeleteMany(ctx, bson.M{"owner_id": ownerID, "apartment_id": apartmentID})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}
