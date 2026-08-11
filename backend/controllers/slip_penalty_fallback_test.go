package controllers

import (
	"context"
	"math"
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

// TestSlipMatcherUsesApartmentPenaltyFallback pins the fix for the
// "paid the bill WITH penalty, got told I overpaid" incident (2026-08-11).
//
// A LEGACY bill (no due/penalty snapshot) is shown to the tenant with the
// late fee computed from the APARTMENT settings (resolveBillPenaltyTerms
// fallback) — but the slip matcher used to price it from the raw snapshot
// fields, where ComputePenalty short-circuits to 0. A tenant paying exactly
// base+penalty therefore exceeded the matcher's idea of the debt, and the
// overpay strategy announced the penalty as "โอนเกิน".
//
// Uses a THROWAWAY database; skips when Mongo is unreachable.
func TestSlipMatcherUsesApartmentPenaltyFallback(t *testing.T) {
	_ = godotenv.Load("../.env")
	uri := os.Getenv("DB_URI")
	if uri == "" {
		t.Skip("DB_URI not set — skipping Mongo integration test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Skipf("cannot connect to mongo: %v", err)
	}
	defer func() { _ = client.Disconnect(context.Background()) }()
	if err := client.Ping(ctx, nil); err != nil {
		t.Skipf("cannot ping mongo: %v", err)
	}

	db := client.Database("sabaihor_slippenaltytest")
	_ = db.Drop(ctx)
	t.Cleanup(func() {
		dropCtx, c := context.WithTimeout(context.Background(), 10*time.Second)
		defer c()
		_ = db.Drop(dropCtx)
	})

	billRepo := repositories.NewBillRepository(db)
	finRepo := repositories.NewFinanceRepository(db)
	aptRepo := repositories.NewApartmentRepository(db)

	owner := bson.NewObjectID()
	aptID := bson.NewObjectID()
	now := time.Now()

	// The apartment charges 100/วัน — this is what every tenant-facing
	// surface shows for bills without their own snapshot.
	_, err = db.Collection("apartments").InsertOne(ctx, models.Apartment{
		ID: aptID, OwnerID: owner, Name: "หอทดสอบค่าปรับ",
		TotalRooms: 5, AvailableRooms: 1, MonthlyRate: 3500,
		DueDay: 5, PenaltyPerDay: 100, PenaltyEnabled: true,
		CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed apartment: %v", err)
	}

	// Legacy bill: TWO months back, EMPTY snapshot (no due date, no penalty
	// terms) — its fallback due date (day 5 of the following month) is
	// always well past, so a penalty has definitely accrued whenever the
	// test runs.
	twoBack := now.AddDate(0, -2, 0)
	makeLegacyBill := func(t *testing.T, room bson.ObjectID, total float64) *models.Bill {
		t.Helper()
		bill := &models.Bill{
			OwnerID: owner, ApartmentID: aptID, RoomID: room, RoomNumber: "701",
			Year: twoBack.Year(), Month: int(twoBack.Month()),
			Status: models.BillStatusPending, GrandTotal: total,
			// DueDate / PenaltyPerDay / PenaltyEnabled deliberately zero.
		}
		if err := billRepo.Create(ctx, bill); err != nil {
			t.Fatalf("create legacy bill: %v", err)
		}
		return bill
	}

	// The fee the tenant was actually told, via the same fallback chain.
	fallbackDue := helpers.ComputeDueDate(twoBack.Year(), int(twoBack.Month()), 5)
	days, pen := helpers.ComputePenalty(fallbackDue, 100, true, now)
	if days <= 0 || pen <= 0 {
		t.Fatalf("test setup broken: expected an accrued penalty, got days=%d pen=%v", days, pen)
	}

	withFallback := &SlipVerifier{Bills: billRepo, Finance: finRepo, Apartments: aptRepo}

	t.Run("base+penalty settles as EXACT match, never overpay", func(t *testing.T) {
		room := bson.NewObjectID()
		bill := makeLegacyBill(t, room, 3500)

		res, err := withFallback.matchAndApply(ctx, owner, aptID, room, 3500+pen, now)
		if err != nil {
			t.Fatalf("matchAndApply: %v", err)
		}
		if len(res.PaidBillIDs) != 1 || res.PaidBillIDs[0] != bill.ID {
			t.Fatalf("want the bill closed by exact match, got %+v", res)
		}
		if res.OverpaidAmount != 0 {
			t.Fatalf("base+penalty flagged as overpay of %v — the incident bug", res.OverpaidAmount)
		}
		if res.PartialBillID != nil {
			t.Fatalf("unexpected partial credit: %+v", res)
		}
	})

	t.Run("true overpay is measured against base+penalty, not base", func(t *testing.T) {
		room := bson.NewObjectID()
		_ = makeLegacyBill(t, room, 3500)

		res, err := withFallback.matchAndApply(ctx, owner, aptID, room, 3500+pen+300, now)
		if err != nil {
			t.Fatalf("matchAndApply: %v", err)
		}
		if len(res.PaidBillIDs) != 1 {
			t.Fatalf("want the bill closed, got %+v", res)
		}
		if math.Abs(res.OverpaidAmount-300) > 0.01 {
			t.Fatalf("overpaid = %v, want 300 (surplus beyond base+penalty)", res.OverpaidAmount)
		}
	})

	t.Run("without the apartment repo the old bug reproduces (documents the fix)", func(t *testing.T) {
		room := bson.NewObjectID()
		_ = makeLegacyBill(t, room, 3500)

		noFallback := &SlipVerifier{Bills: billRepo, Finance: finRepo} // Apartments nil
		res, err := noFallback.matchAndApply(ctx, owner, aptID, room, 3500+pen, now)
		if err != nil {
			t.Fatalf("matchAndApply: %v", err)
		}
		if math.Abs(res.OverpaidAmount-pen) > 0.01 {
			t.Fatalf("expected the OLD behavior (overpay = penalty %v) without fallback, got %+v", pen, res)
		}
	})
}
