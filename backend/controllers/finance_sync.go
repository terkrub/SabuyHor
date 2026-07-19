package controllers

import (
	"context"
	"log"
	"math"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// ─── Bill → ledger mirroring ────────────────────────────────────────────────
//
// A bill and its FinanceEntry are two records of the same money, and keeping
// them honest has bitten us twice:
//
//  1. the auto-verify slip path closed bills without touching the ledger at
//     all, so payments showed as paid in bill history but never as income;
//  2. NO path ever updated the entry's Amount at payment time, so a late
//     penalty the tenant actually paid was silently dropped from income —
//     a 500 bill paid at 800 with a 300 penalty booked only 500.
//
// Everything that moves a bill's payment state routes through here so the two
// records can't drift again.

// financeBilledAmount returns what the ledger should record for a bill, in
// whole THB: the amount actually OWED including any late penalty, not the
// original bill face value.
//
// Resolution order mirrors effectiveExpectedTotal in slip_match.go:
//   - ExpectedTotal, once locked, is the authoritative figure — it froze
//     grandTotal + penalty at the instant the first payment landed, so the
//     tenant is never chased for penalty that accrued afterwards.
//   - PenaltyWaived means a human decided the late fee is forgiven; the ledger
//     must agree, otherwise it books income that will never arrive.
//   - Otherwise: grandTotal plus the penalty accrued as of `now`.
func financeBilledAmount(b *models.Bill, now time.Time) int64 {
	if b == nil {
		return 0
	}
	if b.ExpectedTotal > 0 {
		return int64(math.Round(b.ExpectedTotal))
	}
	if b.PenaltyWaived {
		return int64(math.Round(b.GrandTotal))
	}
	_, penalty := helpers.ComputePenalty(b.DueDate, b.PenaltyPerDay, b.PenaltyEnabled, now)
	return int64(math.Round(b.GrandTotal + penalty))
}

// syncBillFinance mirrors a bill's CURRENT payment state into its ledger entry.
// Safe to call after any operation that changes payment state; a bill with no
// linked entry (older rows) or a nil repository is a no-op.
//
// Best-effort by design: the bill is the authoritative record of what the
// tenant owes, so a ledger hiccup is logged rather than allowed to fail a
// payment. The startup repair and this function together are what keep the two
// in agreement.
func syncBillFinance(
	ctx context.Context,
	finance *repositories.FinanceRepository,
	ownerID bson.ObjectID,
	b *models.Bill,
	now time.Time,
) {
	if finance == nil || b == nil || b.FinanceEntryID == nil {
		return
	}

	billed := financeBilledAmount(b, now)
	received := int64(math.Round(b.PaidAmount))

	set := bson.M{
		// Amount tracks what is owed INCLUDING penalty — see financeBilledAmount.
		"amount": billed,
		// ReceivedAmount makes partial payments visible. Without it, a tenant who
		// paid 500 of 800 showed as a plain "pending 800" and the 500 that
		// actually arrived appeared nowhere in accounting.
		"received_amount": received,
	}

	if b.Status == models.BillStatusPaid {
		set["status"] = models.FinanceStatusPaid
		// A bill can be marked paid by hand without any tracked payment; the
		// ledger should still show the full amount as received rather than 0.
		if received == 0 {
			set["received_amount"] = billed
		}
	} else {
		set["status"] = models.FinanceStatusPending
	}

	if _, err := finance.UpdateOwned(ctx, ownerID, *b.FinanceEntryID, set); err != nil {
		log.Printf("finance sync error bill=%s entry=%s: %v",
			b.ID.Hex(), b.FinanceEntryID.Hex(), err)
	}
}
