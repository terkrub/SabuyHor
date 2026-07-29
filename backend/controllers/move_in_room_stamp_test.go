package controllers

import (
	"testing"

	"sabuyhor/backend/models"
)

// The move-in bill's deposit/keycard lines stamp room.deposit + room.key_cards
// (the room info the owner sees, and the move-out settlement's prefill source).
// These matchers must catch the default template's canonical ids and sensible
// custom labels — and never mistake a key deposit or reservation credit for
// the room deposit.
func TestMoveInRoomStampLineMatchers(t *testing.T) {
	cases := []struct {
		name      string
		line      models.GeneratedBillLine
		isDeposit bool
		isKeyCard bool
	}{
		{"canonical deposit id", models.GeneratedBillLine{ItemID: "deposit", Label: "เงินประกัน"}, true, false},
		{"canonical keycard id", models.GeneratedBillLine{ItemID: "keycard", Label: "ค่าคีย์การ์ด"}, false, true},
		{"custom deposit label", models.GeneratedBillLine{ItemID: "item_a1b2c3d4", Label: "ค่ามัดจำห้อง"}, true, false},
		{"custom insurance label", models.GeneratedBillLine{ItemID: "item_ffff0000", Label: "เงินประกันความเสียหาย"}, true, false},
		{"key deposit is NOT room deposit", models.GeneratedBillLine{ItemID: "item_12345678", Label: "ค่ามัดจำกุญแจ"}, false, true},
		{"keycard deposit is NOT room deposit", models.GeneratedBillLine{ItemID: "item_87654321", Label: "มัดจำคีย์การ์ด"}, false, true},
		{"reservation credit is neither", models.GeneratedBillLine{ItemID: "reservation_x", Label: "ค่าจองห้อง (มัดจำการจอง)"}, false, false},
		{"rent is neither", models.GeneratedBillLine{ItemID: "rent", Label: "ค่าเช่าห้อง"}, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isDepositBillLine(tc.line); got != tc.isDeposit {
				t.Errorf("isDepositBillLine(%q/%q) = %v, want %v", tc.line.ItemID, tc.line.Label, got, tc.isDeposit)
			}
			if got := isKeyCardBillLine(tc.line); got != tc.isKeyCard {
				t.Errorf("isKeyCardBillLine(%q/%q) = %v, want %v", tc.line.ItemID, tc.line.Label, got, tc.isKeyCard)
			}
		})
	}
}
