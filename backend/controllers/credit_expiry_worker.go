package controllers

import (
	"context"
	"log"
	"time"

	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// maxExpirePerTick bounds one sweep so a large backlog can't hold a single tick
// open indefinitely; the remainder is caught on the next tick.
const maxExpirePerTick = 500

// CreditExpiryWorker proactively expires free/promo credits the moment their
// validity has passed — it does NOT wait for the user's next spend. Each swept
// wallet is zeroed atomically and gets an "expire" ledger row, so the balance,
// the credit history, and the admin dashboard all reflect reality right away.
//
// Idempotent + safe to call frequently: ExpireFreeCredits only matches wallets
// with free_credits > 0 AND a past, non-null expiry, and clears both in one
// atomic FindOneAndUpdate — so a wallet is expired exactly once (a never-expiring
// wallet, expiry null, is never touched). Tick(ctx) is the single entry point;
// call it from a ticker in main.go.
type CreditExpiryWorker struct {
	Users     *repositories.UserRepository
	CreditsTx *repositories.CreditTransactionRepository
}

// Tick runs one expiry sweep. ctx is the per-tick deadline.
func (w *CreditExpiryWorker) Tick(ctx context.Context) {
	if w == nil || w.Users == nil {
		return
	}
	// Zero the expired wallets FIRST (atomic, returns the pre-image amounts), then
	// write the ledger rows. Order matters: a wallet that's been zeroed no longer
	// matches the sweep filter, so it can never be double-counted — at worst a
	// crash between the two steps drops an audit row (logged), never the reverse.
	expired, err := w.Users.ExpireFreeCredits(ctx, time.Now().UTC(), maxExpirePerTick)
	if err != nil {
		log.Printf("credit expiry sweep error: %v", err)
		// Fall through: record whatever was already returned before the error.
	}
	if len(expired) == 0 {
		return
	}
	for _, e := range expired {
		if w.CreditsTx == nil {
			break
		}
		// BalanceAfter is a point-in-time snapshot from the atomic zeroing; a
		// concurrent top-up/spend on the same user in the (sub-second) gap before
		// this row is written could make the recorded running balance slightly
		// stale. This is the same non-transactional-ledger property the top-up path
		// has; the actual wallet balance is always correct, only this audit column.
		if recErr := w.CreditsTx.Record(ctx, &models.CreditTransaction{
			UserID:       e.UserID,
			Type:         models.CreditTxTypeExpire,
			Amount:       -e.Amount,
			BalanceAfter: e.BalanceAfter,
			Reason:       "เครดิตฟรีหมดอายุ",
		}); recErr != nil {
			log.Printf("credit expiry ledger record failed: user=%s amount=%d err=%v",
				e.UserID.Hex(), e.Amount, recErr)
		}
	}
	log.Printf("credit expiry sweep: expired %d free wallet(s)", len(expired))
}
