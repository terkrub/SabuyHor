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

// TestHasCreditedDuplicate reproduces the production situation that let one
// payment be credited twice.
//
// A tenant re-sent the SAME slip image three times. The rows were:
//   - one credited (verified_paid), with a trans_ref
//   - one with a trans_ref, awaiting review
//   - one with NO trans_ref at all (verification failed before EasySlip could
//     read it), also awaiting review
//
// The old transRef-only guard returned false immediately for the third row, so
// approving it from the review queue would have credited the same ฿50 again.
// All three carry the identical QR payload, which is captured at intake and
// survives a failed verification — that is the key that closes the hole.
func TestHasCreditedDuplicate(t *testing.T) {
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

	db := client.Database("sabaihor_slipdedupetest")
	_ = db.Drop(ctx)
	t.Cleanup(func() {
		c, cc := context.WithTimeout(context.Background(), 10*time.Second)
		defer cc()
		_ = db.Drop(c)
	})

	repo := NewSlipVerificationRepository(db)
	owner, apt := bson.NewObjectID(), bson.NewObjectID()
	const qr = "004600060000010103002022520260720224454240035857085102TH9104A3E6"
	const ref = "2026072022445424003585708"

	mk := func(t *testing.T, status models.SlipVerificationStatus, transRef, qrPayload string) *models.SlipVerification {
		t.Helper()
		row := &models.SlipVerification{
			OwnerID: owner, ApartmentID: apt, RoomID: bson.NewObjectID(),
			MessageID: bson.NewObjectID().Hex(),
			Status:    status, TransRef: transRef, QRPayload: qrPayload,
			DeadlineAt: time.Now().UTC().Add(time.Hour),
		}
		if err := repo.Create(ctx, row); err != nil {
			t.Fatalf("create: %v", err)
		}
		return row
	}

	// The already-credited row.
	credited := mk(t, models.SlipVerifiedPaid, ref, qr)

	t.Run("THE BUG: a row with NO transRef is still caught via its QR", func(t *testing.T) {
		noRef := mk(t, models.SlipFailedFinal, "", qr)
		dup, err := repo.HasCreditedDuplicate(ctx, owner, apt, noRef.TransRef, noRef.QRPayload, noRef.ID)
		if err != nil {
			t.Fatalf("HasCreditedDuplicate: %v", err)
		}
		if !dup {
			t.Fatal("a re-send whose verification failed (empty transRef) MUST be caught as a duplicate — " +
				"otherwise approving it credits the same payment twice")
		}
		// Demonstrate the old guard's blind spot explicitly.
		old, err := repo.HasCreditedTransRef(ctx, owner, apt, noRef.TransRef, noRef.ID)
		if err != nil {
			t.Fatalf("HasCreditedTransRef: %v", err)
		}
		if old {
			t.Fatal("precondition: the transRef-only guard cannot see this row — that was the bug")
		}
	})

	t.Run("a row WITH the transRef is caught", func(t *testing.T) {
		withRef := mk(t, models.SlipVerifiedWrongReceiver, ref, qr)
		dup, err := repo.HasCreditedDuplicate(ctx, owner, apt, withRef.TransRef, withRef.QRPayload, withRef.ID)
		if err != nil || !dup {
			t.Fatalf("expected duplicate, got dup=%v err=%v", dup, err)
		}
	})

	t.Run("the credited row does not flag ITSELF", func(t *testing.T) {
		dup, err := repo.HasCreditedDuplicate(ctx, owner, apt, credited.TransRef, credited.QRPayload, credited.ID)
		if err != nil || dup {
			t.Fatalf("excludeID must exclude the row itself, got dup=%v err=%v", dup, err)
		}
	})

	t.Run("a genuinely different payment is NOT a duplicate", func(t *testing.T) {
		other := mk(t, models.SlipFailedFinal, "", "0046000600000101030020225202607202244OTHERPAYMENT5102TH91")
		dup, err := repo.HasCreditedDuplicate(ctx, owner, apt, other.TransRef, other.QRPayload, other.ID)
		if err != nil || dup {
			t.Fatalf("a different QR must not be a duplicate, got dup=%v err=%v", dup, err)
		}
	})

	t.Run("an UNcredited match is not a duplicate", func(t *testing.T) {
		// Two failed rows of the same payment, neither credited → nothing to
		// protect against yet; the owner may legitimately approve one.
		db2 := client.Database("sabaihor_slipdedupetest2")
		_ = db2.Drop(ctx)
		t.Cleanup(func() { _ = db2.Drop(context.Background()) })
		r2 := NewSlipVerificationRepository(db2)
		a := &models.SlipVerification{OwnerID: owner, ApartmentID: apt, MessageID: "m1",
			Status: models.SlipFailedFinal, QRPayload: qr}
		b := &models.SlipVerification{OwnerID: owner, ApartmentID: apt, MessageID: "m2",
			Status: models.SlipVerifiedWrongReceiver, QRPayload: qr}
		_ = r2.Create(ctx, a)
		_ = r2.Create(ctx, b)
		dup, err := r2.HasCreditedDuplicate(ctx, owner, apt, "", qr, b.ID)
		if err != nil || dup {
			t.Fatalf("neither row is credited, so nothing is a duplicate yet; got dup=%v err=%v", dup, err)
		}
	})

	t.Run("cross-apartment payments never collide", func(t *testing.T) {
		otherApt := bson.NewObjectID()
		dup, err := repo.HasCreditedDuplicate(ctx, owner, otherApt, ref, qr, bson.ObjectID{})
		if err != nil || dup {
			t.Fatalf("dedupe must stay apartment-scoped, got dup=%v err=%v", dup, err)
		}
	})

	t.Run("no keys at all cannot match", func(t *testing.T) {
		dup, err := repo.HasCreditedDuplicate(ctx, owner, apt, "", "", bson.ObjectID{})
		if err != nil || dup {
			t.Fatalf("empty transRef AND empty QR must not match anything, got dup=%v err=%v", dup, err)
		}
	})
}
