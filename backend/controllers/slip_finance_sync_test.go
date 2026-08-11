package controllers

import (
	"context"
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

// TestSlipAutoVerifySyncsFinanceEntry closes the gap that caused the original
// bug: a bill closed by an auto-verified slip left its FinanceEntry stuck at
// "pending", so the payment showed as paid in bill history but never appeared
// as income on the finance page. Every OTHER path that closes a bill synced the
// ledger; the slip verifier had no Finance repository at all.
//
// Before this test existed, deleting both syncFinancePaid calls — or dropping
// `Finance: financeRepo` in main.go — left `go test ./...` completely green, so
// the same regression could walk straight back in.
//
// matchAndApply only touches s.Bills and s.Finance, so the verifier can be
// built with just those two: no EasySlip, no LINE. Uses a THROWAWAY database
// dropped at both ends; skips when Mongo is unreachable.
func TestSlipAutoVerifySyncsFinanceEntry(t *testing.T) {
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

	db := client.Database("sabaihor_slipfinancetest")
	_ = db.Drop(ctx)
	t.Cleanup(func() {
		dropCtx, c := context.WithTimeout(context.Background(), 10*time.Second)
		defer c()
		_ = db.Drop(dropCtx)
	})

	billRepo := repositories.NewBillRepository(db)
	finRepo := repositories.NewFinanceRepository(db)
	verifier := &SlipVerifier{Bills: billRepo, Finance: finRepo}

	owner := bson.NewObjectID()
	apt := bson.NewObjectID()

	// makeBill creates a pending bill WITH a linked pending ledger entry —
	// exactly what BillController.Create produces.
	makeBill := func(t *testing.T, room bson.ObjectID, month int, total float64) (*models.Bill, bson.ObjectID) {
		t.Helper()
		bill := &models.Bill{
			OwnerID:     owner,
			ApartmentID: apt,
			RoomID:      room,
			RoomNumber:  "101",
			Year:        2026,
			Month:       month,
			Status:      models.BillStatusPending,
			GrandTotal:  total,
			// Due in the future so no penalty accrues — penalties are orthogonal
			// to ledger syncing and would perturb the exact-match amounts.
			DueDate: time.Now().UTC().Add(72 * time.Hour).Format("2006-01-02"),
		}
		if err := billRepo.Create(ctx, bill); err != nil {
			t.Fatalf("create bill: %v", err)
		}
		entry := &models.FinanceEntry{
			OwnerID:     owner,
			ApartmentID: apt,
			Type:        models.FinanceTypeIncome,
			Status:      models.FinanceStatusPending,
			Category:    "bill",
			BillID:      &bill.ID,
			RoomID:      &room,
			Amount:      int64(total),
			Year:        2026,
			Month:       month,
			OccurredAt:  time.Now().UTC(),
		}
		if err := finRepo.Create(ctx, entry); err != nil {
			t.Fatalf("create finance entry: %v", err)
		}
		if err := billRepo.SetFinanceEntryID(ctx, bill.ID, entry.ID); err != nil {
			t.Fatalf("link finance entry: %v", err)
		}
		return bill, entry.ID
	}

	assertEntry := func(t *testing.T, id bson.ObjectID, want models.FinanceEntryStatus, why string) {
		t.Helper()
		got, err := finRepo.GetOwned(ctx, owner, id)
		if err != nil {
			t.Fatalf("load finance entry: %v", err)
		}
		if got.Status != want {
			t.Fatalf("finance entry status = %q, want %q — %s", got.Status, want, why)
		}
	}

	assertBill := func(t *testing.T, id bson.ObjectID, want models.BillStatus) {
		t.Helper()
		got, err := billRepo.GetByID(ctx, owner, id)
		if err != nil {
			t.Fatalf("load bill: %v", err)
		}
		if got.Status != want {
			t.Fatalf("bill status = %q, want %q", got.Status, want)
		}
	}

	t.Run("single-bill exact match syncs the ledger", func(t *testing.T) {
		room := bson.NewObjectID()
		bill, entryID := makeBill(t, room, 1, 3500)

		res, err := verifier.matchAndApply(ctx, owner, apt, room, 3500, time.Now())
		if err != nil {
			t.Fatalf("matchAndApply: %v", err)
		}
		if res == nil || len(res.PaidBillIDs) != 1 {
			t.Fatalf("expected exactly one bill closed, got %+v", res)
		}
		assertBill(t, bill.ID, models.BillStatusPaid)
		assertEntry(t, entryID, models.FinanceStatusPaid,
			"an auto-verified slip must book the payment as income, not leave it pending")
	})

	// The case that catches a HALF-applied fix — the original bug's exact shape
	// was "one code path syncs, another doesn't".
	t.Run("cumulative multi-bill syncs EVERY closed bill's ledger", func(t *testing.T) {
		room := bson.NewObjectID()
		b1, e1 := makeBill(t, room, 2, 1200)
		b2, e2 := makeBill(t, room, 3, 800)

		res, err := verifier.matchAndApply(ctx, owner, apt, room, 2000, time.Now())
		if err != nil {
			t.Fatalf("matchAndApply: %v", err)
		}
		if res == nil || len(res.PaidBillIDs) != 2 {
			t.Fatalf("expected both bills closed by the 2000 slip, got %+v", res)
		}
		assertBill(t, b1.ID, models.BillStatusPaid)
		assertBill(t, b2.ID, models.BillStatusPaid)
		assertEntry(t, e1, models.FinanceStatusPaid, "first bill of a cumulative match")
		assertEntry(t, e2, models.FinanceStatusPaid, "second bill of a cumulative match")
	})

	// A partial payment leaves the bill open, so the ledger entry MUST stay
	// pending — but the money that DID arrive has to be visible, otherwise
	// received cash appears nowhere in accounting.
	t.Run("partial payment stays pending but records what was received", func(t *testing.T) {
		room := bson.NewObjectID()
		bill, entryID := makeBill(t, room, 4, 3000)

		res, err := verifier.matchAndApply(ctx, owner, apt, room, 1000, time.Now())
		if err != nil {
			t.Fatalf("matchAndApply: %v", err)
		}
		if res == nil || res.PartialBillID == nil {
			t.Fatalf("expected a partial credit, got %+v", res)
		}
		assertBill(t, bill.ID, models.BillStatusPending)
		assertEntry(t, entryID, models.FinanceStatusPending,
			"the bill is still open, so the income must NOT be booked yet")

		got, err := finRepo.GetOwned(ctx, owner, entryID)
		if err != nil {
			t.Fatalf("load entry: %v", err)
		}
		if got.ReceivedAmount != 1000 {
			t.Fatalf("receivedAmount = %d, want 1000 — money arrived and must be visible", got.ReceivedAmount)
		}
	})

	// THE PENALTY GAP: a bill closed for MORE than its face value (rent + late
	// fee) must book the full collected amount. Setting only status left the
	// ledger at the original amount, silently dropping every penalty collected.
	t.Run("a collected late penalty is booked as income", func(t *testing.T) {
		room := bson.NewObjectID()
		// The due date must be built in BANGKOK time: ComputePenalty truncates
		// both sides to start-of-day in Asia/Bangkok, so deriving it from
		// time.Now().UTC() made this test off-by-one-day (and therefore
		// failing) whenever it ran between 00:00 and 07:00 Bangkok — the UTC
		// date is still the previous day in that window.
		bkk, lerr := time.LoadLocation("Asia/Bangkok")
		if lerr != nil {
			t.Fatalf("load Bangkok tz: %v", lerr)
		}
		nowBkk := time.Now().In(bkk)
		bill := &models.Bill{
			OwnerID: owner, ApartmentID: apt, RoomID: room, RoomNumber: "9",
			Year: 2026, Month: 8,
			Status:     models.BillStatusPending,
			GrandTotal: 500,
			// Overdue by exactly 10 Bangkok days at 30/day → 300 penalty.
			DueDate:        nowBkk.AddDate(0, 0, -10).Format("2006-01-02"),
			PenaltyPerDay:  30,
			PenaltyEnabled: true,
		}
		if err := billRepo.Create(ctx, bill); err != nil {
			t.Fatalf("create bill: %v", err)
		}
		entry := &models.FinanceEntry{
			OwnerID: owner, ApartmentID: apt,
			Type: models.FinanceTypeIncome, Status: models.FinanceStatusPending,
			Category: "bill", BillID: &bill.ID, RoomID: &room,
			Amount: 500, // face value at issue — the penalty didn't exist yet
			Year:   2026, Month: 8, OccurredAt: time.Now().UTC(),
		}
		if err := finRepo.Create(ctx, entry); err != nil {
			t.Fatalf("create entry: %v", err)
		}
		if err := billRepo.SetFinanceEntryID(ctx, bill.ID, entry.ID); err != nil {
			t.Fatalf("link entry: %v", err)
		}

		days, penalty := helpers.ComputePenalty(bill.DueDate, 30, true, time.Now())
		if days != 10 || penalty != 300 {
			t.Fatalf("setup expected 10 overdue days / 300 penalty, got %d / %.0f "+
				"(due=%s) — check the Bangkok date arithmetic above", days, penalty, bill.DueDate)
		}
		owed := bill.GrandTotal + penalty // 800

		res, err := verifier.matchAndApply(ctx, owner, apt, room, owed, time.Now())
		if err != nil {
			t.Fatalf("matchAndApply: %v", err)
		}
		if res == nil || len(res.PaidBillIDs) != 1 {
			t.Fatalf("%.0f should close the 500+%.0f bill, got %+v", owed, penalty, res)
		}
		assertBill(t, bill.ID, models.BillStatusPaid)

		got, err := finRepo.GetOwned(ctx, owner, entry.ID)
		if err != nil {
			t.Fatalf("load entry: %v", err)
		}
		if got.Status != models.FinanceStatusPaid {
			t.Fatalf("entry status = %q, want paid", got.Status)
		}
		if got.Amount != int64(owed) {
			t.Fatalf("ledger booked %d THB, want 800 — the 300 penalty the tenant "+
				"actually paid must reach income, not be silently dropped", got.Amount)
		}
	})

	// THE MONEY-LOSING REGRESSION: a partially-paid bill breaks the cumulative
	// run, so it must NOT be closed by a slip that only covered the later bills.
	// B0 residual 3000 (excluded), B1 1200, B2 800; a 2000 slip covers B1+B2.
	t.Run("cumulative must not close the excluded partially-paid bill", func(t *testing.T) {
		room := bson.NewObjectID()
		b0, e0 := makeBill(t, room, 5, 3500)
		b1, e1 := makeBill(t, room, 6, 1200)
		b2, e2 := makeBill(t, room, 7, 800)

		// Put B0 into partial-pay state (500 of 3500 received).
		if _, err := billRepo.ApplyPayment(ctx, owner, b0.ID, repositories.BillPayment{
			AmountToCredit:    500,
			LockExpectedTotal: 3500,
		}); err != nil {
			t.Fatalf("seed partial payment: %v", err)
		}

		res, err := verifier.matchAndApply(ctx, owner, apt, room, 2000, time.Now())
		if err != nil {
			t.Fatalf("matchAndApply: %v", err)
		}
		if res == nil || len(res.PaidBillIDs) != 2 {
			t.Fatalf("a 2000 slip must close exactly B1+B2, got %+v", res)
		}
		assertBill(t, b0.ID, models.BillStatusPending)
		assertEntry(t, e0, models.FinanceStatusPending,
			"B0 was EXCLUDED from the sum — closing it would forgive 3000 THB and book it as income")
		assertBill(t, b1.ID, models.BillStatusPaid)
		assertBill(t, b2.ID, models.BillStatusPaid)
		assertEntry(t, e1, models.FinanceStatusPaid, "B1 was covered by the slip")
		assertEntry(t, e2, models.FinanceStatusPaid, "B2 was covered by the slip")
	})
}
