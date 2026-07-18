package main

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

func migrationTestDB(t *testing.T) (*mongo.Database, context.Context) {
	t.Helper()
	_ = godotenv.Load("../../.env")
	uri := os.Getenv("DB_URI")
	if uri == "" {
		t.Skip("DB_URI not set — skipping Mongo integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	t.Cleanup(cancel)
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Skipf("cannot connect: %v", err)
	}
	t.Cleanup(func() { _ = client.Disconnect(context.Background()) })
	if err := client.Ping(ctx, nil); err != nil {
		t.Skipf("cannot ping: %v", err)
	}
	db := client.Database("sabaihor_profilemigtest")
	_ = db.Drop(ctx)
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = db.Drop(c)
	})
	return db, ctx
}

func TestMigrateApartmentProfiles(t *testing.T) {
	db, ctx := migrationTestDB(t)
	owner, apt := bson.NewObjectID(), bson.NewObjectID()

	// Bill template: has business + QR + promptpay + bank_name + slip-verify ON.
	_, _ = db.Collection("bill_templates").InsertOne(ctx, bson.M{
		"owner_id": owner, "apartment_id": apt,
		"business_name": "BILL", "qr_data_url": "BILLQR", "prompt_pay_id": "089",
		"bank_name": "SCB", "logo_size": int32(60),
		"slip_verify_enabled": true, "title": "ใบแจ้งหนี้",
	})
	// Move-in template: business blank (so bill wins) but has a bank account number
	// that only it carries (so the profile picks it via first-non-empty).
	_, _ = db.Collection("move_in_templates").InsertOne(ctx, bson.M{
		"owner_id": owner, "apartment_id": apt,
		"business_name": "", "bank_account_number": "MOVEINACCT", "notice": "keep me",
	})

	n, err := migrateApartmentProfiles(ctx, db)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1 migrated apartment, got %d", n)
	}

	// Profile: first-non-empty across templates.
	var prof bson.M
	if err := db.Collection("apartment_profiles").FindOne(ctx, bson.M{"owner_id": owner, "apartment_id": apt}).Decode(&prof); err != nil {
		t.Fatalf("profile not created: %v", err)
	}
	if prof["business_name"] != "BILL" || prof["qr_data_url"] != "BILLQR" || prof["prompt_pay_id"] != "089" ||
		prof["bank_name"] != "SCB" || prof["bank_account_number"] != "MOVEINACCT" {
		t.Fatalf("profile not backfilled first-non-empty: %+v", prof)
	}

	// Bill template shared fields cleared, but slip-verify + title preserved.
	var bill bson.M
	_ = db.Collection("bill_templates").FindOne(ctx, bson.M{"owner_id": owner, "apartment_id": apt}).Decode(&bill)
	if bill["business_name"] != "" || bill["qr_data_url"] != "" || bill["prompt_pay_id"] != "" {
		t.Fatalf("bill shared fields not cleared: %+v", bill)
	}
	if bill["slip_verify_enabled"] != true || bill["title"] != "ใบแจ้งหนี้" {
		t.Fatalf("bill-only fields must be preserved: %+v", bill)
	}

	// Move-in template shared fields cleared, feature field (notice) preserved.
	var mv bson.M
	_ = db.Collection("move_in_templates").FindOne(ctx, bson.M{"owner_id": owner, "apartment_id": apt}).Decode(&mv)
	if mv["bank_account_number"] != "" {
		t.Fatalf("move-in shared field not cleared: %+v", mv)
	}
	if mv["notice"] != "keep me" {
		t.Fatalf("move-in feature field must survive: %+v", mv)
	}

	// Idempotent: a second run migrates nothing (profile already exists).
	n2, _ := migrateApartmentProfiles(ctx, db)
	if n2 != 0 {
		t.Fatalf("second run must be a no-op, migrated %d", n2)
	}
}
