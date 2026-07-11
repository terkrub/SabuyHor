package repositories

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/joho/godotenv"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"sabuyhor/backend/models"
)

// TestLeaseSignIfSentAtomic pins the signing race: only a contract in "sent"
// can be signed, exactly once — a second sign, a sign on a draft, and a sign
// after cancel must all lose. Uses a throwaway database (dropped both ends);
// skips when DB_URI is unset so CI without Mongo stays green.
func TestLeaseSignIfSentAtomic(t *testing.T) {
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
		t.Skipf("mongo unreachable: %v", err)
	}

	db := client.Database("sabuyhor_test_lease_sign")
	defer func() { _ = db.Drop(context.Background()) }()
	_ = db.Drop(ctx)

	repo := NewLeaseContractRepository(db)
	if err := repo.EnsureIndexes(ctx); err != nil {
		t.Fatalf("ensure indexes: %v", err)
	}

	ownerID := bson.NewObjectID()
	base := &models.LeaseContract{
		OwnerID:     ownerID,
		ApartmentID: bson.NewObjectID(),
		RoomID:      bson.NewObjectID(),
		RoomNumber:  "101",
		TenantName:  "ทดสอบ",
		StartDate:   "2026-08-01",
		EndDate:     "2027-07-31",
		Status:      models.LeaseDraft,
		ContentHash: "deadbeef",
	}
	created, err := repo.Create(ctx, base)
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// Draft is not signable.
	if _, err := repo.SignIfSent(ctx, created.ID, "data:image/png;base64,AAA", "1.2.3.4", "ua", "consent", nil, time.Now().UTC()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("signing a draft should fail with ErrNotFound, got %v", err)
	}

	// Send it, then the first sign wins…
	if err := repo.MarkSent(ctx, created.ID, "Uabc", "ผู้เช่าทดสอบ"); err != nil {
		t.Fatalf("mark sent: %v", err)
	}
	signed, err := repo.SignIfSent(ctx, created.ID, "data:image/png;base64,AAA", "1.2.3.4", "ua", "consent", nil, time.Now().UTC())
	if err != nil {
		t.Fatalf("first sign: %v", err)
	}
	if signed.Status != models.LeaseSigned || signed.SignedAt == nil || signed.SignedIP != "1.2.3.4" {
		t.Fatalf("signed doc wrong: status=%s signedAt=%v ip=%s", signed.Status, signed.SignedAt, signed.SignedIP)
	}
	if signed.SentToLineUserID != "Uabc" {
		t.Fatalf("recipient audit lost: %q", signed.SentToLineUserID)
	}

	// …and the second sign loses.
	if _, err := repo.SignIfSent(ctx, created.ID, "data:image/png;base64,BBB", "5.6.7.8", "ua2", "consent", nil, time.Now().UTC()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second sign should fail with ErrNotFound, got %v", err)
	}
	// The first signature must be untouched.
	fresh, err := repo.GetByID(ctx, ownerID, created.ID)
	if err != nil {
		t.Fatalf("refetch: %v", err)
	}
	if fresh.SignedIP != "1.2.3.4" || fresh.TenantSignatureDataURL != "data:image/png;base64,AAA" {
		t.Fatalf("second sign overwrote evidence: ip=%s", fresh.SignedIP)
	}

	// A cancelled sent contract is not signable either.
	c2, err := repo.Create(ctx, &models.LeaseContract{
		OwnerID:     ownerID,
		ApartmentID: base.ApartmentID,
		RoomID:      bson.NewObjectID(),
		RoomNumber:  "102",
		TenantName:  "ทดสอบ2",
		StartDate:   "2026-08-01",
		EndDate:     "2027-07-31",
		Status:      models.LeaseDraft,
		ContentHash: "cafe",
	})
	if err != nil {
		t.Fatalf("create c2: %v", err)
	}
	if err := repo.MarkSent(ctx, c2.ID, "Udef", "คนที่สอง"); err != nil {
		t.Fatalf("mark sent c2: %v", err)
	}
	if _, err := repo.Cancel(ctx, ownerID, c2.ID, "เปลี่ยนเงื่อนไข"); err != nil {
		t.Fatalf("cancel c2: %v", err)
	}
	if _, err := repo.SignIfSent(ctx, c2.ID, "data:image/png;base64,CCC", "9.9.9.9", "ua", "consent", nil, time.Now().UTC()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("signing a cancelled contract should fail, got %v", err)
	}
	// Cancel is terminal — cancelling again must also report ErrNotFound.
	if _, err := repo.Cancel(ctx, ownerID, c2.ID, "ซ้ำ"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("double cancel should fail with ErrNotFound, got %v", err)
	}
}

// TestLeaseListProjectionAndEndingWindow verifies (1) list rows exclude the
// heavy/PII fields, and (2) the banner/worker window queries match signed
// contracts by end_date range only.
func TestLeaseListProjectionAndEndingWindow(t *testing.T) {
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
		t.Skipf("mongo unreachable: %v", err)
	}

	db := client.Database("sabuyhor_test_lease_list")
	defer func() { _ = db.Drop(context.Background()) }()
	_ = db.Drop(ctx)

	repo := NewLeaseContractRepository(db)
	ownerID := bson.NewObjectID()
	aptID := bson.NewObjectID()

	mk := func(room, endDate string, status models.LeaseContractStatus) {
		_, err := repo.Create(ctx, &models.LeaseContract{
			OwnerID: ownerID, ApartmentID: aptID, RoomID: bson.NewObjectID(),
			RoomNumber: room, TenantName: "t-" + room,
			TenantIDCard:           "1234567890123",
			StartDate:              "2026-01-01",
			EndDate:                endDate,
			Status:                 status,
			Clauses:                []models.LeaseClause{{ID: "a", Title: "x", Body: "y"}},
			TenantSignatureDataURL: "data:image/png;base64,SIG",
			ContentHash:            "h-" + room,
		})
		if err != nil {
			t.Fatalf("create %s: %v", room, err)
		}
	}
	mk("101", "2026-07-20", models.LeaseSigned)    // inside window
	mk("102", "2026-09-30", models.LeaseSigned)    // outside window
	mk("103", "2026-07-25", models.LeaseSent)      // inside but not signed
	mk("104", "2026-07-10", models.LeaseCancelled) // inside but cancelled

	rows, err := repo.ListByApartment(ctx, ownerID, aptID, "")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("expected 4 rows, got %d", len(rows))
	}
	for _, r := range rows {
		if len(r.Clauses) != 0 || r.TenantSignatureDataURL != "" || r.TenantIDCard != "" {
			t.Fatalf("list projection leaked heavy/PII fields for room %s", r.RoomNumber)
		}
	}

	n, err := repo.CountSignedEndingBetween(ctx, ownerID, aptID, "2026-07-04", "2026-08-03")
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1 signed contract ending in window, got %d", n)
	}

	worker, err := repo.ListSignedEndingBetween(ctx, "2026-07-04", "2026-08-03")
	if err != nil {
		t.Fatalf("worker list: %v", err)
	}
	if len(worker) != 1 || worker[0].RoomNumber != "101" {
		t.Fatalf("worker window wrong: %+v", worker)
	}
}
