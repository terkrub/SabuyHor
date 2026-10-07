package controllers

// Partial-payment policy guard (owner decision 2026-08-05): tenants asking to
// split a bill, pay in installments, or pay only some line items ("ขอจ่ายแค่
// ค่าน้ำค่าไฟก่อน") must ALWAYS get a polite refusal — bills are settled in
// full, in one transfer. The prompt module (modPartialPay) teaches this, but
// the 1,200-scenario sweep showed the 30B drifting into greetings, handoffs,
// or plain bill breakdowns on ~half the phrasings (especially tone-stripped
// typing). This guard makes the policy deterministic: when the message is a
// partial-pay ask and the reply doesn't refuse, replace it with the canonical
// refusal carrying the live total owed.

import (
	"context"
	"fmt"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/models"
)

// partialPayMask removes phrases that would otherwise false-trigger the
// compound match: "ผ่อนผัน/ผ่อนปรน" are due-date postponement words (a
// DIFFERENT, allowed flow), and "แค่ไหน" is "how much", not "only".
// Applied to the tone-normalized message, so entries are tone-free.
var partialPayMask = strings.NewReplacer("ผอนผัน", "", "ผอนปรน", "", "แคไหน", "")

// partialPayCompounds are tone-normalized substrings that signal a split /
// partial / installment ask. Compounds (not single words) keep the trigger
// precise — "จ่าย" alone is everywhere, "จ่ายแค่"/"แบ่งจ่าย" are not.
var partialPayCompounds = []string{
	"แบงจาย", "แบงชำระ", "ผอนจาย", "ผอนชำระ", "ขอผอน", "ผอนได",
	"จายบางสวน", "โอนบางสวน", "บางสวนกอน", "จายครึง", "โอนครึง",
	"ครึงเดียว", "ครึงนึง", "ครึงหนึง",
	"จายแค", "โอนแค", "จายเฉพาะ", "จายทีละ", "โอนทีละ", "ทีละครึง",
	"แยกจาย", "แยกชำระ", "เงินไมพอ", "ไมพอจาย", "จายไมครบ", "โอนไมครบ",
	"ติดไวกอน", "คางไวกอน", "ทยอยจาย", "ทยอยโอน", "เปนงวด", "รายอาทิตย", "รายสัปดาห",
	// "โอนไป X ก่อนนะ ที่เหลือค่อยโอนให้" — pay-some-now-rest-later phrasing.
	"คอยโอน", "คอยจาย", "เดียวโอน", "เดียวจาย", "เหลือคอย", "เหลือเดียว",
}

func partialPayAsked(msg string) bool {
	n := partialPayMask.Replace(normalizeThaiTypos(msg))
	for _, c := range partialPayCompounds {
		if strings.Contains(n, c) {
			return true
		}
	}
	return false
}

// partialRefusalMarkers — a reply carrying any of these already communicates
// the full-payment policy, so the guard leaves it alone (the model usually
// words it better than a canned line).
var partialRefusalMarkers = []string{
	"เต็มยอด", "เต็มจำนวน", "ครั้งเดียว", "ไม่สามารถ", "ไม่รับ", "ไม่ได้",
	"ทั้งยอด", "ชำระทั้งหมด", "จ่ายทั้งหมด", "ครบถ้วน", "เต็มบิล", "ชำระครบ", "จ่ายครบ",
}

func refusesPartialPay(reply string) bool {
	for _, m := range partialRefusalMarkers {
		if strings.Contains(reply, m) {
			return true
		}
	}
	return false
}

// buildPartialPayRefusal renders the canonical refusal, including the live
// total owed (all pending bills + accrued penalties) when there is one.
// Owner decision 2026-08-11: the refusal must NOT volunteer alternatives
// (no "ขอเลื่อนวันครบกำหนดชำระ", no "ติดต่อผู้จัดการหอ") — refuse + amount, done.
func (h *LineAIHandler) buildPartialPayRefusal(
	ctx context.Context, ownerID, roomID bson.ObjectID, apartment *models.Apartment,
) string {
	msg := "ขออภัยค่ะ หอพักรับชำระเต็มยอดบิลในครั้งเดียวเท่านั้น " +
		"ไม่สามารถแบ่งจ่าย ผ่อนชำระ หรือจ่ายเฉพาะบางรายการได้ค่ะ"
	var total float64
	for _, t := range h.pendingDueTruths(ctx, ownerID, roomID, apartment) {
		total += t.total
	}
	if total > 0 {
		msg += fmt.Sprintf("\nยอดที่ต้องชำระตอนนี้ทั้งหมด %s บาทค่ะ 🙏", formatTHBString(total))
	}
	return msg
}

// volunteersForbiddenAlternative reports whether a partial-pay refusal
// drifted into suggesting the banned escape hatches. Only checked when the
// TENANT didn't raise postponement themselves (a mixed "จ่ายครึ่ง หรือขอ
// เลื่อนวันก็ได้" ask may legitimately enter the postpone flow).
func volunteersForbiddenAlternative(reply string) bool {
	return strings.Contains(reply, "เลื่อนวัน") ||
		strings.Contains(reply, "ครบกำหนดใหม่") ||
		strings.Contains(reply, "ติดต่อผู้จัดการหอ")
}
