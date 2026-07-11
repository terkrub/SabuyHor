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

// TestLeaseTemplateUpsertPersistsPDFMode is the regression guard for the
// dropped-fields bug: the explicit $set list must round-trip the PDF-mode
// fields (mode, pdf, signature fields), or the whole uploaded-PDF feature
// silently vanishes on save. Skips without DB_URI.
func TestLeaseTemplateUpsertPersistsPDFMode(t *testing.T) {
	_ = godotenv.Load("../.env")
	uri := os.Getenv("DB_URI")
	if uri == "" {
		t.Skip("DB_URI not set — skipping Mongo integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Skipf("cannot connect: %v", err)
	}
	defer func() { _ = client.Disconnect(context.Background()) }()
	if err := client.Ping(ctx, nil); err != nil {
		t.Skipf("mongo unreachable: %v", err)
	}
	db := client.Database("sabuyhor_test_lease_tpl")
	defer func() { _ = db.Drop(context.Background()) }()
	_ = db.Drop(ctx)

	repo := NewLeaseTemplateRepository(db)
	if err := repo.EnsureIndexes(ctx); err != nil {
		t.Fatalf("indexes: %v", err)
	}

	owner, apt := bson.NewObjectID(), bson.NewObjectID()
	fields := []models.LeaseSignatureField{
		{ID: "sf_a", Page: 1, X: 0.1, Y: 0.8, W: 0.3, H: 0.06, Role: models.LeaseSignRoleTenant},
		{ID: "sf_b", Page: 2, X: 0.5, Y: 0.7, W: 0.3, H: 0.06, Role: models.LeaseSignRoleOwner},
	}
	in := &models.LeaseTemplate{
		Mode:            models.LeaseModePDF,
		PdfDataURL:      "data:application/pdf;base64,JVBERi0=",
		PdfFileName:     "contract.pdf",
		SignatureFields: fields,
	}

	if _, err := repo.Upsert(ctx, owner, apt, in); err != nil {
		t.Fatalf("upsert: %v", err)
	}

	// Read back a FRESH copy (not the returned struct) to prove it persisted.
	got, err := repo.GetByApartment(ctx, owner, apt)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Mode != models.LeaseModePDF {
		t.Errorf("mode not persisted: %q", got.Mode)
	}
	if got.PdfDataURL == "" || got.PdfFileName != "contract.pdf" {
		t.Errorf("pdf not persisted: url=%q name=%q", got.PdfDataURL, got.PdfFileName)
	}
	if len(got.SignatureFields) != 2 {
		t.Fatalf("signature fields not persisted: got %d", len(got.SignatureFields))
	}
	if got.SignatureFields[1].Role != models.LeaseSignRoleOwner || got.SignatureFields[1].Page != 2 {
		t.Errorf("field content wrong after round-trip: %+v", got.SignatureFields[1])
	}
}
