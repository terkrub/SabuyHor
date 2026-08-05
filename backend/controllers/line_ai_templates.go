package controllers

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
)

// ─── Templated lookup fast-path ─────────────────────────────────────────────
//
// For unambiguous single-value lookups (rent, deposit, door code, address,
// bill total, due date, …) we answer straight from the database with a Go
// template, skipping the LLM entirely. The 30B adds no value to "phrase this
// number" — it only adds the risk of fabricating it (we caught it inventing the
// move-in date, address, deposit, bill number, min-charge). The template is
// 100% correct, cheaper, and faster. Anything conversational, compound,
// reasoning-based, or a write/confirm flow falls through to the model.

var (
	// Markers that mean "let the model reason / converse" — never template.
	// Includes how-to / out-of-scope phrasings ("จ่ายยังไง", "ขอคืนมัดจำ",
	// "ขอลดค่าเช่า") that mention a field but are NOT a value lookup.
	tplReasoningRe = regexp.MustCompile(`ทำไม|เพราะ|อธิบาย|เปรียบเทียบ|ถ้า|สมมติ|รวมกัน|ดีกว่า|ควร|คุ้ม|หรือว่า|งงๆ|` +
		`ยังไง|อย่างไร|วิธี|ช่องทาง|คืน|ขอลด|ลดหน่อย|ส่วนลด|ลดค่า|จัดโปร|โปรโมชั่น|ต่อรอง|ผ่อนได้|ร้องเรียน|refund`)
	// Follow-up phrasings whose meaning depends on the previous turn.
	tplFollowupRe = regexp.MustCompile(`^(แล้ว|ส่วน|งั้น)|ล่ะ|อันก่อน|เมื่อกี้|ที่แล้ว|อีกอัน`)
	// Write/flow ACTION words → defer to the model (it owns the 2-step flows).
	// Deliberately action-focused (not nouns like ประตู/แอร์/ครบกำหนด) so a
	// "รหัสประตู" or "ครบกำหนดวันไหน" LOOKUP isn't mistaken for a flow.
	tplDeferPattern = `ย้ายออก|ย้ายห้อง|ย้ายไป|คืนห้อง|เลิกเช่า|ไม่เช่าต่อ|ออกจากห้อง|ออกก่อน|ออกได้เลย|โดนยึด|` + // move-out
		`เลื่อน|ขยายเวลา|ผ่อนผัน|ผัดผ่อน|ขอผัด|ผัดไป|ยืดเวลา|ต่อเวลา|เลื่อนจ่าย|เลื่อนชำระ|ขอเวลา|` + // due-date change
		`จ่าย.{0,12}ช้า|ล่าช้า|จ่ายไม่ทัน|ขอจ่าย|จะจ่าย|ขอโอน|แบ่งจ่าย|ผ่อนจ่าย|ขอค้าง|ขอติด|ไว้ก่อน|เปลี่ยนวัน|ขอเป็นวันที่|ขอไว้|เลท|จ่ายหลัง|ล่วงหน้า|เปลี่ยนห้อง|เปลี่ยนไปอยู่|` + // late/split/reschedule phrasings
		`แจ้งซ่อม|ซ่อม|เสีย|พัง|ชำรุด|รั่ว|ไม่ติด|ไม่เย็น|ไฟดับ|น้ำไม่ไหล|อุดตัน|เปิดไม่ได้|ปิดไม่ได้|เข้าไม่ได้|ใช้ไม่ได้|ไม่ทำงาน|หลอดไฟ|แจ้งช่าง|เรียกช่าง|เคลม|มิเตอร์|` + // maintenance
		`ยกเลิก|คำขอ|ประวัติ|อนุมัติ|ที่ส่งไป|เรื่องที่แจ้ง|ค้างอยู่|ถอนเรื่อง|` + // requests/cancel/view
		`ต่อสัญญา|ตัน|` + // non-renewal ("ไม่ต่อสัญญา") + clogged ("ส้วมตัน") — over-defer is cheap
		`เลขบัญชี|บัญชีโอน|โอนค่า|QR|คิวอาร์|ใบแจ้ง|ใบเสร็จ|` + // send-bill / payment-info delivery (model tools own these)
		`คุยกับเจ้าของ|คุยกับคน|คนจริง|แอดมิน|มนุษย์|ผู้จัดการ|ผู้ดูแล|ไม่อยากคุยกับ|เปลี่ยนคน|ติดต่อเจ้าของ|ติดต่อผู้|ให้คนตอบ|พูดกับคน|ปรึกษา|ขอสาย|ขอเบอร์` // handoff
	tplDeferRe = regexp.MustCompile(tplDeferPattern)
	// Typo-tolerant companion: tenants type without tone marks (เลือน for
	// เลื่อน, ยายออก for ย้ายออก), เเ for แ, and ํา for ำ. Both the pattern
	// and the message are normalized the same way, so garbled action words
	// still defer. Over-matching is cheap (the model is the default smart
	// path); under-matching resurrects the guard-rewrite bug. `รั่ว` is
	// EXCLUDED from the normalized form: stripped to `รัว` it hides inside
	// everyday words like ครัว.
	tplDeferNormRe = regexp.MustCompile(
		strings.ReplaceAll(normalizeThaiTypos(tplDeferPattern), "|รัว", "") +
			// Extra typo shapes tone-stripping alone can't derive: น้ำรั่ว fully
			// stripped (the bare รัว is excluded — hides in ครัว — but the นำรัว
			// compound is unambiguous), เลื่น (dropped อ), and แจ้งซ่ม-style
			// vowel drops (แจงซ catches every ซ่อม mutation after stripping).
			`|นำรัว|เลืน|แจงซ`)

	tplDepositRe  = regexp.MustCompile(`มัดจำ|เงินประกัน|deposit`)
	tplKeycardRe  = regexp.MustCompile(`คีย์การ์ด|คีการ์ด|key\s*card|กี่ใบ`)
	tplWaterRate  = regexp.MustCompile(`ค่าน้ำ`)
	tplElecRate   = regexp.MustCompile(`ค่าไฟ`)
	tplRateQual   = regexp.MustCompile(`หน่วยละ|ต่อหน่วย|ขั้นต่ำ`)
	// Bill-scoped lookup patterns. Kept as strings so typo-NORMALIZED twins
	// can be derived below: unlike the sensitive value lookups (door code,
	// rent, …) a garbled bill-status question is safe to answer from the
	// template — the worst case is the tenant's own bill status, and the live
	// Q→A sweep showed the model greets instead of answering when tone-less
	// Thai ("มีคาปรับไหม") reaches it.
	tplBillTotalPat  = `บิล.*(เท่าไหร่|เท่าไร|กี่บาท|รวม|ยอด|ต้องจ่าย)|(ยอด|รวม).*บิล|ต้องจ่ายทั้งหมด|ต้องชำระทั้งหมด`
	tplBillNumberPat = `(เลขที่|หมายเลข|เลขบิล|เลข).*บิล|บิล.*(เลขที่|หมายเลข|เลขบิล|เลข)`
	tplDueDatePat    = `ครบกำหนด|กำหนดชำระ|กำหนดจ่าย|จ่ายภายในวันไหน|จ่ายวันไหน|เดดไลน์|deadline`
	tplOverduePat    = `เกินกำหนด|กี่วันแล้ว|ค่าปรับ|โดนปรับ|ค้างมา`

	tplBillTotal  = regexp.MustCompile(tplBillTotalPat)
	tplBillNumber = regexp.MustCompile(tplBillNumberPat)
	tplDueDate    = regexp.MustCompile(tplDueDatePat)
	tplOverdue    = regexp.MustCompile(tplOverduePat)

	tplBillTotalNorm  = regexp.MustCompile(normalizeThaiTypos(tplBillTotalPat))
	tplBillNumberNorm = regexp.MustCompile(normalizeThaiTypos(tplBillNumberPat))
	tplDueDateNorm    = regexp.MustCompile(normalizeThaiTypos(tplDueDatePat))
	tplOverdueNorm    = regexp.MustCompile(normalizeThaiTypos(tplOverduePat))
	// A reference to a specific room by number (privacy boundary check).
	tplRoomRefRe = regexp.MustCompile(`ห้อง\s*(\d{1,4})`)
)

// bahtF renders a (whole-baht) float with thousands separators.
func bahtF(f float64) string { return commaInt(int64(f)) }

// thaiTypoReplacer strips the characters Thai typists most often omit or
// mis-key: tone marks (่ ้ ๊ ๋), the เเ-for-แ double vowel, and the
// decomposed ํ+า for ำ. Applied to the defer pattern and to the BILL-scoped
// lookup patterns (a garbled bill-status question is safe to answer — it's
// the tenant's own bill). Never applied to the sensitive value lookups
// (door code, rent, deposit, address, move-in): those templates must not
// answer a question they might be misreading.
var thaiTypoReplacer = strings.NewReplacer("่", "", "้", "", "๊", "", "๋", "", "เเ", "แ", "ํา", "ำ")

func normalizeThaiTypos(s string) string { return thaiTypoReplacer.Replace(s) }

// deferToModel reports whether the message is an action/flow message that
// must bypass BOTH the templated lookups and the lookup-correction guards —
// matching strictly first, then typo-normalized.
func deferToModel(msg string) bool {
	return tplDeferRe.MatchString(msg) || tplDeferNormRe.MatchString(normalizeThaiTypos(msg))
}

// lookupGuardsDisabled is the gate for the post-model lookup-correction
// guards (door code / rent / move-in / address): action messages AND
// penalty/overdue talk get flow- or number-rich replies whose unrelated
// figures must never be "corrected" into a lookup answer.
func lookupGuardsDisabled(msg string) bool {
	return deferToModel(msg) || tplOverdue.MatchString(msg) ||
		tplOverdueNorm.MatchString(normalizeThaiTypos(msg))
}

// templatedLookup returns a deterministic answer for a high-confidence lookup,
// or ("", false) to defer to the LLM.
func (h *LineAIHandler) templatedLookup(
	ctx context.Context, ownerID, roomID bson.ObjectID, msg string,
	room *models.Room, apartment *models.Apartment, billTemplate *models.BillTemplate,
) (string, bool) {
	// Never hijack reasoning, follow-ups, writes, confirmations, or handoffs.
	if tplReasoningRe.MatchString(msg) || tplFollowupRe.MatchString(strings.TrimSpace(msg)) ||
		isConfirmWord(msg) || deferToModel(msg) {
		return "", false
	}
	// Privacy: a question naming a DIFFERENT room number must go to the LLM so
	// it gives the "only your room" refusal — never answer the bound room as if
	// it were the one asked about ("มัดจำห้อง 102" must not return 101's number).
	if m := tplRoomRefRe.FindStringSubmatch(msg); m != nil && m[1] != room.Number {
		return "", false
	}

	// Bill-scoped lookups first (they need to fetch the current bill). When
	// the message HAS bill intent but no current bill exists to answer from,
	// STOP here and defer — falling through to room facts turned "เดดไลน์
	// จ่ายค่าห้องเดือนนี้วันไหน" into a rent-price quote.
	if ans, billIntent := h.templatedBill(ctx, ownerID, roomID, msg, apartment, billTemplate); ans != "" {
		return ans, true
	} else if billIntent {
		return "", false
	}

	// Single-value room facts; concatenate when several are asked at once
	// ("ค่าเช่ากับมัดจำ" → both, each from its own template = both correct).
	var parts []string
	if rentAsked(msg) { // rentAsked already excludes bill-context
		rent := apartment.MonthlyRate
		if room.RoomPrice != nil && *room.RoomPrice >= 0 {
			rent = *room.RoomPrice
		}
		parts = append(parts, fmt.Sprintf("ค่าเช่าห้อง %s เดือนละ %s บาท", room.Number, commaInt(rent)))
		// Owner's rule for "ค่าห้อง": when there is NO unpaid current bill,
		// complete the answer with the utility rates (rent + what usage will
		// cost). When an unpaid bill EXISTS, Handle pushes the actual bill
		// card + QR alongside this text instead — the tenant asking about
		// their room cost almost certainly wants what they owe right now.
		if h.Bills == nil || h.currentMonthBill(ctx, ownerID, roomID) == nil {
			if it := meterItem(billTemplate, "water", "ค่าน้ำ"); it != nil {
				s := fmt.Sprintf("ค่าน้ำหน่วยละ %s บาท", bahtF(it.UnitPrice))
				if it.MinCharge != nil && *it.MinCharge > 0 {
					s += fmt.Sprintf(" (ขั้นต่ำ %s บาท)", bahtF(*it.MinCharge))
				}
				parts = append(parts, s)
			}
			if it := meterItem(billTemplate, "electric", "ค่าไฟ"); it != nil {
				parts = append(parts, fmt.Sprintf("ค่าไฟหน่วยละ %s บาท", bahtF(it.UnitPrice)))
			}
		}
	}
	if tplDepositRe.MatchString(msg) {
		parts = append(parts, fmt.Sprintf("มัดจำห้อง %s คือ %s บาท", room.Number, commaInt(room.Deposit)))
	}
	if tplKeycardRe.MatchString(msg) {
		parts = append(parts, fmt.Sprintf("ห้อง %s มีคีย์การ์ด %d ใบ", room.Number, room.KeyCards))
	}
	if moveInAsked(msg) && room.MoveInAt != nil {
		parts = append(parts, fmt.Sprintf("คุณเข้าอยู่ห้อง %s ตั้งแต่วันที่ %s", room.Number, formatThaiDateFromTime(*room.MoveInAt)))
	}
	if doorCodeAsked(msg) && room.BackupCode != "" {
		parts = append(parts, fmt.Sprintf("รหัสสำรองห้อง %s คือ %s", room.Number, room.BackupCode))
	}
	if addressAsked(msg) && strings.TrimSpace(apartment.Address) != "" {
		parts = append(parts, fmt.Sprintf("ที่อยู่%s คือ %s", apartment.Name, apartment.Address))
	}
	// Per-unit rate questions (must be qualified with หน่วยละ/ขั้นต่ำ so a bare
	// "ค่าน้ำ" follow-up about usage isn't mis-answered as a rate).
	if billTemplate != nil && tplRateQual.MatchString(msg) {
		if tplWaterRate.MatchString(msg) {
			if it := meterItem(billTemplate, "water", "ค่าน้ำ"); it != nil {
				s := fmt.Sprintf("ค่าน้ำหน่วยละ %s บาท", bahtF(it.UnitPrice))
				if it.MinCharge != nil && *it.MinCharge > 0 {
					s += fmt.Sprintf(" (ขั้นต่ำ %s บาท)", bahtF(*it.MinCharge))
				}
				parts = append(parts, s)
			}
		}
		if tplElecRate.MatchString(msg) {
			if it := meterItem(billTemplate, "electric", "ค่าไฟ"); it != nil {
				parts = append(parts, fmt.Sprintf("ค่าไฟหน่วยละ %s บาท", bahtF(it.UnitPrice)))
			}
		}
	}

	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, " และ ") + "ค่ะ", true
}

// templatedBill answers bill-scoped lookups (number / due date / overdue /
// total+breakdown). Second return = bill INTENT was detected (even if no
// answer could be built) so the caller never falls through to room facts.
func (h *LineAIHandler) templatedBill(
	ctx context.Context, ownerID, roomID bson.ObjectID, msg string,
	apartment *models.Apartment, billTemplate *models.BillTemplate,
) (string, bool) {
	norm := normalizeThaiTypos(msg)
	wantsNumber := tplBillNumber.MatchString(msg) || tplBillNumberNorm.MatchString(norm)
	wantsTotal := tplBillTotal.MatchString(msg) || tplBillTotalNorm.MatchString(norm)
	wantsDue := tplDueDate.MatchString(msg) || tplDueDateNorm.MatchString(norm)
	wantsOverdue := tplOverdue.MatchString(msg) || tplOverdueNorm.MatchString(norm)
	// Specific line item inside the bill ("ค่าเช่าในบิล", "ค่าน้ำในบิล").
	lineItem := ""
	if billWordRe.MatchString(msg) {
		switch {
		case strings.Contains(msg, "ค่าเช่า"):
			lineItem = "rent"
		case strings.Contains(msg, "ค่าน้ำ") && !strings.Contains(msg, "ค่าไฟ"):
			lineItem = "water"
		case strings.Contains(msg, "ค่าไฟ") && !strings.Contains(msg, "ค่าน้ำ"):
			lineItem = "electric"
		}
	}
	billIntent := wantsNumber || wantsTotal || wantsDue || wantsOverdue || lineItem != ""
	if !billIntent {
		return "", false
	}
	if h.Bills == nil {
		return "", true
	}
	bill := h.currentMonthBill(ctx, ownerID, roomID)
	if bill == nil {
		return "", true // let the model explain "no current bill"
	}
	yearBE := bill.Year + 543
	monthTh := thaiMonthName(bill.Month)
	// resolveBillPenaltyTerms so legacy bills (no due-date snapshot) inherit
	// the apartment's terms instead of silently reporting "no due date".
	dueDate, perDay, penEnabled := resolveBillPenaltyTerms(bill, apartment)
	_, pen := helpers.ComputePenalty(dueDate, perDay, penEnabled, time.Now())
	// Calendar days past due — nonzero even when penalties are disabled, so
	// a penalty-free hostel's tenant still gets a truthful "overdue" answer.
	days := calendarOverdueDays(dueDate, time.Now())

	if lineItem != "" && !wantsTotal {
		for _, ln := range bill.Lines {
			if ln.ItemID == lineItem {
				if ln.HasMeter {
					return fmt.Sprintf("ค่า%sในบิลเดือน%s %d: %s หน่วย × %s บาท = %s บาทค่ะ",
						strings.TrimPrefix(ln.Label, "ค่า"), monthTh, yearBE, bahtF(ln.Qty), bahtF(ln.UnitPrice), bahtF(ln.Amount)), true
				}
				return fmt.Sprintf("%sในบิลเดือน%s %d คือ %s บาทค่ะ", ln.Label, monthTh, yearBE, bahtF(ln.Amount)), true
			}
		}
	}
	if wantsNumber && !wantsTotal {
		return fmt.Sprintf("บิลเดือน%s %d เลขที่ %s ค่ะ", monthTh, yearBE, bill.BillNumber), true
	}
	if wantsDue && !wantsTotal && !wantsOverdue {
		s := fmt.Sprintf("บิลเดือน%s %d ครบกำหนดชำระวันที่ %s%s ค่ะ", monthTh, yearBE, thaiDateISO(dueDate), dueTodaySuffix(dueDate))
		if days > 0 {
			s += fmt.Sprintf(" (ตอนนี้เกินกำหนดมาแล้ว %d วันค่ะ)", days)
		}
		return s, true
	}
	if wantsOverdue && !wantsTotal {
		if days > 0 && pen > 0 {
			return fmt.Sprintf("บิลเดือน%s %d เกินกำหนดมาแล้ว %d วัน มีค่าปรับ %s บาท รวมที่ต้องชำระตอนนี้ %s บาทค่ะ",
				monthTh, yearBE, days, bahtF(pen), bahtF(bill.GrandTotal+pen)), true
		}
		if days > 0 {
			return fmt.Sprintf("บิลเดือน%s %d เกินกำหนดมาแล้ว %d วันค่ะ (หอไม่คิดค่าปรับ) ยอดที่ต้องชำระ %s บาทค่ะ",
				monthTh, yearBE, days, bahtF(bill.GrandTotal)), true
		}
		return fmt.Sprintf("บิลเดือน%s %d ยังไม่เกินกำหนดค่ะ ครบกำหนดวันที่ %s%s ยอดที่ต้องชำระ %s บาทค่ะ",
			monthTh, yearBE, thaiDateISO(dueDate), dueTodaySuffix(dueDate), bahtF(bill.GrandTotal)), true
	}
	if wantsTotal {
		return renderBillFull(bill, monthTh, yearBE, days, pen), true
	}
	return "", true
}

// renderBillFull renders the full bill: header + per-line breakdown + (penalty
// or due notice). Mirrors the format the LLM used to produce.
func renderBillFull(bill *models.Bill, monthTh string, yearBE, days int, pen float64) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "บิลเดือน%s %d รวม %s บาท ยังไม่ชำระค่ะ", monthTh, yearBE, bahtF(bill.GrandTotal))
	for _, ln := range bill.Lines {
		if ln.Amount == 0 && !ln.HasMeter {
			continue
		}
		if ln.HasMeter {
			raw := ln.Qty * ln.UnitPrice
			if ln.Amount > raw+0.5 { // min charge applied
				fmt.Fprintf(&sb, "\n- %s %s หน่วย × %s บาท = %s บาท (ขั้นต่ำ %s บาท)",
					ln.Label, bahtF(ln.Qty), bahtF(ln.UnitPrice), bahtF(raw), bahtF(ln.Amount))
			} else {
				fmt.Fprintf(&sb, "\n- %s %s หน่วย × %s บาท = %s บาท",
					ln.Label, bahtF(ln.Qty), bahtF(ln.UnitPrice), bahtF(ln.Amount))
			}
		} else {
			fmt.Fprintf(&sb, "\n- %s %s บาท", ln.Label, bahtF(ln.Amount))
		}
	}
	if days > 0 && pen > 0 {
		fmt.Fprintf(&sb, "\nบิลนี้เกินกำหนดมาแล้ว %d วัน มีค่าปรับ %s บาท รวมที่ต้องชำระตอนนี้ %s บาทค่ะ",
			days, bahtF(pen), bahtF(bill.GrandTotal+pen))
	} else if days > 0 {
		fmt.Fprintf(&sb, "\nบิลนี้เกินกำหนดมาแล้ว %d วันค่ะ (หอไม่คิดค่าปรับ)", days)
	} else if dn := strings.TrimSpace(bill.TemplateSnapshot.DueNotice); dn != "" {
		fmt.Fprintf(&sb, "\n%s", dn)
	}
	return sb.String()
}

// currentMonthBill returns the room's pending bill for the current calendar
// month, or nil.
func (h *LineAIHandler) currentMonthBill(ctx context.Context, ownerID, roomID bson.ObjectID) *models.Bill {
	pend, err := h.Bills.ListByRoom(ctx, ownerID, roomID, "pending", 24)
	if err != nil {
		return nil
	}
	now := time.Now()
	for i := range pend {
		if pend[i].Year == now.Year() && pend[i].Month == int(now.Month()) {
			return &pend[i]
		}
	}
	return nil
}

// meterItem finds a metered template item by id (preferred) or label substring.
func meterItem(tpl *models.BillTemplate, id, labelHint string) *models.BillItem {
	if tpl == nil {
		return nil
	}
	for i := range tpl.Items {
		if tpl.Items[i].ID == id {
			return &tpl.Items[i]
		}
	}
	for i := range tpl.Items {
		if strings.Contains(tpl.Items[i].Label, labelHint) {
			return &tpl.Items[i]
		}
	}
	return nil
}
