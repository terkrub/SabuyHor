package repositories

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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

// TestBillAttachmentFindReusableContentBound pins the QR-dedup fix: reuse is
// bound to the content hash, so a bill whose snapshot QR changed (same bill
// _id, new bytes) never serves the stale attachment. Uses a throwaway DB;
// skips when DB_URI is unset so CI without Mongo stays green.
func TestBillAttachmentFindReusableContentBound(t *testing.T) {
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

	db := client.Database("sabuyhor_test_bill_attachment")
	defer func() { _ = db.Drop(context.Background()) }()
	_ = db.Drop(ctx)

	repo := NewBillAttachmentRepository(db)
	if err := repo.EnsureIndexes(ctx); err != nil {
		t.Fatalf("ensure indexes: %v", err)
	}

	billID := bson.NewObjectID()
	hashOf := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

	qrV1 := []byte("QR-BYTES-BANK-A")
	hashV1 := hashOf(qrV1)
	att := &models.BillAttachment{
		OwnerID:     bson.NewObjectID(),
		ApartmentID: bson.NewObjectID(),
		BillID:      billID,
		Kind:        "qr",
		MimeType:    "image/png",
		ContentHash: hashV1,
		Data:        qrV1,
		ExpiresAt:   time.Now().UTC().Add(90 * 24 * time.Hour),
	}
	if err := repo.Create(ctx, att); err != nil {
		t.Fatalf("create v1: %v", err)
	}

	// Same bytes → reuse hits.
	got, err := repo.FindReusable(ctx, billID, "qr", hashV1)
	if err != nil {
		t.Fatalf("expected reuse hit for matching hash, got err: %v", err)
	}
	if got.ID != att.ID {
		t.Fatalf("reuse returned wrong attachment: got %s want %s", got.ID.Hex(), att.ID.Hex())
	}

	// Changed QR (regenerate swapped the snapshot) → different hash → MISS,
	// so the caller stores a fresh copy instead of serving the old account's QR.
	hashV2 := hashOf([]byte("QR-BYTES-BANK-B"))
	if _, err := repo.FindReusable(ctx, billID, "qr", hashV2); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for changed QR hash, got: %v", err)
	}

	// Empty hash must never match (defensive — legacy attachments carry none).
	if _, err := repo.FindReusable(ctx, billID, "qr", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for empty hash, got: %v", err)
	}

	// Expired copy must not be reused even on a hash match.
	expiredID := bson.NewObjectID()
	expired := &models.BillAttachment{
		ID:          expiredID,
		OwnerID:     att.OwnerID,
		ApartmentID: att.ApartmentID,
		BillID:      billID,
		Kind:        "qr",
		MimeType:    "image/png",
		ContentHash: hashOf([]byte("QR-EXPIRED")),
		Data:        []byte("QR-EXPIRED"),
		ExpiresAt:   time.Now().UTC().Add(-time.Hour),
	}
	if _, err := db.Collection("bill_attachments").InsertOne(ctx, expired); err != nil {
		t.Fatalf("insert expired: %v", err)
	}
	if _, err := repo.FindReusable(ctx, billID, "qr", expired.ContentHash); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for expired attachment, got: %v", err)
	}
}
