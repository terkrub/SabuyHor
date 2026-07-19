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

// financeRepairMarker names this one-shot repair in the `migrations` collection.
// Bump the suffix only if the repair itself needs to run again for a new reason.
const financeRepairMarker = "finance_entry_paid_repair_v1"

// repairPaidBillFinanceEntries fixes ledger entries that drifted out of sync
// with their bill, ONCE.
//
// The drift: every owner-facing path that closes a bill (bill MarkPaid, slip
// manual-approve, penalty settle) also syncs the bill's FinanceEntry to "paid".
// The auto-verify slip path did not — SlipVerifier had no Finance repository —
// so a slip that verified successfully closed the bill while its ledger entry
// stayed "pending". The bill showed as paid in bill history but the money never
// appeared as income on the finance page. SlipVerifier.syncFinancePaid stops new
// drift; this repairs rows that already drifted.
//
// WHY ONE-SHOT AND NOT AN EVERY-BOOT ENFORCER: "entry pending behind a paid
// bill" is not exclusively a drift signature — it is also exactly what an owner
// produces deliberately. FinanceController.Update accepts a status change on any
// entry with no bill_id guard, and the finance page exposes that control on
// every row. So an owner who marks an entry back to ค้างชำระ (transfer reversed,
// slip forged, wrong month) is writing the same state this repair "fixes". An
// unconditional re-run would silently revert that correction on every restart,
// forever, with no audit trail — and re-applying it would be futile. Running
// once, recording a marker, and never touching the collection again keeps the
// owner's ledger theirs.
func repairPaidBillFinanceEntries(ctx context.Context, db *mongo.Database) (int, error) {
	migrations := db.Collection("migrations")

	// Claim the run atomically: insert-if-absent on a fixed _id. A duplicate-key
	// error means a previous boot (or a concurrent instance) already did it.
	_, err := migrations.InsertOne(ctx, bson.M{
		"_id":       financeRepairMarker,
		"ran_at":    time.Now().UTC(),
		"note":      "one-shot: mark ledger entries paid to match their already-paid bill",
		"scheduled": false,
	})
	if err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return 0, nil // already run — nothing to do, ever again
		}
		return 0, err
	}

	n, rerr := applyFinanceRepair(ctx, db)
	if rerr != nil {
		// Release the claim so the next boot can retry a repair that never ran.
		if _, derr := migrations.DeleteOne(ctx, bson.M{"_id": financeRepairMarker}); derr != nil {
			log.Printf("warning: could not release finance-repair marker after failure: %v", derr)
		}
		return 0, rerr
	}
	return n, nil
}

// applyFinanceRepair does the actual work: find bills that are paid and carry a
// ledger link, then mark those ledger entries paid. Batched so a large estate
// never builds one oversized $in list.
func applyFinanceRepair(ctx context.Context, db *mongo.Database) (int, error) {
	bills := db.Collection("bills")
	finance := db.Collection("finance_entries")

	// Projection keeps this cheap — bills embed line items and template snapshots.
	cur, err := bills.Find(ctx,
		bson.M{
			"status":           "paid",
			"finance_entry_id": bson.M{"$exists": true, "$ne": nil},
		},
		options.Find().SetProjection(bson.M{"finance_entry_id": 1}),
	)
	if err != nil {
		return 0, err
	}
	defer func() { _ = cur.Close(ctx) }()

	const batchSize = 500
	batch := make([]bson.ObjectID, 0, batchSize)
	total := 0

	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		// The "status": "pending" guard means the count reports rows actually
		// repaired rather than rows that were already correct. updated_at is
		// bumped so the change is visible in the row's own history.
		res, uerr := finance.UpdateMany(ctx,
			bson.M{"_id": bson.M{"$in": batch}, "status": "pending"},
			bson.M{"$set": bson.M{"status": "paid", "updated_at": time.Now().UTC()}},
		)
		if uerr != nil {
			return uerr
		}
		if res.ModifiedCount > 0 {
			// Name the rows so the change is auditable after the fact.
			log.Printf("finance-entry repair: marked paid %v", batch)
		}
		total += int(res.ModifiedCount)
		batch = batch[:0]
		return nil
	}

	for cur.Next(ctx) {
		var row struct {
			FinanceEntryID bson.ObjectID `bson:"finance_entry_id"`
		}
		if derr := cur.Decode(&row); derr != nil {
			return total, derr
		}
		if row.FinanceEntryID.IsZero() {
			continue
		}
		batch = append(batch, row.FinanceEntryID)
		if len(batch) >= batchSize {
			if ferr := flush(); ferr != nil {
				return total, ferr
			}
		}
	}
	if cerr := cur.Err(); cerr != nil && !errors.Is(cerr, context.Canceled) {
		return total, cerr
	}
	if ferr := flush(); ferr != nil {
		return total, ferr
	}
	return total, nil
}
