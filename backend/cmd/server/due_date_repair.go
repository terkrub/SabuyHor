package main

import (
	"context"
	"errors"
	"log"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// dueDateRepairMarker names this one-shot repair in the `migrations` collection.
const dueDateRepairMarker = "bill_due_month_repair_v1"

// repairBillDueMonths shifts existing UNPAID bills off the old "due next
// month" convention, ONCE.
//
// Old rule: a bill for period N fell due on dueDay of month N+1 — so bills
// issued 1 Aug for August were due 5 Sep. The owner's actual practice (and
// their lease text) is "จ่ายภายในวันที่ 5" — the coming 5th. New bills now use
// NextDueDate; this repair fixes the rows already written.
//
// Per the owner's explicit instruction, only the MONTH moves. The DAY is kept
// exactly as stored, because some tenants negotiated a different day and some
// admins hand-edited it — those day choices survive. Guard rails:
//   - Only bills whose due date sits in period-month+1 — the old formula's
//     signature — are touched. A due date an admin already moved elsewhere
//     (same-month, or a 2-month extension) doesn't match and is left alone.
//   - Only PENDING bills. Paid/void bills are history; rewriting their terms
//     would falsify what the tenant actually agreed to and paid against.
//   - Never creates a past due date: if pulling the month back would land
//     before today (e.g. a July-period bill due 5 Aug → 5 Jul), the bill is
//     skipped — otherwise it would instantly accrue weeks of penalty and
//     start daily LINE reminders.
func repairBillDueMonths(ctx context.Context, db *mongo.Database, now time.Time) (int, error) {
	migrations := db.Collection("migrations")

	_, err := migrations.InsertOne(ctx, bson.M{
		"_id":       dueDateRepairMarker,
		"ran_at":    time.Now().UTC(),
		"note":      "one-shot: pull pending bills' due MONTH back to the period month (day preserved)",
		"scheduled": false,
	})
	if err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return 0, nil // already run
		}
		return 0, err
	}

	n, rerr := applyDueMonthRepair(ctx, db, now)
	if rerr != nil {
		if _, derr := migrations.DeleteOne(ctx, bson.M{"_id": dueDateRepairMarker}); derr != nil {
			log.Printf("warning: could not release due-date-repair marker after failure: %v", derr)
		}
		return 0, rerr
	}
	return n, nil
}

func applyDueMonthRepair(ctx context.Context, db *mongo.Database, now time.Time) (int, error) {
	bkk, lerr := time.LoadLocation("Asia/Bangkok")
	if lerr != nil {
		bkk = time.FixedZone("ICT", 7*60*60)
	}
	nowBkk := now.In(bkk)
	todayStart := time.Date(nowBkk.Year(), nowBkk.Month(), nowBkk.Day(), 0, 0, 0, 0, bkk)

	bills := db.Collection("bills")
	cur, err := bills.Find(ctx,
		bson.M{"status": "pending", "due_date": bson.M{"$exists": true, "$ne": ""}},
		options.Find().SetProjection(bson.M{"due_date": 1, "month": 1, "year": 1, "bill_number": 1}),
	)
	if err != nil {
		return 0, err
	}
	defer func() { _ = cur.Close(ctx) }()

	total := 0
	for cur.Next(ctx) {
		var b struct {
			ID         bson.ObjectID `bson:"_id"`
			DueDate    string        `bson:"due_date"`
			Month      int           `bson:"month"`
			Year       int           `bson:"year"`
			BillNumber string        `bson:"bill_number"`
		}
		if derr := cur.Decode(&b); derr != nil {
			return total, derr
		}
		due, perr := time.ParseInLocation("2006-01-02", b.DueDate, bkk)
		if perr != nil || b.Month < 1 || b.Month > 12 {
			continue
		}

		// Old-formula signature: due sits in period-month+1.
		expMonth, expYear := b.Month+1, b.Year
		if expMonth > 12 {
			expMonth, expYear = 1, b.Year+1
		}
		if due.Year() != expYear || int(due.Month()) != expMonth {
			continue // admin moved it somewhere else — leave it alone
		}

		// Candidate: same DAY, period month. Clamp days that overflow the
		// shorter target month (e.g. an admin-set 31st → 28/29 Feb) instead
		// of letting time.Date roll into the next month.
		day := due.Day()
		if last := time.Date(b.Year, time.Month(b.Month)+1, 0, 0, 0, 0, 0, bkk).Day(); day > last {
			day = last
		}
		candidate := time.Date(b.Year, time.Month(b.Month), day, 0, 0, 0, 0, bkk)
		if candidate.Before(todayStart) {
			continue // would be instantly overdue — keep the later date
		}

		res, uerr := bills.UpdateByID(ctx, b.ID, bson.M{"$set": bson.M{
			"due_date":   candidate.Format("2006-01-02"),
			"updated_at": time.Now().UTC(),
		}})
		if uerr != nil {
			return total, uerr
		}
		if res.ModifiedCount > 0 {
			log.Printf("due-date repair: %s %s → %s", b.BillNumber, b.DueDate, candidate.Format("2006-01-02"))
			total++
		}
	}
	if cerr := cur.Err(); cerr != nil && !errors.Is(cerr, context.Canceled) {
		return total, cerr
	}
	return total, nil
}
