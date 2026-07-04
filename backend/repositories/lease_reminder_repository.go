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

// LeaseReminderRepository is the dedup ledger for contract-end LINE pushes —
// exact mirror of BillReminderRepository with (contract_id, sent_on_day) as
// the uniqueness key.
type LeaseReminderRepository struct {
	coll *mongo.Collection
}

func NewLeaseReminderRepository(db *mongo.Database) *LeaseReminderRepository {
	return &LeaseReminderRepository{coll: db.Collection("lease_reminders")}
}

func (r *LeaseReminderRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{
				{Key: "contract_id", Value: 1},
				{Key: "sent_on_day", Value: 1},
			},
			Options: options.Index().
				SetName("contract_day_unique").
				SetUnique(true),
		},
		{
			Keys: bson.D{
				{Key: "apartment_id", Value: 1},
				{Key: "created_at", Value: -1},
			},
			Options: options.Index().SetName("apt_recent"),
		},
	})
	return err
}

// Record inserts a reminder row. Returns true when we own today's slot;
// false without error when the unique index says another sweep already sent.
func (r *LeaseReminderRepository) Record(
	ctx context.Context, rem *models.LeaseReminder,
) (bool, error) {
	rem.CreatedAt = time.Now().UTC()
	_, err := r.coll.InsertOne(ctx, rem)
	if err != nil {
		var we mongo.WriteException
		if errors.As(err, &we) {
			for _, e := range we.WriteErrors {
				if e.Code == 11000 {
					return false, nil
				}
			}
		}
		return false, err
	}
	return true, nil
}

// HasSentOnDay is the cheap pre-check before building a message.
func (r *LeaseReminderRepository) HasSentOnDay(
	ctx context.Context, contractID bson.ObjectID, day string,
) (bool, error) {
	err := r.coll.FindOne(ctx, bson.M{
		"contract_id": contractID,
		"sent_on_day": day,
	}).Err()
	if errors.Is(err, mongo.ErrNoDocuments) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// DeleteByApartment removes every reminder row for an apartment (cascade).
func (r *LeaseReminderRepository) DeleteByApartment(
	ctx context.Context, apartmentID bson.ObjectID,
) (int64, error) {
	res, err := r.coll.DeleteMany(ctx, bson.M{"apartment_id": apartmentID})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}
