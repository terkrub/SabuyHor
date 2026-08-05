package controllers

import (
	"testing"

	"sabuyhor/backend/helpers"
)

// The M107 incident (2026-08-05): first-ever message "ไม่เกินวันที่10นะครับ"
// (= will pay by the 10th; bill was due that day) was guessed as a MOVE-OUT
// request, and the guess was repeated after the tenant said ไม่ใช่ครับ.

func TestDateOnlyMessage(t *testing.T) {
	for _, msg := range []string{
		"ไม่เกินวันที่10นะครับ", // the M107 message verbatim
		"ภายในวันที่ 15 ค่ะ",
		"วันที่ 12 นะครับ",
		"ขอเป็นวันที่ 20 ครับ",
		"พรุ่งนี้ครับ",
		"สิ้นเดือนนะคะ",
	} {
		if !dateOnlyMessage(msg) {
			t.Errorf("%q should be date-only", msg)
		}
	}
	for _, msg := range []string{
		"ขอเลื่อนเป็นวันที่ 10",      // has เลื่อน → due-date flow
		"จ่ายไม่เกินวันที่ 10 ครับ",  // has จ่าย → bill context
		"ย้ายออกวันที่ 10 ครับ",      // real move-out
		"แจ้งซ่อมพรุ่งนี้ได้ไหม",     // maintenance
		"สวัสดีครับ",                 // no date at all
		"ค่าห้องเท่าไหร่",            // lookup
		"ยืนยันวันที่ 10 ครับ",       // confirm word carries the intent
	} {
		if dateOnlyMessage(msg) {
			t.Errorf("%q must NOT be date-only", msg)
		}
	}
}

func TestDenyLoopPieces(t *testing.T) {
	for _, msg := range []string{"ไม่ใช่ครับ", "ไม่ใช่ค่ะ", "ผิดครับ", "เปล่าค่ะ", "ไม่ใช้ครับ"} {
		if !isDenyMessage(msg) {
			t.Errorf("%q should be a bare denial", msg)
		}
	}
	for _, msg := range []string{
		"ไม่ใช่ครับ วันที่ 12",            // carries a substitute date
		"ไม่ใช่ครับ ผมหมายถึงค่าห้อง",     // carries new info
		"ใช่ครับ",                          // an affirmation
		"ไม่มีค่าปรับใช่ไหม",               // a question, not a denial
	} {
		if isDenyMessage(msg) {
			t.Errorf("%q must NOT be a bare denial", msg)
		}
	}

	moveOutAsk := "ต้องการย้ายออกก่อนวันที่ 10 สิงหาคม 2569 ใช่ไหมคะ? ยืนยันได้เลยไหมคะ"
	if confirmTopic(moveOutAsk) != "moveout" || !isConfirmAsk(moveOutAsk) {
		t.Error("M107 move-out confirm-ask not classified")
	}
	if confirmTopic("ต้องการเลื่อนวันครบกำหนดเป็นวันที่ 15 ใช่ไหมคะ") != "duedate" {
		t.Error("due-date confirm-ask not classified")
	}
	if confirmTopic("ได้เลยค่ะ มีอะไรให้ช่วยอีกไหมคะ") != "" {
		t.Error("neutral reply must have no confirm topic")
	}

	hist := []helpers.LLMHistoryMessage{
		{Role: "user", Content: "ไม่เกินวันที่10นะครับ"},
		{Role: "assistant", Content: moveOutAsk},
	}
	if !awaitingConfirmation(hist) || lastAssistantContent(hist) != moveOutAsk {
		t.Error("history helpers disagree on the M107 shape")
	}
}
