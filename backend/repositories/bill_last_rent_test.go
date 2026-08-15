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

// TestLastRentByRoom pins the aggregation the create-bill grid's rent prefill
// depends on: per room, the rent line of the NEWEST non-void bill — newest by
// period (year, month), void bills ignored, pending bills counted, rooms with
// no bill absent from the map. Throwaway DB, dropped at both ends.
func TestLastRentByRoom(t *testing.T) {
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

	db := client.Database("sabaihor_lastrent_test")
	_ = db.Drop(ctx)
	defer func() { _ = db.Drop(context.Background()) }()

	repo := NewBillRepository(db)
	owner, apt := bson.NewObjectID(), bson.NewObjectID()
	roomA, roomB, roomC := bson.NewObjectID(), bson.NewObjectID(), bson.NewObjectID()

	mk := func(room bson.ObjectID, y, m int, rent float64, status models.BillStatus, createdAt time.Time) models.Bill {
		return models.Bill{
			OwnerID: owner, ApartmentID: apt, RoomID: room, Year: y, Month: m, Status: status, Active: status != models.BillStatusVoid,
			Lines: []models.GeneratedBillLine{
				{ItemID: "rent", Label: "ค่าเช่า", Qty: 1, UnitPrice: rent, Amount: rent},
				{ItemID: "water", Label: "ค่าน้ำ", HasMeter: true, Qty: 2, UnitPrice: 25, Amount: 50},
			},
			GrandTotal: rent + 50, CreatedAt: createdAt, UpdatedAt: createdAt,
		}
	}
	base := time.Now().Add(-72 * time.Hour)
	docs := []any{
		// Room A: June paid 3000, July pending 3200 (newest by period) → 3200.
		mk(roomA, 2026, 6, 3000, models.BillStatusPaid, base),
		mk(roomA, 2026, 7, 3200, models.BillStatusPending, base.Add(time.Hour)),
		// Room B: July void 9999 (ignored), June paid 2800 → 2800.
		mk(roomB, 2026, 7, 9999, models.BillStatusVoid, base.Add(2*time.Hour)),
		mk(roomB, 2026, 6, 2800, models.BillStatusPaid, base),
		// Room C: none.
	}
	_ = roomC
	if _, err := db.Collection("bills").InsertMany(ctx, docs); err != nil {
		t.Fatalf("seed: %v", err)
	}

	got, err := repo.LastRentByRoom(ctx, owner, apt)
	if err != nil {
		t.Fatalf("LastRentByRoom: %v", err)
	}
	if got[roomA] != 3200 {
		t.Errorf("room A: want 3200 (newest period, pending counts) got %v", got[roomA])
	}
	if got[roomB] != 2800 {
		t.Errorf("room B: want 2800 (void ignored) got %v", got[roomB])
	}
	if _, ok := got[roomC]; ok {
		t.Errorf("room C: must be absent (no bills), got %v", got[roomC])
	}
	// Owner scoping: a different owner sees nothing.
	other, err := repo.LastRentByRoom(ctx, bson.NewObjectID(), apt)
	if err != nil || len(other) != 0 {
		t.Errorf("owner scoping broken: %v %v", other, err)
	}
}
