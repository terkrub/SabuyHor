package controllers

import (
	"strings"
	"testing"
	"time"

	"sabuyhor/backend/helpers"
)

// The real A14 production incident (2026-08-05): bill due THAT day, penalty
// 100/day enabled, yet the model replied "เกินกำหนดมาแล้ว 4 วัน มีค่าปรับ 100
// บาท" (4 = days since the bill date, 100 = the per-day rate). The guard must
// drop exactly the false-claim lines and keep the postpone-flow content.
func TestSanitizeOverdueClaims_A14Incident(t *testing.T) {
	truths := []billDueTruth{{
		monthTh: "สิงหาคม", yearBE: 2569, days: 0, pen: 0,
		base: 4597, total: 4597, due: bangkokTodayISO(time.Now()), current: true,
	}}
	reply := strings.Join([]string{
		"ยอดบิลเดือนสิงหาคม 2569 ยังคงอยู่ที่ **4,597 บาท** ค่ะ",
		"- ค่าเช่าห้อง 3,800 บาท",
		"- ค่าน้ำ 2 หน่วย × 25 บาท = 50 บาท",
		"- ค่าไฟ 83 หน่วย × 9 บาท = 747 บาท",
		"",
		"บิลนี้เกินกำหนดมาแล้ว 4 วัน มีค่าปรับ 100 บาท รวมที่ต้องชำระตอนนี้ 4,697 บาทค่ะ",
		"แต่คำขอเลื่อนวันครบกำหนดเป็น **15 สิงหาคม 2569** ได้รับการส่งไปยังเจ้าของหอแล้วนะคะ",
		"เมื่ออนุมัติ ระบบจะปรับวันครบกำหนดให้อัตโนมัติ และไม่คิดค่าปรับถึงวันใหม่นี้ค่ะ ✅",
	}, "\n")

	out, changed := sanitizeOverdueClaims(reply, truths)
	if !changed {
		t.Fatal("guard did not fire on the A14 hallucinated reply")
	}
	if strings.Contains(out, "เกินกำหนดมาแล้ว 4 วัน") || strings.Contains(out, "4,697") {
		t.Errorf("false overdue claim survived:\n%s", out)
	}
	for _, keep := range []string{"4,597", "ค่าไฟ 83 หน่วย", "15 สิงหาคม 2569", "เมื่ออนุมัติ"} {
		if !strings.Contains(out, keep) {
			t.Errorf("flow content %q was lost:\n%s", keep, out)
		}
	}
	if !strings.Contains(out, "ยังไม่เกินกำหนด") {
		t.Errorf("canonical truth line missing:\n%s", out)
	}
	if !strings.Contains(out, "(วันนี้)") {
		t.Errorf("due-today marker missing for a bill due today:\n%s", out)
	}
}

func TestSanitizeOverdueClaims_TrueClaimsUntouched(t *testing.T) {
	truths := []billDueTruth{{
		monthTh: "มิถุนายน", yearBE: 2569, days: 4, pen: 400,
		base: 4597, total: 4997, due: "2026-06-05", current: false,
	}}
	reply := "บิลเดือนมิถุนายน 2569 เกินกำหนดมาแล้ว 4 วัน มีค่าปรับ 400 บาท รวมที่ต้องชำระตอนนี้ 4,997 บาทค่ะ"
	if out, changed := sanitizeOverdueClaims(reply, truths); changed {
		t.Errorf("correct claim was rewritten:\n%s", out)
	}
}

func TestSanitizeOverdueClaims_WrongNumbersCorrected(t *testing.T) {
	truths := []billDueTruth{{
		monthTh: "สิงหาคม", yearBE: 2569, days: 4, pen: 400,
		base: 4597, total: 4997, due: "2026-08-01", current: true,
	}}
	reply := "บิลนี้เกินกำหนดมาแล้ว 2 วัน มีค่าปรับ 200 บาทค่ะ"
	out, changed := sanitizeOverdueClaims(reply, truths)
	if !changed {
		t.Fatal("wrong-number claim not corrected")
	}
	if !strings.Contains(out, "4 วัน") || !strings.Contains(out, "400 บาท") || !strings.Contains(out, "4,997") {
		t.Errorf("canonical numbers missing:\n%s", out)
	}
}

func TestSanitizeOverdueClaims_PolicyLinesUntouched(t *testing.T) {
	truths := []billDueTruth{{
		monthTh: "สิงหาคม", yearBE: 2569, days: 0, pen: 0,
		base: 4597, total: 4597, due: "2026-08-15", current: true,
	}}
	for _, reply := range []string{
		"ถ้าเกินกำหนดจะมีค่าปรับวันละ 100 บาทค่ะ",
		"หากชำระช้าจะมีค่าปรับ 100 บาทต่อวันนะคะ",
		"เมื่ออนุมัติ ระบบจะไม่คิดค่าปรับถึงวันครบกำหนดใหม่ค่ะ",
		"ค่าปรับล่าช้าคิดวันละ 100 บาทค่ะ",
	} {
		if out, changed := sanitizeOverdueClaims(reply, truths); changed {
			t.Errorf("policy/conditional line was rewritten: %q → %q", reply, out)
		}
	}
}

func TestSanitizeOverdueClaims_FalseReassuranceCorrected(t *testing.T) {
	truths := []billDueTruth{{
		monthTh: "สิงหาคม", yearBE: 2569, days: 3, pen: 300,
		base: 4597, total: 4897, due: "2026-08-02", current: true,
	}}
	reply := "บิลเดือนสิงหาคม 2569 ยังไม่เกินกำหนดค่ะ ไม่มีค่าปรับนะคะ"
	out, changed := sanitizeOverdueClaims(reply, truths)
	if !changed {
		t.Fatal("false 'not overdue' reassurance not corrected")
	}
	if !strings.Contains(out, "เกินกำหนดมาแล้ว 3 วัน") || !strings.Contains(out, "300 บาท") {
		t.Errorf("canonical overdue line missing:\n%s", out)
	}
}

// Penalty-disabled hostel, bill 4 calendar-days past due: "เกินกำหนด 4 วัน"
// is TRUE (must survive), "มีค่าปรับ 400 บาท" is false (must be corrected),
// and "ไม่คิดค่าปรับ" is true (must survive).
func TestSanitizeOverdueClaims_PenaltyDisabledOverdue(t *testing.T) {
	truths := []billDueTruth{{
		monthTh: "สิงหาคม", yearBE: 2569, days: 4, pen: 0,
		base: 4597, total: 4597, due: "2026-08-01", current: true,
	}}
	if out, changed := sanitizeOverdueClaims("บิลเกินกำหนดมาแล้ว 4 วันค่ะ แต่หอไม่คิดค่าปรับนะคะ", truths); changed {
		t.Errorf("true no-penalty overdue statement was rewritten:\n%s", out)
	}
	out, changed := sanitizeOverdueClaims("บิลเกินกำหนดมาแล้ว 4 วัน มีค่าปรับ 400 บาทค่ะ", truths)
	if !changed {
		t.Fatal("false penalty claim on a penalty-disabled bill not corrected")
	}
	if !strings.Contains(out, "หอไม่คิดค่าปรับ") {
		t.Errorf("canonical no-penalty overdue line missing:\n%s", out)
	}
}

func TestSanitizeOverdueClaims_NoPendingBills(t *testing.T) {
	reply := "บิลของคุณเกินกำหนดมาแล้ว 10 วัน มีค่าปรับ 1,000 บาทค่ะ"
	out, changed := sanitizeOverdueClaims(reply, nil)
	if !changed {
		t.Fatal("claim against nonexistent bill not corrected")
	}
	if !strings.Contains(out, "ไม่มีบิลค้างชำระ") {
		t.Errorf("expected no-pending canonical line:\n%s", out)
	}
}

// ─── The A14 "15 → 8" date corruption ───────────────────────────────────────
//
// The tenant asked for วันที่ 15; the message ALSO contained the aside
// "ถ้าวันไหนตรงกับเสาร์อาทิตย์ก็จะได้เลื่อน…". The resolver read "เสาร์" as
// "this Saturday" (= 8 ส.ค.) and overrode the model's correct 15 on the
// confirm turn. Both fixes are pinned here: the weekend compound never
// resolves, and a bare "วันที่ N" counts as an explicit date (resolver
// stands down entirely).
const a14Message = "สวัสดีค่ะ พอดีว่าทางผู้ปกครองหนูเคยคุยเรื่องค่าเช่าไปแล้วว่าห้องA14 ขอจ่ายภายในวันที่15เพราะว่า ทางผู้ปกครองหนูโอนเงินมาจากต่างประเทศ ทุกวันที่ 10 ของทุกเดือนค่ะ ถ้าวันไหนตรงกับเสาร์อาทิตย์ก็จะได้เลื่อน การโอนไปอีกค่ะ จึงขออนุญาต เลื่อนนัดจ่ายค่าห้องเป็นวันที่ 15 ทุกเดือนได้ไหมคะ"

func TestResolveIntendedDate_A14WeekendAside(t *testing.T) {
	loc := time.FixedZone("ICT", 7*60*60)
	now := time.Date(2026, 8, 5, 14, 0, 0, 0, loc) // Wednesday — this Sat = Aug 8

	// Turn 1: the message itself must not resolve to anything.
	if got := resolveIntendedDate(a14Message, nil, now); got != "" {
		t.Errorf("A14 message resolved to %q — the explicit วันที่ 15 must win (model handles it)", got)
	}
	// Turn 2: bare confirm with the message in history — the exact turn that
	// saved 2026-08-08 in production.
	hist := []helpers.LLMHistoryMessage{{Role: "user", Content: a14Message}}
	if got := resolveIntendedDate("ยืนยันค่ะ", hist, now); got != "" {
		t.Errorf("confirm turn resolved to %q — was 2026-08-08 in the real incident, must be empty", got)
	}
}

func TestResolveRelativeThaiDate_WeekendCompound(t *testing.T) {
	loc := time.FixedZone("ICT", 7*60*60)
	now := time.Date(2026, 8, 5, 14, 0, 0, 0, loc)

	for _, msg := range []string{
		"ถ้าวันไหนตรงกับเสาร์อาทิตย์ก็จะได้เลื่อนการโอนไปอีกค่ะ",
		"เงินเข้าช้าเพราะติดเสาร์-อาทิตย์ค่ะ",
		"ติดวันเสาร์ อาทิตย์ โอนไม่ได้",
		"ธนาคารปิดเสาร์และอาทิตย์",
	} {
		if d, _, ok := resolveRelativeThaiDate(msg, now); ok {
			t.Errorf("%q resolved to %s — weekend compound must never be a target date", msg, d.Format("2006-01-02"))
		}
	}

	// Real weekday targets still resolve.
	if d, _, ok := resolveRelativeThaiDate("ขอเลื่อนเป็นวันเสาร์หน้า", now); !ok || d.Format("2006-01-02") != "2026-08-15" {
		t.Errorf("เสาร์หน้า: got ok=%v %s want 2026-08-15", ok, d.Format("2006-01-02"))
	}
	if d, _, ok := resolveRelativeThaiDate("ขอย้ายออกวันอาทิตย์นี้", now); !ok || d.Format("2006-01-02") != "2026-08-09" {
		t.Errorf("อาทิตย์นี้: got ok=%v %s want 2026-08-09", ok, d.Format("2006-01-02"))
	}
}

func TestExplicitDateRe_BareDayOfMonth(t *testing.T) {
	for _, s := range []string{"วันที่15", "วันที่ 15", "ขอจ่ายภายในวันที่ 5 ค่ะ"} {
		if !explicitDateRe.MatchString(s) {
			t.Errorf("%q not detected as explicit date", s)
		}
	}
	if explicitDateRe.MatchString("วันที่ยังไม่แน่ใจค่ะ") {
		t.Error("วันที่ without a number must not be explicit")
	}
}
