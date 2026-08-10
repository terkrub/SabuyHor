package controllers

import (
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/models"
)

// Overpay strategy boundary: a slip must exceed the room's ENTIRE debt
// (beyond the 1-satang tolerance) before the overpay path may claim it —
// exact totals belong to the cumulative matcher (no surplus), and anything
// smaller stays with exact/partial/review.
func TestTotalPendingResidualAndOverpayBoundary(t *testing.T) {
	b1 := models.Bill{ID: bson.NewObjectID(), GrandTotal: 1000}
	b2 := models.Bill{ID: bson.NewObjectID(), GrandTotal: 800, PaidAmount: 300, ExpectedTotal: 800}
	oldest := []models.Bill{b1, b2}
	penalty := map[bson.ObjectID]float64{b1.ID: 50, b2.ID: 0}

	// b1 owes 1000+50, b2 owes 800-300.
	total := totalPendingResidual(oldest, penalty)
	if total != 1550 {
		t.Fatalf("totalPendingResidual = %v, want 1550", total)
	}

	overpays := func(amount float64) bool { return total > 0 && amount > total+0.01 }
	if overpays(1550) {
		t.Error("exact total must NOT be overpay (cumulative handles it, no surplus)")
	}
	if overpays(1550.005) {
		t.Error("within 1-satang tolerance must NOT be overpay")
	}
	if !overpays(1600) {
		t.Error("1600 > 1550 must be overpay (surplus 50)")
	}
	if overpays(1200) {
		t.Error("less than total must never be overpay")
	}

	// A room with nothing pending can never 'overpay'.
	if empty := totalPendingResidual(nil, nil); empty != 0 {
		t.Fatalf("empty room residual = %v, want 0", empty)
	}
}
