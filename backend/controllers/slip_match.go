package controllers

import (
	"math"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// slipMatchAction enumerates the four outcomes of trying to apply a
// slip amount to a single pending bill. Kept here next to the helper
// so callers (live verifier + dry-run + future tooling) can share
// the exact same decision tree.
type slipMatchAction string

const (
	// slipMatchSkip — slip doesn't fit this bill at all. Caller
	// should try the next bill or fall through to multi-bill
	// matching. Wraps the case "slip is bigger than residual AND
	// doesn't equal any special target."
	slipMatchSkip slipMatchAction = "skip"

	// slipMatchComplete — slip's amount equals residual exactly.
	// Bill flips to paid; this is the standard "tenant paid in full"
	// outcome and ALSO the "second slip finishing partial payment"
	// outcome (they're mathematically the same).
	//
	// Note: there is intentionally NO auto-waive case here. A tenant
	// who pays only grandTotal while a penalty is outstanding gets
	// classified as PARTIAL — the system never silently forgives a
	// fine. Waivers are an explicit admin action via
	// PATCH /bills/{id}/waive-penalty.
	slipMatchComplete slipMatchAction = "complete"

	// slipMatchPartial — slip is positive and STRICTLY less than the
	// residual. We credit it and leave the bill pending. expected_total
	// gets locked on this path so the penalty stops growing during the
	// partial-payment window.
	slipMatchPartial slipMatchAction = "partial"
)

// slipMatchOutcome is the decision + the numbers needed to apply it.
type slipMatchOutcome struct {
	Action         slipMatchAction
	AmountCredited float64                  // what to add to paid_amount
	LockExpected   float64                  // what to lock into expected_total (0 = leave)
	MarkPaid       bool                     // status → paid
	Payment        repositories.BillPayment // ready to pass to bill repo
}

// effectiveExpectedTotal returns the target the slip must cover for
// this bill, considering whether expected_total is locked from a
// prior partial payment.
func effectiveExpectedTotal(b *models.Bill, currentPenalty float64) float64 {
	if b.ExpectedTotal > 0 {
		return b.ExpectedTotal
	}
	return b.GrandTotal + currentPenalty
}

// effectiveResidual returns "how much more does the tenant owe on
// this bill?" — what a single slip must equal to close the bill, or
// what cumulative payments must reach.
func effectiveResidual(b *models.Bill, currentPenalty float64) float64 {
	return effectiveExpectedTotal(b, currentPenalty) - b.PaidAmount
}

// approxEq compares THB amounts with a 1-satang tolerance. Matches
// the existing slip_verifier convention.
func approxEq(a, b float64) bool {
	return math.Abs(a-b) < 0.01
}

// cumulativeWindow finds a CONTIGUOUS run of pending bills whose residuals sum
// exactly to `amount` — the "tenant paid two months with one slip" case. Bills
// are expected oldest-first. Returns an inclusive [start, end] index range.
//
// Bills that already carry a partial payment BREAK the run: their math is
// ambiguous, so the window restarts after them.
//
// Returning `start` — not just `end` — is the whole point. The previous
// inlined version tracked only the running sum, restarting it at a
// partially-paid bill, but then applied payment from index 0. A bill excluded
// from the sum was therefore closed by money that never covered it: with
// B0(residual 3000, partially paid) B1(1200) B2(800), a 2000 THB slip summed
// B1+B2 == 2000 and then marked B0, B1 AND B2 paid — closing 5000 THB of debt
// with 2000 THB.
//
// Overshooting abandons the cumulative strategy entirely (rather than starting
// a fresh window), preserving the original conservative behaviour: closing
// fewer bills automatically is always the safer error.
func cumulativeWindow(
	oldest []models.Bill,
	penaltyByID map[bson.ObjectID]float64,
	amount float64,
) (start int, end int, ok bool) {
	sum := 0.0
	start = 0
	for i := range oldest {
		b := oldest[i]
		if b.PaidAmount > 0 {
			sum = 0
			start = i + 1
			continue
		}
		sum += effectiveResidual(&b, penaltyByID[b.ID])
		if approxEq(sum, amount) {
			return start, i, true
		}
		if sum > amount+0.01 {
			return 0, 0, false // overshot — no clean cumulative match
		}
	}
	return 0, 0, false
}

// billPenaltyNow computes a bill's CURRENT late fee through the same
// fallback chain every tenant-facing surface uses (resolveBillPenaltyTerms:
// bill snapshot first, apartment settings for legacy/empty snapshots).
// The slip pipeline must price the debt exactly like the bill card and the
// AI do — computing from raw snapshot fields made a base+penalty payment on
// a legacy bill read as an OVERPAY of exactly the penalty.
func billPenaltyNow(b *models.Bill, apt *models.Apartment, now time.Time) float64 {
	due, perDay, enabled := resolveBillPenaltyTerms(b, apt)
	_, p := helpers.ComputePenalty(due, perDay, enabled, now)
	return p
}

// totalPendingResidual sums what the room still owes across ALL its pending
// bills (penalties included, partial payments subtracted). When a slip
// EXCEEDS this, the tenant overpaid: there is no ambiguity about which bills
// the money covers — it covers all of them — so the overpay strategy may
// close everything and record the surplus. Any amount at or below the total
// stays with the exact/cumulative/partial strategies.
func totalPendingResidual(
	oldest []models.Bill,
	penaltyByID map[bson.ObjectID]float64,
) float64 {
	sum := 0.0
	for i := range oldest {
		r := effectiveResidual(&oldest[i], penaltyByID[oldest[i].ID])
		if r > 0 {
			sum += r
		}
	}
	return sum
}

// decideSlipMatch is the pure decision: given a slip amount, a bill,
// and the bill's current penalty, what should we do? No side effects.
// Caller is responsible for any persistence.
//
// Decision order matters — we test the more-specific cases first so
// a "complete" win doesn't get downgraded to "partial":
//
//  1. complete — slipAmount == residual (covers both "one full slip"
//     including penalty AND "second slip finishing partial pay")
//  2. partial  — 0 < slipAmount < residual (covers the "tenant paid
//     only grandTotal while penalty was owed" case — they paid the
//     base, the penalty becomes the residual, and a human admin
//     decides whether to chase it or waive it)
//  3. skip     — anything else (slip too big, zero, or NaN)
func decideSlipMatch(
	b *models.Bill, slipAmount, currentPenalty float64,
) slipMatchOutcome {
	if slipAmount <= 0 {
		return slipMatchOutcome{Action: slipMatchSkip}
	}
	expected := effectiveExpectedTotal(b, currentPenalty)
	residual := expected - b.PaidAmount

	// Case 1 — exact residual. Most common path.
	if approxEq(slipAmount, residual) {
		return slipMatchOutcome{
			Action:         slipMatchComplete,
			AmountCredited: residual,
			LockExpected:   expected,
			MarkPaid:       true,
			Payment: repositories.BillPayment{
				AmountToCredit:    residual,
				LockExpectedTotal: expected,
				MarkPaid:          true,
			},
		}
	}

	// Case 2 — partial. Strictly less than residual. This is also
	// where a tenant who paid only grandTotal (while a penalty was
	// outstanding) lands — they paid less than expected, so the
	// system records a partial credit and the late fee remains
	// owed until an admin either collects it or waives it.
	if slipAmount < residual-0.01 {
		return slipMatchOutcome{
			Action:         slipMatchPartial,
			AmountCredited: slipAmount,
			LockExpected:   expected,
			MarkPaid:       false,
			Payment: repositories.BillPayment{
				AmountToCredit:    slipAmount,
				LockExpectedTotal: expected,
				MarkPaid:          false,
			},
		}
	}

	// Case 3 — slipAmount > residual + tolerance. Skip; let the
	// caller try the next bill or multi-bill matching.
	return slipMatchOutcome{Action: slipMatchSkip}
}

// annotateBillResidual fills in the computed Residual field before
// serializing to JSON. Cheap pure function — frontend doesn't have
// to re-derive what's left to pay.
func annotateBillResidual(b *models.Bill, currentPenalty float64) {
	if b == nil {
		return
	}
	if b.Status != models.BillStatusPending {
		b.Residual = 0
		return
	}
	r := effectiveResidual(b, currentPenalty)
	if r < 0 {
		r = 0
	}
	b.Residual = r
}
