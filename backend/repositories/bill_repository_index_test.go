package repositories

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/joho/godotenv"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"sabuyhor/backend/models"
)

// TestBillUniqueActiveIndex verifies the uniqueness backstop for bills:
// the unique partial index `uniq_owner_room_period_active` must reject a second
// LIVE bill for the same (owner, room, year, month) — the concurrent
// double-submit case — while still allowing a re-create after the prior bill is
// voided (the slot must free up).
//
// It connects to the Mongo in DB_URI but uses a THROWAWAY database it drops at
// both ends, so it never touches real data. Skips when DB_URI is unset or Mongo
// is unreachable, so it's safe in CI without a database.
func TestBillUniqueActiveIndex(t *testing.T) {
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

	// Isolated throwaway DB — never the real one.
	db := client.Database("sabaihor_idxtest")
	_ = db.Drop(ctx)
	t.Cleanup(func() {
		dropCtx, c := context.WithTimeout(context.Background(), 10*time.Second)
		defer c()
		_ = db.Drop(dropCtx)
	})

	repo := NewBillRepository(db)
	if err := repo.EnsureIndexes(ctx); err != nil {
		t.Fatalf("EnsureIndexes: %v", err)
	}

	owner := bson.NewObjectID()
	room := bson.NewObjectID()
	apt := bson.NewObjectID()
	newBill := func() *models.Bill {
		return &models.Bill{
			OwnerID:     owner,
			ApartmentID: apt,
			RoomID:      room,
			RoomNumber:  "101",
			Year:        2026,
			Month:       6,
			Status:      models.BillStatusPending,
		}
	}

	// 1. First live bill inserts fine and is marked active.
	b1 := newBill()
	if err := repo.Create(ctx, b1); err != nil {
		t.Fatalf("first create should succeed: %v", err)
	}
	if !b1.Active {
		t.Errorf("a freshly created (pending) bill must be active")
	}

	// 2. A second LIVE bill for the same room-month must be rejected — this is
	//    the concurrent double-submit the index exists to stop.
	if err := repo.Create(ctx, newBill()); err == nil {
		t.Fatalf("second live bill for the same room-month must be rejected")
	} else if !IsDuplicateKey(err) {
		t.Fatalf("expected duplicate-key error, got: %v", err)
	}

	// 3. Voiding the first bill frees the (room, year, month) slot.
	voided, err := repo.UpdateStatus(ctx, owner, b1.ID, models.BillStatusVoid)
	if err != nil {
		t.Fatalf("void should succeed: %v", err)
	}
	if voided.Active {
		t.Errorf("a voided bill must not be active")
	}

	// 4. Re-creating for the same room-month after a void must be allowed.
	if err := repo.Create(ctx, newBill()); err != nil {
		t.Fatalf("re-create after void should succeed (slot freed): %v", err)
	}

	// 5. Exactly one LIVE bill for the room-month should exist now.
	count, err := db.Collection("bills").CountDocuments(ctx, bson.M{
		"owner_id": owner, "room_id": room, "year": 2026, "month": 6, "active": true,
	})
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected exactly 1 active bill for the room-month, got %d", count)
	}
}
