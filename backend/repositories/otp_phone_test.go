package repositories

import (
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/models"
)

// TestPhonePartialUniqueIndex is the linchpin of the email→phone migration: the
// unique phone index must be PARTIAL so legacy rows with no phone (all "null")
// can coexist, while two real users can't share a phone.
func TestPhonePartialUniqueIndex(t *testing.T) {
	db, ctx := spendTestDB(t)
	repo := NewUserRepository(db)
	if err := repo.EnsureIndexes(ctx); err != nil {
		t.Fatalf("EnsureIndexes: %v", err)
	}

	// Two legacy-style rows with NO phone field must both insert (partial filter
	// excludes them, so they don't collide on null).
	if _, err := db.Collection("users").InsertOne(ctx, bson.M{"full_name": "legacy A"}); err != nil {
		t.Fatalf("legacy insert A: %v", err)
	}
	if _, err := db.Collection("users").InsertOne(ctx, bson.M{"full_name": "legacy B"}); err != nil {
		t.Fatalf("legacy insert B must succeed (partial index excludes null phone): %v", err)
	}

	// Two real users can't share a phone.
	u1 := &models.User{FullName: "A", Phone: "+66891234567"}
	if err := repo.Create(ctx, u1); err != nil {
		t.Fatalf("create u1: %v", err)
	}
	u2 := &models.User{FullName: "B", Phone: "+66891234567"}
	if err := repo.Create(ctx, u2); err == nil || !IsDuplicateKey(err) {
		t.Fatalf("duplicate phone must be rejected, got %v", err)
	}

	// A different phone is fine.
	u3 := &models.User{FullName: "C", Phone: "+66811112222"}
	if err := repo.Create(ctx, u3); err != nil {
		t.Fatalf("create u3 with distinct phone: %v", err)
	}

	got, err := repo.FindByPhone(ctx, "+66891234567")
	if err != nil || got.ID != u1.ID {
		t.Fatalf("FindByPhone should return u1, got %v err=%v", got, err)
	}
}

// TestOTPChallengeRepo covers upsert-by-(phone,purpose), get, delete, and that a
// re-request for the same (phone,purpose) replaces rather than duplicates.
func TestOTPChallengeRepo(t *testing.T) {
	db, ctx := spendTestDB(t)
	repo := NewOTPChallengeRepository(db)
	if err := repo.EnsureIndexes(ctx); err != nil {
		t.Fatalf("EnsureIndexes: %v", err)
	}
	phone := "+66891234567"
	exp := time.Now().UTC().Add(10 * time.Minute)

	// First register request.
	if err := repo.Upsert(ctx, &models.OTPChallenge{
		Phone: phone, Purpose: models.OTPPurposeRegister, Ref: "REF1",
		FullName: "สมชาย", PasswordHash: "hash1", ExpiresAt: exp,
	}); err != nil {
		t.Fatalf("upsert 1: %v", err)
	}
	// Re-request replaces (same phone+purpose) — must NOT create a second row.
	if err := repo.Upsert(ctx, &models.OTPChallenge{
		Phone: phone, Purpose: models.OTPPurposeRegister, Ref: "REF2",
		FullName: "สมชาย", PasswordHash: "hash2", ExpiresAt: exp,
	}); err != nil {
		t.Fatalf("upsert 2: %v", err)
	}
	n, _ := db.Collection("otp_challenges").CountDocuments(ctx, bson.M{"phone": phone, "purpose": models.OTPPurposeRegister})
	if n != 1 {
		t.Fatalf("re-request must replace, expected 1 challenge got %d", n)
	}
	got, err := repo.Get(ctx, phone, models.OTPPurposeRegister)
	if err != nil || got.Ref != "REF2" || got.PasswordHash != "hash2" {
		t.Fatalf("Get should return the latest challenge, got %+v err=%v", got, err)
	}

	// A different purpose is a separate challenge.
	if err := repo.Upsert(ctx, &models.OTPChallenge{
		Phone: phone, Purpose: models.OTPPurposeReset, Ref: "REFR", ExpiresAt: exp,
	}); err != nil {
		t.Fatalf("upsert reset: %v", err)
	}
	if _, err := repo.Get(ctx, phone, models.OTPPurposeReset); err != nil {
		t.Fatalf("reset challenge should exist: %v", err)
	}

	// Delete only removes the targeted (phone, purpose).
	if err := repo.Delete(ctx, phone, models.OTPPurposeRegister); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := repo.Get(ctx, phone, models.OTPPurposeRegister); err != ErrNotFound {
		t.Fatalf("register challenge should be gone, got %v", err)
	}
	if _, err := repo.Get(ctx, phone, models.OTPPurposeReset); err != nil {
		t.Fatalf("reset challenge must survive deletion of the register one: %v", err)
	}
}
