package controllers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/joho/godotenv"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
	"sabuyhor/backend/repositories"
)

// The M205 bug in miniature: a room with TWO linked LINE accounts. The old
// unsorted FindOne picked an arbitrary row (in practice the STALE account),
// so the bill "sent" but the tenant's current account received nothing.
func TestRoomLineRecipients_MultiBinding(t *testing.T) {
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
	db := client.Database("sabaihor_sendtoalltest")
	_ = db.Drop(ctx)
	t.Cleanup(func() {
		c, cc := context.WithTimeout(context.Background(), 10*time.Second)
		defer cc()
		_ = db.Drop(c)
	})

	repo := repositories.NewApartmentLineUserRepository(db)
	ownerID := bson.NewObjectID()
	apartmentID := bson.NewObjectID()
	roomID := bson.NewObjectID()

	seed := func(lineID string, updatedAt time.Time, unfollowed bool) {
		doc := bson.M{
			"owner_id": ownerID, "apartment_id": apartmentID, "room_id": roomID,
			"line_user_id": lineID, "updated_at": updatedAt, "created_at": updatedAt,
		}
		if unfollowed {
			doc["unfollowed_at"] = updatedAt
		}
		if _, err := db.Collection("apartment_line_users").InsertOne(ctx, doc); err != nil {
			t.Fatalf("seed %s: %v", lineID, err)
		}
	}
	now := time.Now().UTC()
	seed("U-old-account", now.Add(-12*24*time.Hour), false) // tenant's original account
	seed("U-new-account", now.Add(-1*time.Hour), false)     // re-linked yesterday — current
	seed("U-unfollowed", now, true)                         // blocked/unfollowed — excluded

	// ListActiveByRoom: BOTH active accounts, newest first, unfollowed gone.
	users, err := repo.ListActiveByRoom(ctx, ownerID, apartmentID, roomID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(users) != 2 {
		t.Fatalf("got %d active bindings, want 2 (unfollowed excluded)", len(users))
	}
	if users[0].LineUserID != "U-new-account" || users[1].LineUserID != "U-old-account" {
		t.Fatalf("order = [%s, %s], want newest first", users[0].LineUserID, users[1].LineUserID)
	}

	// GetActiveByRoom (single-recipient callers: move-out snapshot, lease
	// fallback): must deterministically pick the NEWEST binding.
	one, err := repo.GetActiveByRoom(ctx, ownerID, apartmentID, roomID)
	if err != nil || one == nil {
		t.Fatalf("get: %v", err)
	}
	if one.LineUserID != "U-new-account" {
		t.Fatalf("GetActiveByRoom picked %s, want the newest (U-new-account) — arbitrary pick is the M205 bug", one.LineUserID)
	}
}

// pushBillToAll semantics: every linked account gets the messages; one dead
// recipient doesn't fail the send; all-dead does.
func TestPushBillToAll(t *testing.T) {
	var pushes int32
	var mu = make(chan struct{}, 1)
	got := map[string]int{}
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			To string `json:"to"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu <- struct{}{}
		got[body.To]++
		<-mu
		atomic.AddInt32(&pushes, 1)
		if body.To == "U-dead" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"message":"blocked"}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer stub.Close()

	client := &helpers.LineClient{AccessToken: "tok", BaseURL: stub.URL, HTTP: http.DefaultClient}
	users := func(ids ...string) []models.ApartmentLineUser {
		out := make([]models.ApartmentLineUser, len(ids))
		for i, id := range ids {
			out[i] = models.ApartmentLineUser{LineUserID: id}
		}
		return out
	}
	msgs := []helpers.LineMessage{helpers.LineTextMessage("bill")}

	// Both alive → both pushed, both reported.
	sent, err := pushBillToAll(context.Background(), client, users("U-a", "U-b"), msgs)
	if err != nil || len(sent) != 2 {
		t.Fatalf("both alive: sent=%v err=%v, want 2 recipients", sent, err)
	}

	// One dead → still success, the alive one got it.
	sent, err = pushBillToAll(context.Background(), client, users("U-dead", "U-c"), msgs)
	if err != nil || len(sent) != 1 || sent[0] != "U-c" {
		t.Fatalf("one dead: sent=%v err=%v, want just U-c", sent, err)
	}

	// All dead → the send fails (credit gets unwound by the caller).
	sent, err = pushBillToAll(context.Background(), client, users("U-dead"), msgs)
	if err == nil || len(sent) != 0 {
		t.Fatalf("all dead: sent=%v err=%v, want failure", sent, err)
	}

	if got["U-a"] != 1 || got["U-b"] != 1 || got["U-c"] != 1 || got["U-dead"] != 2 {
		t.Fatalf("push distribution wrong: %v", got)
	}
}
