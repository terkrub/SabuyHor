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

type BillReminderRepository struct {
	coll *mongo.Collection
}

func NewBillReminderRepository(db *mongo.Database) *BillReminderRepository {
	return &BillReminderRepository{coll: db.Collection("bill_reminders")}
}

// EnsureIndexes creates the dedup unique index and a query index for
// per-apartment lookups. The unique (bill_id, sent_on_day) is what
// makes the worker safe to run multiple times in the same day.
func (r *BillReminderRepository) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{
				{Key: "bill_id", Value: 1},
				{Key: "sent_on_day", Value: 1},
			},
			Options: options.Index().
				SetName("bill_day_unique").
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

// Record inserts a reminder row. Returns true if the row was actually
// written (i.e., we're the first sender for this bill today). Returns
// false WITHOUT an error when the unique index rejects the insert —
// that means another sweep beat us to it, which is safe and expected.
func (r *BillReminderRepository) Record(
	ctx context.Context, rem *models.BillReminder,
) (bool, error) {
	rem.CreatedAt = time.Now().UTC()
	_, err := r.coll.InsertOne(ctx, rem)
	if err != nil {
		// E11000 duplicate key on (bill_id, sent_on_day) is the
		// expected "already sent today" path — collapse to false.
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

// HasSentOnDay returns true if a reminder for this bill has already
// been recorded for the given calendar day. Cheap pre-check the
// worker uses to skip building messages it can't send.
func (r *BillReminderRepository) HasSentOnDay(
	ctx context.Context, billID bson.ObjectID, day string,
) (bool, error) {
	err := r.coll.FindOne(ctx, bson.M{
		"bill_id":     billID,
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

// DeleteByApartment removes every reminder row for an apartment.
// Called from the apartment cascade-delete path so we don't leave
// orphan ledger entries behind.
func (r *BillReminderRepository) DeleteByApartment(
	ctx context.Context, apartmentID bson.ObjectID,
) (int64, error) {
	res, err := r.coll.DeleteMany(ctx, bson.M{"apartment_id": apartmentID})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}
