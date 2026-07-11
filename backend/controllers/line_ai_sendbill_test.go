package controllers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/models"
)

// buildTenantBillMessages is what send_my_bill pushes to the tenant. These
// tests pin the rendered content (penalty breakdown, absolute view link, QR
// skipped when the store/QR is absent) WITHOUT a DB or LLM — Attachments nil
// makes storeBillQRAttachment a no-op, so no network / Mongo is touched.

func flexBodyJSON(t *testing.T, msgs []map[string]any) string {
	t.Helper()
	b, err := json.Marshal(msgs)
	if err != nil {
		t.Fatalf("marshal messages: %v", err)
	}
	return string(b)
}

func baseTenantBill() *models.Bill {
	return &models.Bill{
		ID:         bson.NewObjectID(),
		RoomNumber: "101",
		TenantName: "สมชาย",
		Year:       2026,
		Month:      6,
		BillNumber: "101-2026-06-25",
		GrandTotal: 3715,
		Status:     models.BillStatusPending,
		TemplateSnapshot: models.BillTemplateSnapshot{
			BusinessName: "หอพัก M House",
			DueNotice:    "กรุณาชำระภายในวันที่ 5",
			// No QrDataURL → storeBillQRAttachment returns "" and the QR
			// bubble is skipped, keeping this test offline.
		},
	}
}

func TestBuildTenantBillMessages_OverdueBreakdown(t *testing.T) {
	h := &LineAIHandler{JWTSecret: "test-secret", BaseURL: "https://sabaihor.test"}

	bill := baseTenantBill()
	// Due 10 days ago, 100/day penalty enabled → live fee 1,000.
	bill.DueDate = time.Now().AddDate(0, 0, -10).Format("2006-01-02")
	bill.PenaltyPerDay = 100
	bill.PenaltyEnabled = true

	apt := &models.Apartment{ID: bson.NewObjectID()}
	msgs := h.buildTenantBillMessages(context.Background(), bson.NewObjectID(), apt.ID, bill, apt)

	if len(msgs) != 1 {
		t.Fatalf("expected 1 message (flex only, QR skipped), got %d", len(msgs))
	}
	s := flexBodyJSON(t, msgs)

	if !strings.Contains(s, "ค่าปรับล่าช้า") || !strings.Contains(s, "3,715.00") || !strings.Contains(s, "4,715.00") {
		t.Errorf("overdue breakdown (base 3,715 + net 4,715) missing: %s", s)
	}
	if !strings.Contains(s, "เกินกำหนดชำระ") {
		t.Errorf("overdue alert band missing")
	}
	// Absolute, correctly-kinded public link on the button.
	if !strings.Contains(s, "https://sabaihor.test/b/") {
		t.Errorf("absolute view link missing: %s", s)
	}
	// annotate mutated the bill so the caller can report the true total.
	if bill.PenaltyAmount != 1000 || bill.DaysOverdue != 10 {
		t.Errorf("bill not annotated: penalty=%v days=%d", bill.PenaltyAmount, bill.DaysOverdue)
	}
}

func TestBuildTenantBillMessages_CleanBillNoPenalty(t *testing.T) {
	h := &LineAIHandler{JWTSecret: "test-secret", BaseURL: "https://sabaihor.test"}

	bill := baseTenantBill()
	bill.DueDate = time.Now().AddDate(0, 0, 5).Format("2006-01-02") // not due yet
	bill.PenaltyPerDay = 100
	bill.PenaltyEnabled = true

	apt := &models.Apartment{ID: bson.NewObjectID()}
	msgs := h.buildTenantBillMessages(context.Background(), bson.NewObjectID(), apt.ID, bill, apt)
	s := flexBodyJSON(t, msgs)

	if strings.Contains(s, "ค่าปรับล่าช้า") || strings.Contains(s, "เกินกำหนดชำระ") {
		t.Errorf("clean bill must not show penalty artifacts: %s", s)
	}
	if !strings.Contains(s, "3,715.00") {
		t.Errorf("total missing: %s", s)
	}
	if bill.PenaltyAmount != 0 {
		t.Errorf("clean bill should have zero penalty, got %v", bill.PenaltyAmount)
	}
}

// send_my_bill must only be registered when the delivery deps are wired.
func TestSendMyBillToolGating(t *testing.T) {
	room := &models.Room{Number: "101"}
	apt := &models.Apartment{Name: "หอพัก M House"}

	// No delivery deps → tool absent.
	bare := &LineAIHandler{}
	decls, handlers := bare.tenantTools(
		bson.NewObjectID(), bson.NewObjectID(), bson.NewObjectID(),
		room, apt, nil, "Uabc", "")
	if _, ok := handlers["send_my_bill"]; ok {
		t.Errorf("send_my_bill must NOT be registered without deps")
	}
	for _, d := range decls {
		if d.Name == "send_my_bill" {
			t.Errorf("send_my_bill declaration leaked without deps")
		}
	}

	// JWT + BaseURL present but Attachments/LineSettings nil → still absent.
	partial := &LineAIHandler{JWTSecret: "s", BaseURL: "https://x.test"}
	_, handlers2 := partial.tenantTools(
		bson.NewObjectID(), bson.NewObjectID(), bson.NewObjectID(),
		room, apt, nil, "Uabc", "")
	if _, ok := handlers2["send_my_bill"]; ok {
		t.Errorf("send_my_bill must NOT register without Attachments + LineSettings")
	}
}
