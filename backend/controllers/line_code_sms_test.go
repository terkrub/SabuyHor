package controllers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/joho/godotenv"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/repositories"
)

func TestNormalizeThaiMobile(t *testing.T) {
	cases := []struct{ in, want string }{
		{"0812345678", "0812345678"},
		{"081-234-5678", "0812345678"},
		{"081 234 5678", "0812345678"},
		{"+66812345678", "0812345678"},
		{"66812345678", "0812345678"},
		{"0066812345678", "0812345678"},
		{"0912345678", "0912345678"},
		{"0612345678", "0612345678"},
		// Rejects: landline, short, garbage, empty.
		{"021234567", ""},
		{"08123", ""},
		{"not a phone", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := normalizeThaiMobile(c.in); got != c.want {
			t.Errorf("normalizeThaiMobile(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestLineCodeSMSText(t *testing.T) {
	withLink := lineCodeSMSText("A101", "123456", "@abc1234")
	for _, want := range []string{"A101", "123456", "https://line.me/R/ti/p/%40abc1234"} {
		if !strings.Contains(withLink, want) {
			t.Errorf("message %q missing %q", withLink, want)
		}
	}
	// Basic ID stored without the leading @ must yield the same link.
	if lineCodeSMSText("A101", "123456", "abc1234") != withLink {
		t.Error("basic id with and without @ should produce the same message")
	}
	noLink := lineCodeSMSText("A101", "123456", "")
	if strings.Contains(noLink, "line.me") {
		t.Errorf("no-basic-id message must not contain a link: %q", noLink)
	}
	if !strings.Contains(noLink, "123456") {
		t.Errorf("no-basic-id message missing the code: %q", noLink)
	}
}

// TestLineCodeSMS_Send drives the full send path against real Mongo repos and
// a Boost stub: code minted + persisted, message carries it, reuse on resend,
// and every skip-gate (LINE disabled, bad phone) sends nothing.
func TestLineCodeSMS_Send(t *testing.T) {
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
	db := client.Database("sabaihor_linecodesmstest")
	_ = db.Drop(ctx)
	t.Cleanup(func() {
		c, cc := context.WithTimeout(context.Background(), 10*time.Second)
		defer cc()
		_ = db.Drop(c)
	})

	settingsRepo := repositories.NewApartmentLineSettingsRepository(db)
	codesRepo := repositories.NewRoomLineLinkCodeRepository(db)

	var calls int32
	type sent struct{ Sender, To, Message string }
	var last sent
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		var body sent
		_ = json.NewDecoder(r.Body).Decode(&body)
		last = body
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"cm9test","status":"pending","sms_used":1,"sms_remaining":1499}`))
	}))
	defer stub.Close()

	svc := &LineCodeSMS{
		SMS:          helpers.NewBoostSMSClient("test-key", stub.URL, false),
		Sender:       "SabaiHor",
		LineSettings: settingsRepo,
		Codes:        codesRepo,
	}

	ownerID := bson.NewObjectID()
	apartmentID := bson.NewObjectID()
	roomID := bson.NewObjectID()

	seedSettings := func(t *testing.T, enabled bool, token string) {
		t.Helper()
		_, err := db.Collection("apartment_line_settings").UpdateOne(ctx,
			bson.M{"owner_id": ownerID, "apartment_id": apartmentID},
			bson.M{"$set": bson.M{
				"enabled":              enabled,
				"channel_access_token": token,
				"basic_id":             "@dorm123",
			}},
			options.UpdateOne().SetUpsert(true))
		if err != nil {
			t.Fatalf("seed settings: %v", err)
		}
	}

	t.Run("mints a code, persists it, and texts it", func(t *testing.T) {
		atomic.StoreInt32(&calls, 0)
		seedSettings(t, true, "tok")
		svc.send(ctx, ownerID, apartmentID, roomID, "A101", "081-234-5678")
		if got := atomic.LoadInt32(&calls); got != 1 {
			t.Fatalf("expected exactly 1 SMS call, got %d", got)
		}
		if last.Sender != "SabaiHor" || last.To != "0812345678" {
			t.Fatalf("sender/to = %q/%q, want SabaiHor/0812345678", last.Sender, last.To)
		}
		code := regexp.MustCompile(`\b\d{6}\b`).FindString(last.Message)
		if code == "" {
			t.Fatalf("no 6-digit code in message %q", last.Message)
		}
		stored, err := codesRepo.GetActiveByRoom(ctx, ownerID, apartmentID, roomID)
		if err != nil || stored == nil {
			t.Fatalf("code not persisted: %v", err)
		}
		if stored.Code != code {
			t.Fatalf("texted %q but stored %q — tenant would type a dead code", code, stored.Code)
		}
		if !strings.Contains(last.Message, "%40dorm123") {
			t.Fatalf("message missing the add-friend link: %q", last.Message)
		}

		// Second send (e.g. phone corrected) must REUSE the same code, not
		// rotate it — the tenant may already have the first SMS.
		svc.send(ctx, ownerID, apartmentID, roomID, "A101", "0899999999")
		if atomic.LoadInt32(&calls) != 2 {
			t.Fatalf("expected a 2nd SMS call")
		}
		if got := regexp.MustCompile(`\b\d{6}\b`).FindString(last.Message); got != code {
			t.Fatalf("resend rotated the code (%q → %q)", code, got)
		}
	})

	t.Run("LINE disabled → no SMS", func(t *testing.T) {
		atomic.StoreInt32(&calls, 0)
		seedSettings(t, false, "tok")
		svc.send(ctx, ownerID, apartmentID, roomID, "A101", "0812345678")
		if atomic.LoadInt32(&calls) != 0 {
			t.Fatal("must not text a code that has no bot to link to")
		}
	})

	t.Run("no channel token → no SMS", func(t *testing.T) {
		atomic.StoreInt32(&calls, 0)
		seedSettings(t, true, "")
		svc.send(ctx, ownerID, apartmentID, roomID, "A101", "0812345678")
		if atomic.LoadInt32(&calls) != 0 {
			t.Fatal("enabled-but-tokenless LINE must not trigger SMS")
		}
	})

	t.Run("unusable phone → no SMS, no code minted", func(t *testing.T) {
		atomic.StoreInt32(&calls, 0)
		seedSettings(t, true, "tok")
		freshRoom := bson.NewObjectID()
		svc.send(ctx, ownerID, apartmentID, freshRoom, "B202", "12345")
		if atomic.LoadInt32(&calls) != 0 {
			t.Fatal("must not burn an SMS on an invalid number")
		}
		if stored, _ := codesRepo.GetActiveByRoom(ctx, ownerID, apartmentID, freshRoom); stored != nil {
			t.Fatal("no code should be minted when the SMS can't go out")
		}
	})

	t.Run("provider failure leaves the code usable", func(t *testing.T) {
		fail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = w.Write([]byte(`{"error":"insufficient sms"}`))
		}))
		defer fail.Close()
		failing := &LineCodeSMS{
			SMS:          helpers.NewBoostSMSClient("test-key", fail.URL, false),
			Sender:       "SabaiHor",
			LineSettings: settingsRepo,
			Codes:        codesRepo,
		}
		seedSettings(t, true, "tok")
		freshRoom := bson.NewObjectID()
		failing.send(ctx, ownerID, apartmentID, freshRoom, "C303", "0812345678")
		// The SMS failed, but the minted code must survive — the owner can
		// still read it off the LINE-users page and hand it over manually.
		if stored, _ := codesRepo.GetActiveByRoom(ctx, ownerID, apartmentID, freshRoom); stored == nil {
			t.Fatal("code should persist even when the SMS provider fails")
		}
	})
}

// TestSendSMS_DevModeSkipsNetwork proves dev mode never dials the provider.
func TestSendSMS_DevModeSkipsNetwork(t *testing.T) {
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("dev mode must not hit the provider")
	}))
	defer stub.Close()
	c := helpers.NewBoostSMSClient("", stub.URL, true)
	res, err := c.SendSMS(context.Background(), "SabaiHor", "0812345678", "hi")
	if err != nil || res == nil || res.Status != "sent" {
		t.Fatalf("dev mode should fake success, got res=%+v err=%v", res, err)
	}
}
