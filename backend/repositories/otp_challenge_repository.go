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

// OTPChallengeRepository stores the short-lived pending-register / pending-reset
// records that bridge OTP send → verify.
type OTPChallengeRepository struct {
	coll *mongo.Collection
}

func NewOTPChallengeRepository(db *mongo.Database) *OTPChallengeRepository {
	return &OTPChallengeRepository{coll: db.Collection("otp_challenges")}
}

func (r *OTPChallengeRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			// One live challenge per (phone, purpose); a re-request replaces it.
			Keys:    bson.D{{Key: "phone", Value: 1}, {Key: "purpose", Value: 1}},
			Options: options.Index().SetName("uniq_phone_purpose").SetUnique(true),
		},
		{
			// TTL: Mongo removes the doc once expires_at passes, so abandoned
			// challenges (unverified OTPs) self-clean.
			Keys:    bson.D{{Key: "expires_at", Value: 1}},
			Options: options.Index().SetName("ttl_expires_at").SetExpireAfterSeconds(0),
		},
	})
	return err
}

// Upsert replaces the challenge for (phone, purpose), so a fresh OTP request
// overwrites any prior pending record for the same phone + purpose.
func (r *OTPChallengeRepository) Upsert(ctx context.Context, c *models.OTPChallenge) error {
	c.CreatedAt = time.Now().UTC()
	_, err := r.coll.UpdateOne(ctx,
		bson.M{"phone": c.Phone, "purpose": c.Purpose},
		bson.M{"$set": bson.M{
			"phone":         c.Phone,
			"purpose":       c.Purpose,
			"ref":           c.Ref,
			"full_name":     c.FullName,
			"password_hash": c.PasswordHash,
			"created_at":    c.CreatedAt,
			"expires_at":    c.ExpiresAt,
		}},
		options.UpdateOne().SetUpsert(true),
	)
	return err
}

// Get returns the pending challenge for (phone, purpose), or ErrNotFound.
func (r *OTPChallengeRepository) Get(ctx context.Context, phone string, purpose models.OTPPurpose) (*models.OTPChallenge, error) {
	var c models.OTPChallenge
	err := r.coll.FindOne(ctx, bson.M{"phone": phone, "purpose": purpose}).Decode(&c)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// Delete removes the challenge for (phone, purpose) once it's been consumed.
func (r *OTPChallengeRepository) Delete(ctx context.Context, phone string, purpose models.OTPPurpose) error {
	_, err := r.coll.DeleteOne(ctx, bson.M{"phone": phone, "purpose": purpose})
	return err
}
