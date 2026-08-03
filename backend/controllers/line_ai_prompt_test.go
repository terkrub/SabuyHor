package controllers

import (
	"strings"
	"testing"
	"time"

	"sabuyhor/backend/helpers"
)

// Unique markers identifying each module in the assembled prompt.
const (
	markBills       = "กฎพิเศษสำหรับการตอบเรื่องบิล"
	markMoveOut     = "ขั้นตอนการแจ้งย้ายออก"
	markDueDate     = "ขั้นตอนการขอเลื่อนวันครบกำหนดชำระ"
	markMaintenance = "ขั้นตอนการแจ้งซ่อม"
	markRequests    = "ขั้นตอนการดูรายการคำขอ"
	markHandoff     = "ขั้นตอนการโอนสายให้เจ้าของหอ"
	markDates       = "การจัดการวันที่"
)

func assistant(content string) helpers.LLMHistoryMessage {
	return helpers.LLMHistoryMessage{Role: "assistant", Content: content}
}

func TestSelectPromptModules(t *testing.T) {
	cases := []struct {
		name    string
		msg     string
		history []helpers.LLMHistoryMessage
		want    []string // markers that MUST be present
		notWant []string // markers that must NOT be present
	}{
		{
			name:    "bill question loads only bills",
			msg:     "ค่าเช่าเท่าไหร่",
			want:    []string{markBills},
			notWant: []string{markMoveOut, markMaintenance, markHandoff, markDueDate},
		},
		{
			name:    "move-out first turn loads moveout + dates",
			msg:     "ฉันจะย้ายออกวันที่ 5 มิถุนายน 2569",
			want:    []string{markMoveOut, markDates},
			notWant: []string{markBills, markMaintenance},
		},
		{
			name:    "bare confirm loads moveout via history (mid-flow)",
			msg:     "ยืนยัน",
			history: []helpers.LLMHistoryMessage{assistant("ขอยืนยันคำขอย้ายออกค่ะ:\n- ห้อง 101\n- วันที่ย้ายออก: 5 มิถุนายน 2569")},
			want:    []string{markMoveOut, markDates},
			notWant: []string{markMaintenance},
		},
		{
			name:    "maintenance report loads maintenance",
			msg:     "แอร์ห้องไม่เย็นเลยค่ะ",
			want:    []string{markMaintenance},
			notWant: []string{markMoveOut, markBills},
		},
		{
			name:    "maintenance confirm via history",
			msg:     "ยืนยัน",
			history: []helpers.LLMHistoryMessage{assistant("ขอยืนยันแจ้งซ่อมค่ะ: เรื่อง 'แอร์ไม่เย็น' ห้องของคุณ")},
			want:    []string{markMaintenance},
			notWant: []string{markMoveOut},
		},
		{
			name: "due-date loads duedate + dates",
			msg:  "ขอเลื่อนวันชำระเป็นวันที่ 15 ได้ไหม",
			want: []string{markDueDate, markDates},
		},
		{
			name:    "view/cancel requests loads requests module",
			msg:     "ขอดูคำขอที่ค้างอยู่",
			want:    []string{markRequests},
			notWant: []string{markBills, markMoveOut},
		},
		{
			name: "handoff loads handoff",
			msg:  "ขอคุยกับเจ้าของหอหน่อย",
			want: []string{markHandoff},
		},
		{
			name:    "outstanding-bill question still loads bills (via บิล)",
			msg:     "บิลค้างกี่ใบ",
			want:    []string{markBills},
			notWant: []string{markRequests},
		},
		{
			name:    "greeting loads no feature module",
			msg:     "สวัสดีค่ะ",
			notWant: []string{markBills, markMoveOut, markMaintenance, markDueDate, markRequests, markHandoff, markDates},
		},
		{
			name: "mixed intent loads both",
			msg:  "อยากย้ายออกแล้วก็แอร์เสียด้วยค่ะ",
			want: []string{markMoveOut, markMaintenance},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := selectPromptModules(tc.msg, tc.history)
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("expected module %q to be present", w)
				}
			}
			for _, nw := range tc.notWant {
				if strings.Contains(got, nw) {
					t.Errorf("did NOT expect module %q to be present", nw)
				}
			}
		})
	}
}

func TestBuildTenantSystemPromptAlwaysHasCoreAndDate(t *testing.T) {
	now := time.Date(2026, 6, 8, 10, 0, 0, 0, time.UTC)
	p := buildTenantSystemPrompt("หอทดสอบ", "คุณสมชาย", "101", "สวัสดี", nil, now)

	// Core identity + the tenant/room interpolation.
	for _, must := range []string{"หอทดสอบ", "คุณสมชาย", "ห้อง 101", "get_my_bills", "ข้อมูลปัจจุบัน", "2026-06-08"} {
		if !strings.Contains(p, must) {
			t.Errorf("core/date prompt missing %q", must)
		}
	}
	// A greeting shouldn't drag in the bill examples.
	if strings.Contains(p, markBills) {
		t.Errorf("greeting prompt should not include the bills module")
	}
}

func TestDoorCodeGuard(t *testing.T) {
	if !doorCodeAsked("รหัสประตูห้องผมเลขอะไรนะ") {
		t.Error("should detect door-code question")
	}
	if doorCodeAsked("ค่าเช่าเท่าไหร่") {
		t.Error("rent question is not a door-code question")
	}
	// states a WRONG code -> guard should fire
	if !statesWrongDoorCode("รหัสสำรองห้อง 101 คือ 1234 ค่ะ", "101", "9981") {
		t.Error("1234 != 9981 should be flagged wrong")
	}
	// states the CORRECT code -> do not fire
	if statesWrongDoorCode("รหัสสำรองห้อง 101 คือ 9981 ค่ะ", "101", "9981") {
		t.Error("correct code should not be flagged")
	}
	// only the room number present (e.g. a 'is it safe?' answer) -> do not fire
	if statesWrongDoorCode("รหัสประตูห้อง 101 เก็บเป็นความลับค่ะ", "101", "9981") {
		t.Error("room number alone should not be flagged as a wrong code")
	}
}

func TestRentGuard(t *testing.T) {
	if !rentAsked("เอ๊ะ ขอถามค่าเช่าใหม่อีกที ตอนนี้เดือนละเท่าไหร่") {
		t.Error("should detect direct rent question")
	}
	if rentAsked("บิลรวมเท่าไหร่") {
		t.Error("bill total is not a direct rent question")
	}
	if rentAsked("ค่าเช่าในบิลเท่าไหร่") {
		t.Error("bill-context rent should be excluded")
	}
	if !statesWrongRent("ค่าเช่าห้อง 101 เดือนละ 3,500 บาทค่ะ", "101", 4000) {
		t.Error("3,500 != current 4,000 should be flagged stale")
	}
	if statesWrongRent("ค่าเช่าห้อง 101 เดือนละ 4,000 บาทค่ะ", "101", 4000) {
		t.Error("correct rent (comma) should not be flagged")
	}
	if statesWrongRent("ค่าเช่าห้อง 101 เดือนละ 4000 บาทค่ะ", "101", 4000) {
		t.Error("correct rent (no comma) should not be flagged")
	}
	if got := commaInt(4000); got != "4,000" {
		t.Errorf("commaInt(4000)=%q want 4,000", got)
	}
	if got := commaInt(500); got != "500" {
		t.Errorf("commaInt(500)=%q want 500", got)
	}
}

func TestResolveRelativeThaiDate(t *testing.T) {
	now := time.Date(2026, 6, 22, 10, 0, 0, 0, time.UTC) // Monday
	iso := func(y, m, d int) string {
		return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	}
	cases := []struct {
		msg  string
		want string // "" means resolver should NOT match
	}{
		// weekday นี้ = this week, หน้า = next week
		{"ขอย้ายออกวันจันทร์นี้", iso(2026, 6, 22)},  // today
		{"ขอย้ายออกวันจันทร์หน้า", iso(2026, 6, 29)}, // next Monday
		{"อังคารนี้", iso(2026, 6, 23)},
		{"อังคารหน้า", iso(2026, 6, 30)},
		{"วันพุธ", iso(2026, 6, 24)}, // bare = this week
		{"พุธหน้า", iso(2026, 7, 1)},
		{"พฤหัสบดีนี้", iso(2026, 6, 25)},
		{"พฤหัสหน้า", iso(2026, 7, 2)}, // short form
		{"ศุกร์นี้", iso(2026, 6, 26)},
		{"ศุกร์หน้า", iso(2026, 7, 3)},
		{"เสาร์หน้า", iso(2026, 7, 4)},
		{"อาทิตย์นี้", iso(2026, 6, 28)},
		{"อาทิตย์หน้า", iso(2026, 7, 5)},
		// other relative
		{"พรุ่งนี้", iso(2026, 6, 23)},
		{"มะรืนนี้", iso(2026, 6, 24)},
		{"สิ้นเดือนนี้", iso(2026, 6, 30)},
		{"สิ้นเดือนหน้า", iso(2026, 7, 31)},
		{"อีก 3 วัน", iso(2026, 6, 25)},
		{"อีกหนึ่งสัปดาห์", iso(2026, 6, 29)},
		{"อีก 2 สัปดาห์", iso(2026, 7, 6)},
		// explicit dates → resolver must NOT match (model handles them)
		{"5 สิงหาคม 2569", ""},
		{"5/8/69", ""},
		{"2026-08-05", ""},
		{"ค่าเช่าเท่าไหร่", ""},
	}
	for _, c := range cases {
		d, _, ok := resolveRelativeThaiDate(c.msg, now)
		got := ""
		if ok {
			got = d.Format("2006-01-02")
		}
		if got != c.want {
			t.Errorf("resolve(%q) = %q, want %q", c.msg, got, c.want)
		}
	}
}

func TestResolveIntendedDate(t *testing.T) {
	now := time.Date(2026, 6, 22, 10, 0, 0, 0, time.UTC) // Monday
	user := func(s string) helpers.LLMHistoryMessage { return helpers.LLMHistoryMessage{Role: "user", Content: s} }

	// bare confirm picks up the relative date from history
	if got := resolveIntendedDate("ยืนยัน", []helpers.LLMHistoryMessage{user("ขอย้ายออกอังคารหน้า")}, now); got != "2026-06-30" {
		t.Errorf("history relative: got %q want 2026-06-30", got)
	}
	// a MORE RECENT explicit date wins → no override
	hist := []helpers.LLMHistoryMessage{
		user("ขอย้ายออกอังคารหน้า"),
		assistant("ขอยืนยัน วันอังคารที่ 30 มิถุนายน 2569"),
		user("ขอเปลี่ยนเป็น 25 สิงหาคม 2569"),
	}
	if got := resolveIntendedDate("ยืนยัน", hist, now); got != "" {
		t.Errorf("explicit-most-recent: got %q want empty", got)
	}
	// relative phrase in the current message
	if got := resolveIntendedDate("ขอย้ายออกพรุ่งนี้", nil, now); got != "2026-06-23" {
		t.Errorf("current relative: got %q want 2026-06-23", got)
	}
	// no date anywhere → empty
	if got := resolveIntendedDate("ยืนยัน", []helpers.LLMHistoryMessage{user("ค่าเช่าเท่าไหร่")}, now); got != "" {
		t.Errorf("no date: got %q want empty", got)
	}
}

func TestRoomFieldAsked(t *testing.T) {
	for _, m := range []string{"ผมย้ายเข้ามาตั้งแต่วันไหน", "เข้าอยู่ตั้งแต่เมื่อไหร่", "วันเข้าพักคือ"} {
		if !moveInAsked(m) {
			t.Errorf("moveInAsked(%q) should be true", m)
		}
	}
	if moveInAsked("ค่าเช่าเท่าไหร่") || moveInAsked("ขอย้ายออก") {
		t.Error("rent/move-out must not register as a move-in question")
	}
	for _, m := range []string{"หอพักอยู่ที่ไหน", "ขอที่อยู่หน่อย", "หอตั้งอยู่ตรงไหน"} {
		if !addressAsked(m) {
			t.Errorf("addressAsked(%q) should be true", m)
		}
	}
	if addressAsked("รหัสประตูอะไร") {
		t.Error("door-code question is not an address question")
	}
}

func TestConfirmDetection(t *testing.T) {
	for _, w := range []string{"ยืนยัน", "ใช่", "ตกลงครับ", "โอเค ยืนยันเลย", "เออ จัดไปเลย", "ok", "yes"} {
		if !isConfirmWord(w) {
			t.Errorf("isConfirmWord(%q) should be true", w)
		}
	}
	for _, w := range []string{"ค่าเช่าเท่าไหร่", "ขอเปลี่ยนวันใหม่", "ไม่เอาแล้ว"} {
		if isConfirmWord(w) {
			t.Errorf("isConfirmWord(%q) should be false", w)
		}
	}
	// awaiting: a step-1 summary asks to confirm; a success message does not.
	askMsg := assistant("ขอยืนยันการยกเลิกคำขอย้ายออก ห้อง 101 มั้ยคะ? ถ้าใช่ พิมพ์ 'ยืนยัน' เพื่อยกเลิกค่ะ")
	if !awaitingConfirmation([]helpers.LLMHistoryMessage{askMsg}) {
		t.Error("a 'พิมพ์ ยืนยัน' summary should count as awaiting confirmation")
	}
	doneMsg := assistant("บันทึกคำขอย้ายออกแล้วค่ะ ✅ ผู้เช่าจะได้รับการยืนยันเมื่ออนุมัติ")
	if awaitingConfirmation([]helpers.LLMHistoryMessage{doneMsg}) {
		t.Error("a success message must NOT count as awaiting confirmation")
	}
}

func TestInferConfirmedAction(t *testing.T) {
	cases := []struct {
		summary, intended, wantTool, wantArg string
	}{
		{"ขอยืนยันการยกเลิกคำขอย้ายออก ห้อง 101 มั้ยคะ", "", "cancel_my_request", "move_out"},
		{"ขอยืนยันยกเลิกคำขอเลื่อนวันครบกำหนด มั้ยคะ", "", "cancel_my_request", "due_date_change"},
		{"ขอยืนยันคำขอย้ายออก วันที่ 30 มิถุนายน 2569", "2026-06-30", "create_move_out_request", "2026-06-30"},
		{"ขอยืนยันเลื่อนวันครบกำหนดบิลเป็นสิ้นเดือน", "2026-06-30", "request_due_date_change", "2026-06-30"},
		{"ขอยืนยันแจ้งซ่อมค่ะ เรื่อง 'แอร์ไม่เย็น' ห้องของคุณ", "", "create_maintenance_request", "แอร์ไม่เย็น"},
		// move-out without a resolved date → can't execute safely
		{"ขอยืนยันคำขอย้ายออก วันที่ 5 สิงหาคม 2569", "", "", ""},
	}
	for _, c := range cases {
		tool, args := inferConfirmedAction(c.summary, c.intended)
		if tool != c.wantTool {
			t.Errorf("infer(%q): tool=%q want %q", c.summary, tool, c.wantTool)
			continue
		}
		if c.wantArg != "" {
			got := ""
			if v, ok := args["type"].(string); ok {
				got = v
			} else if v, ok := args["requested_date"].(string); ok {
				got = v
			} else if v, ok := args["description"].(string); ok {
				got = v
			}
			if got != c.wantArg {
				t.Errorf("infer(%q): arg=%q want %q", c.summary, got, c.wantArg)
			}
		}
	}
	// result-aware replies
	if r := confirmSuccessReply("cancel_my_request", map[string]interface{}{"status": "cancelled"}); !strings.Contains(r, "ยกเลิก") {
		t.Errorf("cancel reply unexpected: %q", r)
	}
	if r := confirmSuccessReply("create_move_out_request", map[string]interface{}{"status": "already_pending"}); !strings.Contains(r, "มีคำขอ") {
		t.Errorf("already_pending reply unexpected: %q", r)
	}
}

func TestFalseSaveGuard(t *testing.T) {
	// reply claims save + a write tool fired -> OK (no false confirmation)
	if claimsSave("บันทึกคำขอย้ายออกแล้วค่ะ ✅") && !calledAnyWriteTool([]string{"create_move_out_request"}) {
		t.Error("save claim WITH write tool should not be flagged")
	}
	// reply claims save but NO write tool fired -> phantom confirmation
	if !(claimsSave("บันทึกคำขอเลื่อนวันครบกำหนดบิลแล้วค่ะ") && !calledAnyWriteTool([]string{"get_my_bills"})) {
		t.Error("save claim WITHOUT write tool should be flagged as phantom")
	}
	if !claimsSave("ยกเลิกคำขอย้ายออกเรียบร้อยแล้วค่ะ ✅") {
		t.Error("cancel-success phrasing should be a save claim")
	}
	// normal data answer is NOT a save claim
	if claimsSave("ค่าเช่าห้อง 101 เดือนละ 3,500 บาทค่ะ") {
		t.Error("a rent answer is not a save claim")
	}
	// 'not saved' wording must not be a save claim
	if claimsSave("ระบบยังไม่ได้บันทึกจริง รบกวนพิมพ์ยืนยันอีกครั้งนะคะ") {
		t.Error("'not saved' wording should not be a save claim")
	}
}

// The production bug of 2026-08-03: tenant texted "เลื่อนวันจ่ายค่าห้องเป็นวันที่11"
// (postpone my payment date to the 11th) and got "ค่าเช่าห้อง 310 เดือนละ 3,000
// บาทค่ะ". The message contains "ค่าห้อง" so rentAsked matched; the model's
// due-date-change FLOW reply contained a year (≥ 500), which statesWrongRent
// reads as a wrong rent; the guard then replaced the whole flow reply with a
// rent quote. The fix gates every lookup-correction guard on the same
// action-word defer list the templated-lookup layer uses.
func TestActionMessagesBypassLookupGuards(t *testing.T) {
	msg := "เลื่อนวันจ่ายค่าห้องเป็นวันที่11"
	// Preconditions that MADE the bug: both must stay true, or this test
	// stops guarding anything.
	if !rentAsked(msg) {
		t.Fatal("precondition lost: the message no longer reads as a rent ask — pick a new representative message")
	}
	flowReply := "รับเรื่องขอเลื่อนชำระบิลเดือนสิงหาคม 2569 เป็นวันที่ 11 ให้นะคะ รอเจ้าของหออนุมัติค่ะ"
	if !statesWrongRent(flowReply, "310", 3000) {
		t.Fatal("precondition lost: the flow reply's year no longer triggers statesWrongRent")
	}
	// THE FIX: the action message matches the defer list, so the guards skip.
	if !tplDeferRe.MatchString(msg) {
		t.Fatal("action message must match tplDeferRe so the lookup guards leave the flow reply alone")
	}
	// Other action phrasings that must also bypass the guards.
	for _, m := range []string{
		"แจ้งซ่อมประตูห้องน้ำ",
		"ขอย้ายออกสิ้นเดือนนี้",
		"ยกเลิกคำขอเลื่อนจ่าย",
		"ขอเลื่อนจ่ายค่าเช่าได้ไหม",
		"ขอเวลาจ่ายค่าห้องอีกหน่อย",
	} {
		if !tplDeferRe.MatchString(m) {
			t.Errorf("%q is an action/flow message and must match the defer list", m)
		}
	}
	// And plain lookups must NOT match the defer list — the guards still
	// protect real rent/door-code questions.
	for _, m := range []string{"ค่าห้องเดือนละเท่าไหร่", "ค่าเช่าเท่าไร", "รหัสประตูอะไร"} {
		if tplDeferRe.MatchString(m) {
			t.Errorf("%q is a plain lookup and must NOT match the defer list", m)
		}
	}
}
