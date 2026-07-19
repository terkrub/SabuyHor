package controllers

import (
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/models"
)

// bills builds an oldest-first slice from (grandTotal, paidAmount) pairs, plus
// a zero-penalty map — penalties are orthogonal to the windowing logic here.
func bills(spec ...[2]float64) ([]models.Bill, map[bson.ObjectID]float64) {
	out := make([]models.Bill, len(spec))
	pen := make(map[bson.ObjectID]float64, len(spec))
	for i, s := range spec {
		id := bson.NewObjectID()
		out[i] = models.Bill{ID: id, GrandTotal: s[0], PaidAmount: s[1]}
		pen[id] = 0
	}
	return out, pen
}

// THE REGRESSION THIS FILE EXISTS FOR.
//
// A partially-paid bill breaks the cumulative run, so the summed window starts
// AFTER it. The old code tracked only the running sum and then applied payment
// from index 0 — closing the excluded bill with money that never covered it.
//
// B0: grandTotal 3500, already paid 500 → residual 3000, EXCLUDED from the sum
// B1: residual 1200
// B2: residual  800
// Slip: 2000 == B1 + B2.
//
// The window must be [1,2]. If it starts at 0, a 2000 THB payment closes
// 5000 THB of debt and B0's 3000 THB balance silently vanishes.
func TestCumulativeWindow_ExcludesPartiallyPaidBillFromApply(t *testing.T) {
	bs, pen := bills([2]float64{3500, 500}, [2]float64{1200, 0}, [2]float64{800, 0})

	start, end, ok := cumulativeWindow(bs, pen, 2000)
	if !ok {
		t.Fatal("B1+B2 == 2000 should match cumulatively")
	}
	if start != 1 {
		t.Fatalf("window must START AFTER the partially-paid bill: got start=%d, want 1 "+
			"(start=0 closes B0's 3000 THB residual with money that never covered it)", start)
	}
	if end != 2 {
		t.Fatalf("window end = %d, want 2", end)
	}
}

// The ordinary case: no partial payments, a clean prefix match.
func TestCumulativeWindow_PlainPrefix(t *testing.T) {
	bs, pen := bills([2]float64{1200, 0}, [2]float64{800, 0}, [2]float64{500, 0})

	start, end, ok := cumulativeWindow(bs, pen, 2000)
	if !ok || start != 0 || end != 1 {
		t.Fatalf("B0+B1 == 2000 → window [0,1], got start=%d end=%d ok=%v", start, end, ok)
	}
}

// A single bill is a one-element window (the cumulative path can legitimately
// resolve what the single-bill pass already handles).
func TestCumulativeWindow_SingleBill(t *testing.T) {
	bs, pen := bills([2]float64{1200, 0}, [2]float64{800, 0})

	start, end, ok := cumulativeWindow(bs, pen, 1200)
	if !ok || start != 0 || end != 0 {
		t.Fatalf("want window [0,0], got start=%d end=%d ok=%v", start, end, ok)
	}
}

// Overshooting abandons the strategy — closing fewer bills automatically is
// the safer error. Locks the conservative behaviour against a future
// "improvement" that restarts the window and closes more.
func TestCumulativeWindow_OvershootGivesUp(t *testing.T) {
	bs, pen := bills([2]float64{5000, 0}, [2]float64{300, 0})

	if _, _, ok := cumulativeWindow(bs, pen, 300); ok {
		t.Fatal("B0 alone overshoots 300 → must abandon, not skip ahead to B1")
	}
}

// Two partially-paid bills in a row: the window restarts past BOTH.
func TestCumulativeWindow_ConsecutivePartialsRestartWindow(t *testing.T) {
	bs, pen := bills(
		[2]float64{3000, 100},
		[2]float64{2000, 50},
		[2]float64{700, 0},
		[2]float64{300, 0},
	)

	start, end, ok := cumulativeWindow(bs, pen, 1000)
	if !ok || start != 2 || end != 3 {
		t.Fatalf("want window [2,3] (B2+B3 == 1000), got start=%d end=%d ok=%v", start, end, ok)
	}
}

// A trailing partially-paid bill must not be swept into a window that already
// matched before reaching it.
func TestCumulativeWindow_StopsAtMatchBeforeTrailingPartial(t *testing.T) {
	bs, pen := bills([2]float64{600, 0}, [2]float64{400, 0}, [2]float64{9000, 1000})

	start, end, ok := cumulativeWindow(bs, pen, 1000)
	if !ok || start != 0 || end != 1 {
		t.Fatalf("want window [0,1], got start=%d end=%d ok=%v", start, end, ok)
	}
}

// No match at all.
func TestCumulativeWindow_NoMatch(t *testing.T) {
	bs, pen := bills([2]float64{1200, 0}, [2]float64{800, 0})

	if _, _, ok := cumulativeWindow(bs, pen, 1500); ok {
		t.Fatal("1500 matches no contiguous run — must not match")
	}
}
