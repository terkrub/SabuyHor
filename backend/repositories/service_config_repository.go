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

// ServiceConfigRepository owns the single-row config table for per-action credit
// charges (bill creation, LINE send). Mirrors TopupConfigRepository.
type ServiceConfigRepository struct {
	coll *mongo.Collection
}

func NewServiceConfigRepository(db *mongo.Database) *ServiceConfigRepository {
	return &ServiceConfigRepository{coll: db.Collection("service_config")}
}

func (r *ServiceConfigRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "key", Value: 1}},
		Options: options.Index().SetName("uniq_key").SetUnique(true),
	})
	return err
}

// EnsureSeed inserts the defaults on first run; never overwrites operator edits.
func (r *ServiceConfigRepository) EnsureSeed(ctx context.Context) error {
	def := models.DefaultServiceConfig()
	def.UpdatedAt = time.Now().UTC()
	if _, err := r.coll.UpdateOne(ctx,
		bson.M{"key": "default"},
		bson.M{"$setOnInsert": def},
		options.UpdateOne().SetUpsert(true),
	); err != nil {
		return err
	}
	// Backfill the free-credit policy onto a row created before these fields
	// existed. Without this, an already-seeded deployment decodes free_credits=0
	// and every new sign-up would silently get zero free credits — a regression
	// from the previous starter-credit behaviour. Only fills when absent, so it
	// never clobbers an operator who has since set the policy to 0.
	_, err := r.coll.UpdateOne(ctx,
		bson.M{"key": "default", "free_credits": bson.M{"$exists": false}},
		bson.M{"$set": bson.M{
			"free_credits":            def.FreeCredits,
			"free_credits_valid_days": def.FreeCreditsValidDays,
		}},
	)
	return err
}

// Get returns the active config, falling back to in-memory defaults if the row
// isn't present yet (so charging never blocks on a missing config).
func (r *ServiceConfigRepository) Get(ctx context.Context) (*models.ServiceConfig, error) {
	var cfg models.ServiceConfig
	err := r.coll.FindOne(ctx, bson.M{"key": "default"}).Decode(&cfg)
	if errors.Is(err, mongo.ErrNoDocuments) {
		def := models.DefaultServiceConfig()
		return &def, nil
	}
	if err != nil {
		return nil, err
	}
	return &cfg, nil
}

// Update writes the charge values (upserting the single row).
func (r *ServiceConfigRepository) Update(ctx context.Context, cfg *models.ServiceConfig) error {
	cfg.Sanitize()
	_, err := r.coll.UpdateOne(ctx,
		bson.M{"key": "default"},
		bson.M{"$set": bson.M{
			"key":                       "default",
			"bill_charge":               cfg.BillCharge,
			"line_send_charge":          cfg.LineSendCharge,
			"line_send_verified_charge": cfg.LineSendVerifiedCharge,
			"free_credits":              cfg.FreeCredits,
			"free_credits_valid_days":   cfg.FreeCreditsValidDays,
			"updated_at":                time.Now().UTC(),
		}},
		options.UpdateOne().SetUpsert(true),
	)
	return err
}
