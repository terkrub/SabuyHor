package controllers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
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

// TestSlowBankStillRetriesAfterImageOnly proves the SLOW-BANK guarantee survives
// the switch to image-only verification — end to end, not just at the helper.
//
// The concern is real: dropping the QR call removed the retriability tiebreak
// that used to protect slow banks (a non-retriable image error masking a
// retriable QR one). With one call there is nothing to mask, but "nothing to
// mask" is a claim about the WHOLE chain — verifyWithFallback → handleVerifyError
// → the persisted row — so this drives that chain against a real Mongo row and
// asserts what the retry worker will actually see next tick.
func TestSlowBankStillRetriesAfterImageOnly(t *testing.T) {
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
	db := client.Database("sabaihor_slipretrytest")
	_ = db.Drop(ctx)
	t.Cleanup(func() {
		c, cc := context.WithTimeout(context.Background(), 10*time.Second)
		defer cc()
		_ = db.Drop(c)
	})

	slipRepo := repositories.NewSlipVerificationRepository(db)

	// Counts EasySlip calls so the credit-saving contract is asserted here too:
	// a retried attempt must still cost exactly ONE call.
	calls := 0
	newVerifier := func(body string, status int) *SlipVerifier {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}))
		t.Cleanup(srv.Close)
		return &SlipVerifier{
			EasySlip: helpers.NewEasySlipClient("test-key", srv.URL),
			Slips:    slipRepo,
		}
	}

	newRow := func(t *testing.T) *models.SlipVerification {
		t.Helper()
		now := time.Now().UTC()
		row := &models.SlipVerification{
			OwnerID: bson.NewObjectID(), ApartmentID: bson.NewObjectID(), RoomID: bson.NewObjectID(),
			MessageID:     bson.NewObjectID().Hex(),
			Status:        models.SlipPending,
			QRPayload:     "0046000600000101030020225202607202244542400358570851",
			SlipImageData: []byte("fake-jpeg"),
			SlipImageMime: "image/jpeg",
			// Deadline in the future → still inside the 1-hour retry window.
			DeadlineAt:    now.Add(time.Hour),
			NextAttemptAt: now.Add(-time.Minute),
		}
		if err := slipRepo.Create(ctx, row); err != nil {
			t.Fatalf("create row: %v", err)
		}
		return row
	}

	assertRetryScheduled := func(t *testing.T, id bson.ObjectID, label string) {
		t.Helper()
		got, err := slipRepo.GetByID(ctx, id)
		if err != nil {
			t.Fatalf("reload row: %v", err)
		}
		if got.Status != models.SlipPending {
			t.Fatalf("%s: status = %q, want still %q — a slow bank must NOT be failed final",
				label, got.Status, models.SlipPending)
		}
		if !got.NextAttemptAt.After(time.Now().UTC()) {
			t.Fatalf("%s: next_attempt_at = %v is not in the future — the retry worker "+
				"would re-pick this row immediately instead of in 10 minutes",
				label, got.NextAttemptAt)
		}
	}

	t.Run("slip_not_found from the IMAGE call schedules a retry", func(t *testing.T) {
		calls = 0
		v := newVerifier(`{"status":404,"message":"slip_not_found"}`, http.StatusBadRequest)
		row := newRow(t)
		v.tryVerify(ctx, row, "")
		assertRetryScheduled(t, row.ID, "slip_not_found")
		if calls != 1 {
			t.Fatalf("a retried attempt must cost exactly ONE EasySlip call, got %d", calls)
		}
	})

	t.Run("slip_pending schedules a retry", func(t *testing.T) {
		calls = 0
		v := newVerifier(`{"status":404,"message":"slip_pending"}`, http.StatusBadRequest)
		row := newRow(t)
		v.tryVerify(ctx, row, "")
		assertRetryScheduled(t, row.ID, "slip_pending")
		if calls != 1 {
			t.Fatalf("expected 1 EasySlip call, got %d", calls)
		}
	})

	t.Run("a PERMANENT error still fails final (retries are not blanket)", func(t *testing.T) {
		calls = 0
		v := newVerifier(`{"status":400,"message":"invalid_image"}`, http.StatusBadRequest)
		row := newRow(t)
		v.tryVerify(ctx, row, "")
		got, err := slipRepo.GetByID(ctx, row.ID)
		if err != nil {
			t.Fatalf("reload: %v", err)
		}
		if got.Status != models.SlipFailedFinal {
			t.Fatalf("an unreadable image cannot be fixed by waiting; status = %q, want %q",
				got.Status, models.SlipFailedFinal)
		}
	})

	t.Run("past the deadline, a retriable error stops retrying", func(t *testing.T) {
		v := newVerifier(`{"status":404,"message":"slip_not_found"}`, http.StatusBadRequest)
		row := newRow(t)
		// Push the deadline into the past: the 1-hour window is spent.
		if err := slipRepo.UpdateAfterAttempt(ctx, row.ID,
			bson.M{"deadline_at": time.Now().UTC().Add(-time.Minute)}); err != nil {
			t.Fatalf("expire deadline: %v", err)
		}
		reloaded, _ := slipRepo.GetByID(ctx, row.ID)
		v.tryVerify(ctx, reloaded, "")
		got, _ := slipRepo.GetByID(ctx, row.ID)
		if got.Status != models.SlipFailedFinal {
			t.Fatalf("past the deadline the row must settle as %q, got %q — otherwise it "+
				"retries forever", models.SlipFailedFinal, got.Status)
		}
	})
}
