package controllers

import (
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/models"
)

// Regression for the หัก merge: the modal seeds its rows from the template
// and sends them back with the template item ids, so those rows must
// OVERRIDE the template defaults — zeroing a 1000฿ deduction used to
// resurrect it, and leaving it untouched used to double-charge it.
func TestBuildMoveInDeductionLines(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	tpl := []models.BillItem{
		{ID: "ded_advance", Label: "หักค่าเช่าล่วงหน้า", UnitPrice: 1000, DefaultQty: 1},
		{ID: "ded_floor", Label: "หักขั้นต่ำ", UnitPrice: 100, DefaultQty: 1, MinCharge: f(500)},
		{ID: "ded_zero", Label: "แถวว่าง", UnitPrice: 0, DefaultQty: 0},
	}

	total := func(lines []models.DeductionLine) float64 {
		var s float64
		for _, d := range lines {
			s += d.Amount
		}
		return s
	}

	t.Run("zeroed template row stays removed", func(t *testing.T) {
		lines := buildMoveInDeductionLines(tpl, nil, []models.DeductionLine{
			{ItemID: "ded_advance", Label: "หักค่าเช่าล่วงหน้า", Amount: 0},
			{ItemID: "ded_floor", Label: "หักขั้นต่ำ", Amount: 0},
		})
		if len(lines) != 0 {
			t.Fatalf("want no lines after zeroing all, got %+v", lines)
		}
	})

	t.Run("untouched row is not doubled", func(t *testing.T) {
		lines := buildMoveInDeductionLines(tpl, nil, []models.DeductionLine{
			{ItemID: "ded_advance", Label: "หักค่าเช่าล่วงหน้า", Amount: 1000},
			{ItemID: "ded_floor", Label: "หักขั้นต่ำ", Amount: 500},
		})
		if got := total(lines); got != 1500 {
			t.Fatalf("want total 1500 (no doubling), got %v from %+v", got, lines)
		}
		if len(lines) != 2 {
			t.Fatalf("want 2 lines, got %+v", lines)
		}
	})

	t.Run("edited amount replaces the default", func(t *testing.T) {
		lines := buildMoveInDeductionLines(tpl, nil, []models.DeductionLine{
			{ItemID: "ded_advance", Label: "หักค่าเช่าล่วงหน้า", Amount: 250},
			{ItemID: "ded_floor", Amount: 0},
		})
		if len(lines) != 1 || lines[0].Amount != 250 || lines[0].ItemID != "ded_advance" {
			t.Fatalf("want single 250 line, got %+v", lines)
		}
	})

	t.Run("omitted template items keep defaults incl. min charge", func(t *testing.T) {
		lines := buildMoveInDeductionLines(tpl, nil, nil)
		if got := total(lines); got != 1500 { // 1000 + max(100, 500-min)
			t.Fatalf("want defaults 1500, got %v from %+v", got, lines)
		}
	})

	t.Run("custom rows append; blank/zero customs drop", func(t *testing.T) {
		lines := buildMoveInDeductionLines(tpl, nil, []models.DeductionLine{
			{ItemID: "ded_advance", Amount: 0},
			{ItemID: "ded_floor", Amount: 0},
			{ItemID: "my_custom", Label: "ส่วนลดพิเศษ", Amount: 300},
			{ItemID: "", Label: "ไม่มีจำนวน", Amount: 0},
			{ItemID: "", Label: "", Amount: 99},
		})
		if len(lines) != 1 || lines[0].ItemID != "my_custom" || lines[0].Amount != 300 {
			t.Fatalf("want only the 300 custom line, got %+v", lines)
		}
	})

	t.Run("reservation credit is always folded in", func(t *testing.T) {
		res := &models.Reservation{ID: bson.NewObjectID(), ReservationNumber: "RS-1", Total: 700}
		lines := buildMoveInDeductionLines(tpl, res, []models.DeductionLine{
			{ItemID: "ded_advance", Amount: 0},
			{ItemID: "ded_floor", Amount: 0},
		})
		if len(lines) != 1 || lines[0].Amount != 700 {
			t.Fatalf("want only the reservation line, got %+v", lines)
		}
	})
}
