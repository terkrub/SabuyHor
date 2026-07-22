package controllers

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
	"sabuyhor/backend/repositories"
)

func strp(s string) *string { return &s }

// tenantTurnover is what decides whether the OLD tenant's LINE binding gets
// swept — a false negative leaves an ex-tenant reading the new tenant's
// bills, a false positive kicks the current tenant out of their own chat.
func TestTenantTurnover(t *testing.T) {
	cases := []struct {
		name              string
		oldName, oldPhone string
		newName, newPhone *string
		want              bool
	}{
		{"nothing edited", "สมชาย", "0811111111", nil, nil, false},
		{"name replaced", "สมชาย", "", strp("สมหญิง"), nil, true},
		{"name vacated", "สมชาย", "", strp(""), nil, true},
		{"cosmetic same name", "สมชาย", "", strp("สมชาย"), nil, false},
		{"vacant room gets first tenant", "", "", strp("สมชาย"), nil, false},
		{"phone replaced = new tenant", "สมชาย", "0811111111", nil, strp("0822222222"), true},
		{"same phone re-saved", "สมชาย", "0811111111", nil, strp("0811111111"), false},
		{"phone cleared = room vacated, must unlink", "สมชาย", "0811111111", nil, strp(""), true},
		{"first phone for current tenant", "สมชาย", "", nil, strp("0811111111"), false},
		{"both axes changed", "สมชาย", "0811111111", strp("สมหญิง"), strp("0822222222"), true},
		{"empty room, phone set", "", "", nil, strp("0811111111"), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := tenantTurnover(c.oldName, c.oldPhone, c.newName, c.newPhone); got != c.want {
				t.Errorf("tenantTurnover(%q,%q,%v,%v) = %v, want %v",
					c.oldName, c.oldPhone, c.newName, c.newPhone, got, c.want)
			}
		})
	}
}

// TestSweepRoomLineBindings proves the shared sweep (now also called from the
// move-in bill flow) actually unlinks the old tenant's LINE record and wipes
// the room's code, against real Mongo.
func TestSweepRoomLineBindings(t *testing.T) {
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
	db := client.Database("sabaihor_turnoversweeptest")
	_ = db.Drop(ctx)
	t.Cleanup(func() {
		c, cc := context.WithTimeout(context.Background(), 10*time.Second)
		defer cc()
		_ = db.Drop(c)
	})

	lineUsers := repositories.NewApartmentLineUserRepository(db)
	codes := repositories.NewRoomLineLinkCodeRepository(db)

	ownerID := bson.NewObjectID()
	apartmentID := bson.NewObjectID()
	roomID := bson.NewObjectID()

	// Old tenant: LINE account linked to the room + an active link code.
	if _, err := db.Collection("apartment_line_users").InsertOne(ctx, bson.M{
		"owner_id": ownerID, "apartment_id": apartmentID, "room_id": roomID,
		"line_user_id": "U-old-tenant", "created_at": time.Now().UTC(),
	}); err != nil {
		t.Fatalf("seed line user: %v", err)
	}
	if err := codes.Replace(ctx, &models.RoomLineLinkCode{
		OwnerID: ownerID, ApartmentID: apartmentID, RoomID: roomID,
		RoomNumber: "A101", Code: "111111",
		ExpiresAt: time.Now().UTC().AddDate(100, 0, 0),
	}); err != nil {
		t.Fatalf("seed code: %v", err)
	}

	sweepRoomLineBindings(ctx, lineUsers, codes, ownerID, apartmentID, roomID, "สมชาย", "สมหญิง")

	var lu struct {
		RoomID *bson.ObjectID `bson:"room_id"`
	}
	if err := db.Collection("apartment_line_users").FindOne(ctx,
		bson.M{"line_user_id": "U-old-tenant"}).Decode(&lu); err != nil {
		t.Fatalf("reload line user: %v", err)
	}
	if lu.RoomID != nil && !lu.RoomID.IsZero() {
		t.Fatalf("old tenant is STILL linked to the room (room_id=%v) — they would keep seeing the new tenant's bills", lu.RoomID)
	}
	if leftover, _ := codes.GetActiveByRoom(ctx, ownerID, apartmentID, roomID); leftover != nil {
		t.Fatalf("old code %q survived the sweep — the old tenant could re-bind with it", leftover.Code)
	}

	// nil repos must be a safe no-op (controllers call unconditionally).
	sweepRoomLineBindings(ctx, nil, nil, ownerID, apartmentID, roomID, "a", "b")
}
