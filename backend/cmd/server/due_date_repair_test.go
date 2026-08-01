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

// TestApplyDueMonthRepair pins every guard rail of the one-shot due-month
// shift: day preserved, admin-moved dates untouched, paid bills untouched,
// and NEVER a past due date (that would mean instant penalty + reminders).
func TestApplyDueMonthRepair(t *testing.T) {
	_ = godotenv.Load("../../.env")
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
	db := client.Database("sabaihor_duedaterepairtest")
	_ = db.Drop(ctx)
	t.Cleanup(func() {
		c, cc := context.WithTimeout(context.Background(), 10*time.Second)
		defer cc()
		_ = db.Drop(c)
	})

	// "Today" is pinned to 1 Aug 2026 Bangkok — the day the owner reported.
	bkk, _ := time.LoadLocation("Asia/Bangkok")
	now := time.Date(2026, 8, 1, 10, 0, 0, 0, bkk)

	bills := db.Collection("bills")
	seed := []any{
		// 1. The bug case: Aug bill due 5 Sep → must become 5 Aug.
		bson.M{"_id": bson.NewObjectID(), "bill_number": "A101", "status": "pending",
			"month": 8, "year": 2026, "due_date": "2026-09-05"},
		// 2. Admin-negotiated DAY on the buggy month: Aug bill due 10 Sep →
		//    10 Aug (month moves, the negotiated day survives).
		bson.M{"_id": bson.NewObjectID(), "bill_number": "A102", "status": "pending",
			"month": 8, "year": 2026, "due_date": "2026-09-10"},
		// 3. July bill due 5 Aug: shifting would give 5 Jul = the PAST →
		//    must stay 5 Aug (no instant penalty).
		bson.M{"_id": bson.NewObjectID(), "bill_number": "A103", "status": "pending",
			"month": 7, "year": 2026, "due_date": "2026-08-05"},
		// 4. Paid bill on the old convention: history — untouched.
		bson.M{"_id": bson.NewObjectID(), "bill_number": "A104", "status": "paid",
			"month": 8, "year": 2026, "due_date": "2026-09-05"},
		// 5. Admin already moved it OUT of the period+1 signature (2-month
		//    extension): untouched.
		bson.M{"_id": bson.NewObjectID(), "bill_number": "A105", "status": "pending",
			"month": 8, "year": 2026, "due_date": "2026-10-05"},
		// 6. Already same-month (admin fixed by hand): untouched.
		bson.M{"_id": bson.NewObjectID(), "bill_number": "A106", "status": "pending",
			"month": 8, "year": 2026, "due_date": "2026-08-10"},
		// 7. December period, due 5 Jan next year → 5 Dec (year edge)…
		//    but 5 Dec 2026 is AFTER 1 Aug "today", so it shifts.
		bson.M{"_id": bson.NewObjectID(), "bill_number": "A107", "status": "pending",
			"month": 12, "year": 2026, "due_date": "2027-01-05"},
		// 8. Day-31 admin date on the buggy month, target month shorter:
		//    Aug bill due 31 Sep is impossible, but 30 Sep → 30 Aug fine;
		//    use Feb-target style clamp: month 2/2027 bill due 30 Mar 2027 →
		//    clamped to 28 Feb 2027 (future vs pinned today).
		bson.M{"_id": bson.NewObjectID(), "bill_number": "A108", "status": "pending",
			"month": 2, "year": 2027, "due_date": "2027-03-30"},
	}
	if _, err := bills.InsertMany(ctx, seed); err != nil {
		t.Fatalf("seed: %v", err)
	}

	n, err := applyDueMonthRepair(ctx, db, now)
	if err != nil {
		t.Fatalf("repair: %v", err)
	}
	if n != 4 {
		t.Errorf("repaired %d bills, want 4 (A101, A102, A107, A108)", n)
	}

	want := map[string]string{
		"A101": "2026-08-05",
		"A102": "2026-08-10",
		"A103": "2026-08-05",
		"A104": "2026-09-05",
		"A105": "2026-10-05",
		"A106": "2026-08-10",
		"A107": "2026-12-05",
		"A108": "2027-02-28",
	}
	for num, exp := range want {
		var got struct {
			DueDate string `bson:"due_date"`
		}
		if err := bills.FindOne(ctx, bson.M{"bill_number": num}).Decode(&got); err != nil {
			t.Fatalf("reload %s: %v", num, err)
		}
		if got.DueDate != exp {
			t.Errorf("%s: due_date = %s, want %s", num, got.DueDate, exp)
		}
	}

	// Second run must be a no-op — shifted bills no longer match the
	// period+1 signature.
	n2, err := applyDueMonthRepair(ctx, db, now)
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if n2 != 0 {
		t.Errorf("second run repaired %d bills, want 0 (idempotent)", n2)
	}
}
