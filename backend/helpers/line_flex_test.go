package helpers

import (
	"encoding/json"
	"strings"
	"testing"
)

// flexJSON flattens a LineMessage to its JSON string so tests can assert
// on rendered content without walking the nested map structure.
func flexJSON(t *testing.T, m LineMessage) string {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal flex: %v", err)
	}
	return string(b)
}

func TestBillFlexMessage_NoPenalty(t *testing.T) {
	m := BillFlexMessage(BillFlexPayload{
		HeaderTitle:  "🏠 บิลค่าเช่า",
		BusinessName: "หอพักสุขใจ",
		RoomNumber:   "M105",
		TenantName:   "สมชาย",
		PeriodLabel:  "มิถุนายน 2569",
		BillNumber:   "B-001",
		GrandTotal:   4100,
		DueDateLabel: "5 กรกฎาคม 2569",
		ViewURL:      "https://example.com/b/tok",
	})
	s := flexJSON(t, m)

	if !strings.Contains(s, "4,100.00 บาท") {
		t.Errorf("net total missing: %s", s)
	}
	if strings.Contains(s, "ค่าปรับล่าช้า") {
		t.Errorf("penalty row must be absent on a clean bill")
	}
	if strings.Contains(s, "เกินกำหนดชำระ") {
		t.Errorf("overdue band must be absent on a clean bill")
	}
	if !strings.Contains(s, "ยอดชำระทั้งสิ้น") {
		t.Errorf("total row label missing")
	}
	if !strings.Contains(s, "กำหนดชำระ") || !strings.Contains(s, "5 กรกฎาคม 2569") {
		t.Errorf("due date row missing")
	}
	if alt, _ := m["altText"].(string); strings.Contains(alt, "เกินกำหนด") {
		t.Errorf("altText must not mention overdue on a clean bill: %s", alt)
	}
}

func TestBillFlexMessage_WithPenalty(t *testing.T) {
	m := BillFlexMessage(BillFlexPayload{
		HeaderTitle:   "🏠 บิลค่าเช่า",
		BusinessName:  "หอพักสุขใจ",
		RoomNumber:    "M105",
		BillNumber:    "B-001",
		GrandTotal:    4100,
		PenaltyAmount: 1000,
		PenaltyPerDay: 100,
		DaysOverdue:   10,
		DueNotice:     "กรุณาชำระภายในวันที่ 5",
		ViewURL:       "https://example.com/b/tok",
	})
	s := flexJSON(t, m)

	// Breakdown: base, penalty, net total (4100 + 1000).
	if !strings.Contains(s, "4,100.00 บาท") {
		t.Errorf("base row missing: %s", s)
	}
	if !strings.Contains(s, "ค่าปรับล่าช้า 10 วัน") || !strings.Contains(s, "+1,000.00 บาท") {
		t.Errorf("penalty row missing: %s", s)
	}
	if !strings.Contains(s, "5,100.00 บาท") {
		t.Errorf("net total (base+penalty) missing: %s", s)
	}
	if !strings.Contains(s, "100.00 บาท/วัน") {
		t.Errorf("per-day detail missing: %s", s)
	}
	if !strings.Contains(s, "เกินกำหนดชำระ 10 วัน") {
		t.Errorf("overdue band missing: %s", s)
	}
	// DueNotice is suppressed when the overdue band already warns.
	if strings.Contains(s, "กรุณาชำระภายในวันที่ 5") {
		t.Errorf("DueNotice should be replaced by the overdue band")
	}
	if alt, _ := m["altText"].(string); !strings.Contains(alt, "เกินกำหนด 10 วัน") || !strings.Contains(alt, "5,100.00") {
		t.Errorf("altText should carry net total + overdue: %s", alt)
	}
}

func TestBillImageFlexMessage_WithPenalty(t *testing.T) {
	m := BillImageFlexMessage(BillImageFlexPayload{
		HeaderTitle:     "🏠 บิลค่าเช่า",
		BusinessName:    "หอพักสุขใจ",
		RoomNumber:      "M105",
		BillNumber:      "B-001",
		GrandTotal:      4100,
		PenaltyAmount:   500,
		PenaltyPerDay:   100,
		DaysOverdue:     5,
		DueDateLabel:    "5 กรกฎาคม 2569",
		ImageURL:        "https://example.com/img.png",
		PDFURL:          "https://example.com/f.pdf",
		FallbackViewURL: "https://example.com/b/tok",
	})
	s := flexJSON(t, m)

	if !strings.Contains(s, "ค่าปรับล่าช้า 5 วัน") || !strings.Contains(s, "+500.00 บาท") {
		t.Errorf("penalty row missing: %s", s)
	}
	if !strings.Contains(s, "4,600.00 บาท") {
		t.Errorf("net total missing: %s", s)
	}
	if !strings.Contains(s, "เกินกำหนดชำระ 5 วัน") {
		t.Errorf("overdue band missing: %s", s)
	}
	// Hero + both buttons survive the redesign.
	if !strings.Contains(s, "https://example.com/img.png") {
		t.Errorf("hero image missing")
	}
	if !strings.Contains(s, "ดาวน์โหลด PDF") || !strings.Contains(s, "ดูบิลในเว็บ") {
		t.Errorf("footer buttons missing")
	}
}

func TestBillImageFlexMessage_NoPenaltyKeepsCleanTotal(t *testing.T) {
	m := BillImageFlexMessage(BillImageFlexPayload{
		HeaderTitle:     "🏠 บิลแรกเข้า",
		RoomNumber:      "101",
		BillNumber:      "MI-001",
		GrandTotal:      7300,
		ImageURL:        "https://example.com/img.png",
		FallbackViewURL: "https://example.com/b/tok",
	})
	s := flexJSON(t, m)
	if !strings.Contains(s, "7,300.00 บาท") {
		t.Errorf("total missing: %s", s)
	}
	if strings.Contains(s, "ค่าปรับ") || strings.Contains(s, "เกินกำหนด") {
		t.Errorf("penalty artifacts on clean bill: %s", s)
	}
}

func TestBillReminderFlexMessage(t *testing.T) {
	m := BillReminderFlexMessage(BillReminderFlexPayload{
		BusinessName:  "หอพักสุขใจ",
		RoomNumber:    "M105",
		PeriodLabel:   "มิถุนายน 2569",
		BillNumber:    "B-001",
		GrandTotal:    4100,
		PenaltyAmount: 1000,
		PenaltyPerDay: 100,
		DaysOverdue:   10,
		DueDateLabel:  "5 กรกฎาคม 2569",
		ViewURL:       "https://example.com/b/tok",
	})
	s := flexJSON(t, m)

	if !strings.Contains(s, "แจ้งเตือนค้างชำระ") {
		t.Errorf("header missing")
	}
	if !strings.Contains(s, "เกินกำหนด 10 วัน") {
		t.Errorf("days-overdue badge missing")
	}
	if !strings.Contains(s, "5,100.00 บาท") {
		t.Errorf("net total missing: %s", s)
	}
	if !strings.Contains(s, "ดูบิล / ชำระเงิน") || !strings.Contains(s, "https://example.com/b/tok") {
		t.Errorf("view button missing")
	}
	if !strings.Contains(s, "ส่งสลิป") {
		t.Errorf("slip hint missing")
	}
	if alt, _ := m["altText"].(string); !strings.Contains(alt, "5,100.00") {
		t.Errorf("altText should carry the net total: %s", alt)
	}
}

// Penalty disabled entirely (perDay == 0 but somehow amount set) — the
// per-day hint must not render a nonsense "0.00 บาท/วัน" line.
func TestBillBreakdown_NoPerDayHintWhenZero(t *testing.T) {
	m := BillFlexMessage(BillFlexPayload{
		HeaderTitle:   "🏠 บิลค่าเช่า",
		RoomNumber:    "1",
		BillNumber:    "B",
		GrandTotal:    100,
		PenaltyAmount: 50,
		DaysOverdue:   5,
		ViewURL:       "https://example.com",
	})
	s := flexJSON(t, m)
	if strings.Contains(s, "บาท/วัน") {
		t.Errorf("per-day hint must be hidden when perDay is zero: %s", s)
	}
}
