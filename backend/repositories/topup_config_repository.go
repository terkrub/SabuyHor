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

// TopupConfigRepository owns the single-row "config table" that defines the
// credit top-up packages and the receiving account.
type TopupConfigRepository struct {
	coll *mongo.Collection
}

func NewTopupConfigRepository(db *mongo.Database) *TopupConfigRepository {
	return &TopupConfigRepository{coll: db.Collection("topup_config")}
}

func (r *TopupConfigRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "key", Value: 1}},
		Options: options.Index().SetName("uniq_key").SetUnique(true),
	})
	return err
}

// EnsureSeed inserts the default config the first time the server runs. It never
// overwrites an existing row, so operator edits to packages / the receiving
// account survive restarts.
func (r *TopupConfigRepository) EnsureSeed(ctx context.Context) error {
	def := models.DefaultTopupConfig()
	def.UpdatedAt = time.Now().UTC()
	_, err := r.coll.UpdateOne(ctx,
		bson.M{"key": "default"},
		bson.M{"$setOnInsert": def},
		options.UpdateOne().SetUpsert(true),
	)
	return err
}

// Get returns the active config, falling back to the in-memory defaults if the
// row somehow isn't there yet (so the page still renders).
func (r *TopupConfigRepository) Get(ctx context.Context) (*models.TopupConfig, error) {
	var cfg models.TopupConfig
	err := r.coll.FindOne(ctx, bson.M{"key": "default"}).Decode(&cfg)
	if errors.Is(err, mongo.ErrNoDocuments) {
		def := models.DefaultTopupConfig()
		return &def, nil
	}
	if err != nil {
		return nil, err
	}
	return &cfg, nil
}

// Update writes the receiving account + packages (upserting the single row).
// Caller is responsible for validating the inputs.
func (r *TopupConfigRepository) Update(ctx context.Context, cfg *models.TopupConfig) error {
	_, err := r.coll.UpdateOne(ctx,
		bson.M{"key": "default"},
		bson.M{"$set": bson.M{
			"key":                    "default",
			"receiving_promptpay_id": cfg.ReceivingPromptPayID,
			"receiving_name":         cfg.ReceivingName,
			"receiving_qr_data_url":  cfg.ReceivingQRDataURL,
			"packages":               cfg.Packages,
			"updated_at":             time.Now().UTC(),
		}},
		options.UpdateOne().SetUpsert(true),
	)
	return err
}
