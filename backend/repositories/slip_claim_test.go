package repositories

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/joho/godotenv"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"sabuyhor/backend/models"
)

// TestClaimForCreditIsExactlyOnce locks the last line of defence against
// crediting one bank transfer twice.
//
// Crediting bills and recording the slip's outcome are two separate writes and
// can't be made atomic without a transaction. If the process dies between them
// the row is still `pending`, so the retry worker picks it up again — and the
// transRef dedupe can't help, because it only counts OTHER rows in a credited
// state. ClaimForCredit is written BEFORE any money moves, so exactly one
// caller may ever proceed to credit.
//
// Uses a THROWAWAY database it drops at both ends; skips when Mongo is
// unavailable so CI without a DB stays green.
func TestClaimForCreditIsExactlyOnce(t *testing.T) {
	_ = godotenv.Load("../.env")
	uri := os.Getenv("DB_URI")
	if uri == "" {
		t.Skip("DB_URI not set — skipping Mongo integration test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Skipf("cannot connect to mongo: %v", err)
	}
	defer func() { _ = client.Disconnect(context.Background()) }()
	if err := client.Ping(ctx, nil); err != nil {
		t.Skipf("cannot ping mongo: %v", err)
	}

	db := client.Database("sabaihor_slipclaimtest")
	_ = db.Drop(ctx)
	t.Cleanup(func() {
		dropCtx, c := context.WithTimeout(context.Background(), 10*time.Second)
		defer c()
		_ = db.Drop(dropCtx)
	})

	repo := NewSlipVerificationRepository(db)

	newRow := func() *models.SlipVerification {
		return &models.SlipVerification{
			OwnerID:     bson.NewObjectID(),
			ApartmentID: bson.NewObjectID(),
			RoomID:      bson.NewObjectID(),
			MessageID:   bson.NewObjectID().Hex(),
			Status:      models.SlipPending,
			DeadlineAt:  time.Now().UTC().Add(time.Hour),
		}
	}

	t.Run("second sequential claim is refused", func(t *testing.T) {
		row := newRow()
		if err := repo.Create(ctx, row); err != nil {
			t.Fatalf("Create: %v", err)
		}

		first, err := repo.ClaimForCredit(ctx, row.ID)
		if err != nil {
			t.Fatalf("first ClaimForCredit: %v", err)
		}
		if !first {
			t.Fatal("first claim must succeed — nothing has credited this slip yet")
		}

		// Simulates the retry worker re-picking a row whose terminal write was
		// lost. It must NOT be allowed to credit again.
		second, err := repo.ClaimForCredit(ctx, row.ID)
		if err != nil {
			t.Fatalf("second ClaimForCredit: %v", err)
		}
		if second {
			t.Fatal("second claim MUST be refused — this is the double-credit guard")
		}
	})

	t.Run("concurrent claims: exactly one wins", func(t *testing.T) {
		row := newRow()
		if err := repo.Create(ctx, row); err != nil {
			t.Fatalf("Create: %v", err)
		}

		const racers = 12
		var wg sync.WaitGroup
		results := make([]bool, racers)
		errs := make([]error, racers)
		start := make(chan struct{})

		for i := 0; i < racers; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				<-start // release all at once to maximise contention
				ok, err := repo.ClaimForCredit(ctx, row.ID)
				results[idx], errs[idx] = ok, err
			}(i)
		}
		close(start)
		wg.Wait()

		won := 0
		for i := 0; i < racers; i++ {
			if errs[i] != nil {
				t.Fatalf("racer %d errored: %v", i, errs[i])
			}
			if results[i] {
				won++
			}
		}
		if won != 1 {
			t.Fatalf("exactly one racer must win the claim, got %d — a slip could be credited %d times", won, won)
		}
	})

	t.Run("claim is persisted on the row", func(t *testing.T) {
		row := newRow()
		if err := repo.Create(ctx, row); err != nil {
			t.Fatalf("Create: %v", err)
		}
		if _, err := repo.ClaimForCredit(ctx, row.ID); err != nil {
			t.Fatalf("ClaimForCredit: %v", err)
		}
		got, err := repo.GetByID(ctx, row.ID)
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		if got.CreditStartedAt == nil {
			t.Fatal("CreditStartedAt must be persisted so a restarted process still sees the claim")
		}
	})

	t.Run("a fresh row is claimable", func(t *testing.T) {
		row := newRow()
		if err := repo.Create(ctx, row); err != nil {
			t.Fatalf("Create: %v", err)
		}
		ok, err := repo.ClaimForCredit(ctx, row.ID)
		if err != nil || !ok {
			t.Fatalf("an unclaimed row must be claimable, got ok=%v err=%v", ok, err)
		}
	})
}
