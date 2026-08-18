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

// TestBillDraftRepository pins the server-side draft semantics: upsert per
// (owner, apt, room, period), an EMPTY draft deletes the row (nothing typed
// must not shadow other devices), rent override can be cleared, and drafts
// vanish on DeleteForRoomPeriod (bill created). Throwaway DB.
func TestBillDraftRepository(t *testing.T) {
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
	db := client.Database("sabaihor_billdraft_test")
	_ = db.Drop(ctx)
	defer func() { _ = db.Drop(context.Background()) }()

	repo := NewBillDraftRepository(db)
	if err := repo.EnsureIndexes(ctx); err != nil {
		t.Fatalf("indexes: %v", err)
	}
	owner, apt, room := bson.NewObjectID(), bson.NewObjectID(), bson.NewObjectID()
	rent := 4100.0

	// Upsert with rent + fees.
	if err := repo.Upsert(ctx, &models.BillDraft{
		OwnerID: owner, ApartmentID: apt, RoomID: room, Year: 2026, Month: 8,
		RentOverride: &rent,
		CustomFees:   []models.BillDraftFee{{Label: "ค่าซ่อมก๊อกน้ำ", Amount: 150}, {Label: "ส่วนลด", Amount: -100}},
	}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	rows, err := repo.ListByPeriod(ctx, owner, apt, 2026, 8)
	if err != nil || len(rows) != 1 {
		t.Fatalf("list: %v %d", err, len(rows))
	}
	if rows[0].RentOverride == nil || *rows[0].RentOverride != 4100 || len(rows[0].CustomFees) != 2 {
		t.Fatalf("draft content wrong: %+v", rows[0])
	}

	// Second upsert (same key) REPLACES: rent cleared, one fee.
	if err := repo.Upsert(ctx, &models.BillDraft{
		OwnerID: owner, ApartmentID: apt, RoomID: room, Year: 2026, Month: 8,
		CustomFees: []models.BillDraftFee{{Label: "ค่าที่จอดรถ", Amount: 300}},
	}); err != nil {
		t.Fatalf("upsert2: %v", err)
	}
	rows, _ = repo.ListByPeriod(ctx, owner, apt, 2026, 8)
	if len(rows) != 1 || rows[0].RentOverride != nil || len(rows[0].CustomFees) != 1 || rows[0].CustomFees[0].Amount != 300 {
		t.Fatalf("replace semantics wrong: %+v", rows)
	}

	// Other period / other owner: isolated.
	if r2, _ := repo.ListByPeriod(ctx, owner, apt, 2026, 9); len(r2) != 0 {
		t.Fatalf("period isolation broken: %+v", r2)
	}
	if r3, _ := repo.ListByPeriod(ctx, bson.NewObjectID(), apt, 2026, 8); len(r3) != 0 {
		t.Fatalf("owner isolation broken: %+v", r3)
	}

	// Empty draft deletes the row.
	if err := repo.Upsert(ctx, &models.BillDraft{OwnerID: owner, ApartmentID: apt, RoomID: room, Year: 2026, Month: 8}); err != nil {
		t.Fatalf("empty upsert: %v", err)
	}
	if rows, _ = repo.ListByPeriod(ctx, owner, apt, 2026, 8); len(rows) != 0 {
		t.Fatalf("empty draft must delete the row, got %+v", rows)
	}

	// Bill created → DeleteForRoomPeriod clears.
	_ = repo.Upsert(ctx, &models.BillDraft{OwnerID: owner, ApartmentID: apt, RoomID: room, Year: 2026, Month: 8, RentOverride: &rent})
	if err := repo.DeleteForRoomPeriod(ctx, owner, apt, room, 2026, 8); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if rows, _ = repo.ListByPeriod(ctx, owner, apt, 2026, 8); len(rows) != 0 {
		t.Fatalf("draft survived bill creation: %+v", rows)
	}
}
