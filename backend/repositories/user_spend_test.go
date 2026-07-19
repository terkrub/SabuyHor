package repositories

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/joho/godotenv"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"sabuyhor/backend/models"
)

// spendTestDB spins up a throwaway database against DB_URI, skipping cleanly
// when Mongo is unavailable (safe in CI). Mirrors bill_repository_index_test.go.
// sanitizeDBName maps a Go test name to something Mongo accepts as a database
// name (no /\. "$*<>:|? and 63 bytes max).
func sanitizeDBName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := b.String()
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

func spendTestDB(t *testing.T) (*mongo.Database, context.Context) {
	t.Helper()
	_ = godotenv.Load("../.env")
	uri := os.Getenv("DB_URI")
	if uri == "" {
		t.Skip("DB_URI not set — skipping Mongo integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	t.Cleanup(cancel)
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Skipf("cannot connect to mongo: %v", err)
	}
	t.Cleanup(func() { _ = client.Disconnect(context.Background()) })
	if err := client.Ping(ctx, nil); err != nil {
		t.Skipf("cannot ping mongo: %v", err)
	}
	// ONE DATABASE PER TEST. ExpireFreeCredits is a GLOBAL sweep over the users
	// collection — it is not scoped to a user — so a shared database let one
	// test's sweep consume another test's rows. That produced a real, if rare,
	// cross-test failure ("sweep must account the full 100 lapsed credits, got
	// []" alongside "bad sweep result" in the other test). Deriving the name
	// from t.Name() makes the isolation structural rather than dependent on
	// Go's test ordering.
	db := client.Database("sabaihor_spendtest_" + sanitizeDBName(t.Name()))
	_ = db.Drop(ctx)
	t.Cleanup(func() {
		dropCtx, c := context.WithTimeout(context.Background(), 10*time.Second)
		defer c()
		_ = db.Drop(dropCtx)
	})
	return db, ctx
}

func newSpendUser(t *testing.T, repo *UserRepository, ctx context.Context, u *models.User) {
	t.Helper()
	if err := repo.Create(ctx, u); err != nil {
		t.Fatalf("create user: %v", err)
	}
}

// TestSpendCreditsFreeFirst verifies spend draws the free wallet before the paid
// wallet, splits across both when needed, honours expiry, and enforces the guard.
func TestSpendCreditsFreeFirst(t *testing.T) {
	db, ctx := spendTestDB(t)
	repo := NewUserRepository(db)
	now := time.Date(2026, 7, 12, 10, 0, 0, 0, time.UTC)
	future := now.Add(24 * time.Hour)
	past := now.Add(-time.Hour)

	t.Run("free-only spend leaves paid untouched", func(t *testing.T) {
		u := &models.User{Phone: "+6680a", Credits: 50, FreeCredits: 100, FreeCreditsExpireAt: &future}
		newSpendUser(t, repo, ctx, u)
		res, err := repo.SpendCredits(ctx, u.ID, 30, now)
		if err != nil {
			t.Fatalf("spend: %v", err)
		}
		if res.FreeSpent != 30 || res.PaidSpent != 0 || res.TotalAfter != 120 {
			t.Fatalf("got free=%d paid=%d total=%d, want 30/0/120", res.FreeSpent, res.PaidSpent, res.TotalAfter)
		}
		got, _ := repo.FindByObjectID(ctx, u.ID)
		if got.FreeCredits != 70 || got.Credits != 50 {
			t.Fatalf("stored free=%d paid=%d, want 70/50", got.FreeCredits, got.Credits)
		}
	})

	t.Run("spend spills from free into paid", func(t *testing.T) {
		u := &models.User{Phone: "+6680b", Credits: 50, FreeCredits: 20, FreeCreditsExpireAt: &future}
		newSpendUser(t, repo, ctx, u)
		res, err := repo.SpendCredits(ctx, u.ID, 30, now)
		if err != nil {
			t.Fatalf("spend: %v", err)
		}
		if res.FreeSpent != 20 || res.PaidSpent != 10 || res.TotalAfter != 40 {
			t.Fatalf("got free=%d paid=%d total=%d, want 20/10/40", res.FreeSpent, res.PaidSpent, res.TotalAfter)
		}
		got, _ := repo.FindByObjectID(ctx, u.ID)
		if got.FreeCredits != 0 || got.Credits != 40 {
			t.Fatalf("stored free=%d paid=%d, want 0/40", got.FreeCredits, got.Credits)
		}
		// The stale expiry must be cleared once the free wallet hits 0.
		if got.FreeCreditsExpireAt != nil {
			t.Fatalf("expiry should be cleared when free wallet empties, got %v", got.FreeCreditsExpireAt)
		}
	})

	t.Run("expired free is ignored by spend and left intact for the sweep", func(t *testing.T) {
		u := &models.User{Phone: "+6680c", Credits: 50, FreeCredits: 100, FreeCreditsExpireAt: &past}
		newSpendUser(t, repo, ctx, u)
		res, err := repo.SpendCredits(ctx, u.ID, 30, now)
		if err != nil {
			t.Fatalf("spend: %v", err)
		}
		if res.FreeSpent != 0 || res.PaidSpent != 30 || res.TotalAfter != 20 {
			t.Fatalf("got free=%d paid=%d total=%d, want 0/30/20", res.FreeSpent, res.PaidSpent, res.TotalAfter)
		}
		got, _ := repo.FindByObjectID(ctx, u.ID)
		// The spend must NOT touch the expired free wallet — the sweep owns removing
		// it (with an "expire" ledger row), so it stays intact + still expired here.
		if got.FreeCredits != 100 || got.Credits != 20 {
			t.Fatalf("expired free must be left for the sweep: free=%d paid=%d, want 100/20", got.FreeCredits, got.Credits)
		}
		if got.FreeCreditsExpireAt == nil || !got.FreeCreditsExpireAt.Equal(past) {
			t.Fatalf("expired-but-intact wallet must keep its (past) expiry so the sweep finds it, got %v", got.FreeCreditsExpireAt)
		}
		// Confirm the sweep then removes it and reports the full amount for the ledger.
		cleared, err := repo.ExpireFreeCredits(ctx, now, 0)
		if err != nil {
			t.Fatalf("sweep: %v", err)
		}
		if len(cleared) != 1 || cleared[0].UserID != u.ID || cleared[0].Amount != 100 {
			t.Fatalf("sweep must account the full 100 lapsed credits, got %+v", cleared)
		}
	})

	t.Run("insufficient total is rejected atomically", func(t *testing.T) {
		u := &models.User{Phone: "+6680d", Credits: 5, FreeCredits: 10, FreeCreditsExpireAt: &future}
		newSpendUser(t, repo, ctx, u)
		_, err := repo.SpendCredits(ctx, u.ID, 20, now)
		if err != ErrInsufficientCredit {
			t.Fatalf("want ErrInsufficientCredit, got %v", err)
		}
		got, _ := repo.FindByObjectID(ctx, u.ID)
		if got.FreeCredits != 10 || got.Credits != 5 {
			t.Fatalf("balances must be untouched on rejection: free=%d paid=%d", got.FreeCredits, got.Credits)
		}
	})
}

// TestSpendCreditsConcurrent hammers one user with parallel spends and asserts
// the atomic guard never lets total spend exceed the starting balance.
func TestSpendCreditsConcurrent(t *testing.T) {
	db, ctx := spendTestDB(t)
	repo := NewUserRepository(db)
	now := time.Now().UTC()
	future := now.Add(24 * time.Hour)

	// 30 total spendable (10 free + 20 paid); 30 workers each try to spend 1.
	u := &models.User{Phone: "+6680race", Credits: 20, FreeCredits: 10, FreeCreditsExpireAt: &future}
	newSpendUser(t, repo, ctx, u)

	const workers = 30
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := repo.SpendCredits(ctx, u.ID, 1, now); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if ok != 30 {
		t.Fatalf("expected exactly 30 successful spends, got %d", ok)
	}
	got, _ := repo.FindByObjectID(ctx, u.ID)
	if got.TotalSpendable(now) != 0 || got.Credits != 0 || got.FreeCredits != 0 {
		t.Fatalf("wallet must be fully drained, got free=%d paid=%d", got.FreeCredits, got.Credits)
	}
}

// TestRefundSpendToOriginalWallets verifies an unwind restores each portion to
// its ORIGINAL wallet, and that an already-expired free portion is NOT resurrected.
func TestRefundSpendToOriginalWallets(t *testing.T) {
	db, ctx := spendTestDB(t)
	repo := NewUserRepository(db)
	now := time.Date(2026, 7, 12, 10, 0, 0, 0, time.UTC)
	future := now.Add(24 * time.Hour)

	t.Run("free portion refunds back to free with its expiry", func(t *testing.T) {
		u := &models.User{Phone: "+6680rf", Credits: 50, FreeCredits: 20, FreeCreditsExpireAt: &future}
		newSpendUser(t, repo, ctx, u)
		// Spend 30 → 20 free + 10 paid; free wallet empties, expiry cleared.
		spend, err := repo.SpendCredits(ctx, u.ID, 30, now)
		if err != nil {
			t.Fatalf("spend: %v", err)
		}
		// Now unwind exactly that split.
		if err := repo.RefundSpend(ctx, u.ID, spend.FreeSpent, spend.PaidSpent, spend.FreeExpireAt, now); err != nil {
			t.Fatalf("refund: %v", err)
		}
		got, _ := repo.FindByObjectID(ctx, u.ID)
		if got.FreeCredits != 20 || got.Credits != 50 {
			t.Fatalf("refund landed wrong: free=%d paid=%d, want 20/50", got.FreeCredits, got.Credits)
		}
		if got.FreeCreditsExpireAt == nil || !got.FreeCreditsExpireAt.Equal(future) {
			t.Fatalf("original expiry not restored, got %v", got.FreeCreditsExpireAt)
		}
	})

	t.Run("already-expired free portion is NOT resurrected", func(t *testing.T) {
		u := &models.User{Phone: "+6680rx", Credits: 50, FreeCredits: 20, FreeCreditsExpireAt: &future}
		newSpendUser(t, repo, ctx, u)
		spend, err := repo.SpendCredits(ctx, u.ID, 30, now) // 20 free + 10 paid
		if err != nil {
			t.Fatalf("spend: %v", err)
		}
		// Refund happens AFTER the free expiry has passed → free portion dropped,
		// only the paid portion is restored.
		afterExpiry := future.Add(time.Hour)
		if err := repo.RefundSpend(ctx, u.ID, spend.FreeSpent, spend.PaidSpent, spend.FreeExpireAt, afterExpiry); err != nil {
			t.Fatalf("refund: %v", err)
		}
		got, _ := repo.FindByObjectID(ctx, u.ID)
		if got.FreeCredits != 0 {
			t.Fatalf("expired free must NOT be resurrected, got free=%d", got.FreeCredits)
		}
		if got.Credits != 50 {
			t.Fatalf("paid portion must still refund: paid=%d, want 50", got.Credits)
		}
	})
}

// TestExpireFreeCredits verifies the proactive sweep zeroes only past-due,
// non-null free wallets and reports the cleared amounts for the ledger.
func TestExpireFreeCredits(t *testing.T) {
	db, ctx := spendTestDB(t)
	repo := NewUserRepository(db)
	now := time.Date(2026, 7, 12, 10, 0, 0, 0, time.UTC)
	past := now.Add(-time.Hour)
	future := now.Add(time.Hour)

	expiredU := &models.User{Phone: "+6680exp", Credits: 30, FreeCredits: 100, FreeCreditsExpireAt: &past}
	activeU := &models.User{Phone: "+6680act", Credits: 0, FreeCredits: 100, FreeCreditsExpireAt: &future}
	neverU := &models.User{Phone: "+6680nev", Credits: 0, FreeCredits: 100, FreeCreditsExpireAt: nil}
	for _, u := range []*models.User{expiredU, activeU, neverU} {
		newSpendUser(t, repo, ctx, u)
	}

	cleared, err := repo.ExpireFreeCredits(ctx, now, 0)
	if err != nil {
		t.Fatalf("expire: %v", err)
	}
	if len(cleared) != 1 {
		t.Fatalf("expected exactly 1 expired wallet, got %d", len(cleared))
	}
	if cleared[0].UserID != expiredU.ID || cleared[0].Amount != 100 || cleared[0].BalanceAfter != 30 {
		t.Fatalf("bad sweep result: %+v", cleared[0])
	}
	// Expired wallet zeroed + expiry cleared.
	got, _ := repo.FindByObjectID(ctx, expiredU.ID)
	if got.FreeCredits != 0 || got.FreeCreditsExpireAt != nil {
		t.Fatalf("expired wallet not cleared: free=%d expireAt=%v", got.FreeCredits, got.FreeCreditsExpireAt)
	}
	// Active + never-expiring wallets untouched.
	a, _ := repo.FindByObjectID(ctx, activeU.ID)
	n, _ := repo.FindByObjectID(ctx, neverU.ID)
	if a.FreeCredits != 100 || n.FreeCredits != 100 {
		t.Fatalf("non-expired wallets must be untouched: active=%d never=%d", a.FreeCredits, n.FreeCredits)
	}
	// Idempotent: a second sweep finds nothing.
	again, _ := repo.ExpireFreeCredits(ctx, now, 0)
	if len(again) != 0 {
		t.Fatalf("second sweep should be empty, cleared %d", len(again))
	}
}

// TestServiceConfigPersistsFreeCredits guards the explicit-$set gotcha: the new
// policy fields must survive a round-trip through Update (else the admin save
// silently drops them, exactly like the earlier lease-template regression).
func TestServiceConfigPersistsFreeCredits(t *testing.T) {
	db, ctx := spendTestDB(t)
	repo := NewServiceConfigRepository(db)
	if err := repo.EnsureSeed(ctx); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := repo.Update(ctx, &models.ServiceConfig{
		BillCharge: 1, LineSendCharge: 1, LineSendVerifiedCharge: 2,
		FreeCredits: 250, FreeCreditsValidDays: 45,
	}); err != nil {
		t.Fatalf("update: %v", err)
	}
	got, err := repo.Get(ctx)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.FreeCredits != 250 || got.FreeCreditsValidDays != 45 {
		t.Fatalf("policy not persisted: free=%d validDays=%d, want 250/45", got.FreeCredits, got.FreeCreditsValidDays)
	}
}
