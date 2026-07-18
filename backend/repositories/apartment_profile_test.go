package repositories

import (
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/models"
)

// TestApartmentProfileUpsertRoundTrip guards the explicit-$set gotcha: every
// field must survive a save→load round-trip (a missing key would silently drop).
func TestApartmentProfileUpsertRoundTrip(t *testing.T) {
	db, ctx := spendTestDB(t)
	repo := NewApartmentProfileRepository(db)
	if err := repo.EnsureIndexes(ctx); err != nil {
		t.Fatalf("indexes: %v", err)
	}
	owner, apt := bson.NewObjectID(), bson.NewObjectID()
	in := &models.ApartmentProfile{
		BusinessName: "B", Address: "A", ContactLine: "C",
		LogoDataURL: "L", LogoSize: 77,
		BankAccountName: "N", BankAccountNameEn: "NE", BankAccountNumber: "123",
		BankName: "SCB", BankID: "014",
		QrDataURL: "Q", QrCaption: "cap", PromptPayID: "089", PromptPayIDKind: "phone",
	}
	if _, err := repo.Upsert(ctx, owner, apt, in); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	got, err := repo.GetByApartment(ctx, owner, apt)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.BusinessName != "B" || got.Address != "A" || got.ContactLine != "C" ||
		got.LogoDataURL != "L" || got.LogoSize != 77 ||
		got.BankAccountName != "N" || got.BankAccountNameEn != "NE" || got.BankAccountNumber != "123" ||
		got.BankName != "SCB" || got.BankID != "014" ||
		got.QrDataURL != "Q" || got.QrCaption != "cap" || got.PromptPayID != "089" || got.PromptPayIDKind != "phone" {
		t.Fatalf("a field was dropped on round-trip: %+v", got)
	}
	// Second upsert replaces (single doc per apartment).
	if _, err := repo.Upsert(ctx, owner, apt, &models.ApartmentProfile{BusinessName: "B2"}); err != nil {
		t.Fatalf("upsert 2: %v", err)
	}
	got2, _ := repo.GetByApartment(ctx, owner, apt)
	if got2.BusinessName != "B2" || got2.Address != "" {
		t.Fatalf("upsert must replace wholesale, got %+v", got2)
	}
	n, _ := db.Collection("apartment_profiles").CountDocuments(ctx, bson.M{"owner_id": owner, "apartment_id": apt})
	if n != 1 {
		t.Fatalf("expected exactly 1 profile doc, got %d", n)
	}
}
