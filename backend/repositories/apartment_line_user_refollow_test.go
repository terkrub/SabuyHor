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
)

// TestLineUserRefollowClearsUnfollowed pins the bug where a tenant who blocked
// the OA and then re-added it stayed flagged "บล็อกบอท" forever, so the bill
// sender (ListActiveByRoom skips unfollowed users) refused to send to them.
//
// Same harness as TestBillUniqueActiveIndex: a THROWAWAY database on the Mongo
// in DB_URI, dropped at both ends; skipped when DB_URI is unset.
func TestLineUserRefollowClearsUnfollowed(t *testing.T) {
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

	db := client.Database("sabaihor_refollowtest")
	_ = db.Drop(ctx)
	t.Cleanup(func() {
		c, cc := context.WithTimeout(context.Background(), 10*time.Second)
		defer cc()
		_ = db.Drop(c)
	})

	repo := NewApartmentLineUserRepository(db)
	owner, apt, room := bson.NewObjectID(), bson.NewObjectID(), bson.NewObjectID()
	const line = "Utestrefollow"

	// 1. follow + link, as the webhook does.
	if _, err := repo.FindOrCreate(ctx, owner, apt, line, "ผู้เช่า", ""); err != nil {
		t.Fatalf("FindOrCreate: %v", err)
	}
	if _, err := repo.LinkRoom(ctx, apt, line, room); err != nil {
		t.Fatalf("LinkRoom: %v", err)
	}
	// 2. the tenant blocks the OA.
	if err := repo.MarkUnfollowed(ctx, apt, line); err != nil {
		t.Fatalf("MarkUnfollowed: %v", err)
	}
	if u, _ := repo.Get(ctx, apt, line); u == nil || u.UnfollowedAt == nil {
		t.Fatalf("expected unfollowed_at to be set after MarkUnfollowed")
	}
	if users, _ := repo.ListActiveByRoom(ctx, owner, apt, room); len(users) != 0 {
		t.Fatalf("blocked user must be excluded from bill recipients, got %d", len(users))
	}
	// 3. the tenant re-adds the OA (LINE sends "follow" again) — or just messages it.
	if _, err := repo.FindOrCreate(ctx, owner, apt, line, "ผู้เช่า", ""); err != nil {
		t.Fatalf("FindOrCreate (re-follow): %v", err)
	}
	u, err := repo.Get(ctx, apt, line)
	if err != nil || u == nil {
		t.Fatalf("Get after re-follow: %v", err)
	}
	if u.UnfollowedAt != nil {
		t.Fatalf("re-follow must clear unfollowed_at; still set to %v", u.UnfollowedAt)
	}
	if u.RoomID == nil || *u.RoomID != room {
		t.Fatalf("re-follow must keep the room link; got %v", u.RoomID)
	}
	users, err := repo.ListActiveByRoom(ctx, owner, apt, room)
	if err != nil || len(users) != 1 {
		t.Fatalf("re-followed user must be a bill recipient again; got %d (%v)", len(users), err)
	}
}
