package controllers

// ─── Overdue/penalty truth guard ─────────────────────────────────────────────
//
// The 30B sometimes "computes" overdue state itself — the real A14 incident:
// bill due 5 ส.ค. (that same day), yet the reply said "เกินกำหนดมาแล้ว 4 วัน
// มีค่าปรับ 100 บาท" (4 = days since the BILL date, 100 = the per-day rate
// quoted once). ComputePenalty said 0/0; nothing in the tool results carried
// those numbers. Same guard philosophy as the door-code / rent guards, but
// LINE-SCOPED: action/flow replies must survive intact (only the false claim
// lines are removed), so unlike the lookup guards this one runs on every
// reply, action or not.
//
// Both directions are enforced against Go-computed truth over the tenant's
// PENDING bills (apartment fallback for legacy bills — same resolution the
// owner UI uses):
//   - reply claims overdue days / a penalty amount that matches NO pending
//     bill → the claiming lines are dropped and one canonical truth line is
//     appended;
//   - reply asserts "ยังไม่เกินกำหนด/ไม่มีค่าปรับ" while the CURRENT month's
//     bill IS overdue → same treatment.
// Policy statements ("ค่าปรับวันละ 100 บาท", "…100 บาทต่อวัน") and
// conditional/explanatory lines (ถ้า…, เมื่ออนุมัติ…) are never touched.

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/helpers"
	"sabuyhor/backend/models"
)

// billDueTruth is the Go-computed due/penalty state of one pending bill.
type billDueTruth struct {
	monthTh string
	yearBE  int
	days    int     // days overdue (0 = not overdue)
	pen     float64 // accrued penalty
	base    float64 // grand total without penalty
	total   float64 // grand total + penalty
	due     string  // effective due date (ISO)
	current bool    // bill of the current calendar month
}

var (
	// Cheap precheck: only fetch bills / scan lines when the reply talks
	// about overdue state or penalties at all.
	overdueMentionRe = regexp.MustCompile(`เกินกำหนด|ค่าปรับ|โดนปรับ|ถูกปรับ`)

	// "เกินกำหนด(มาแล้ว) N วัน" — a factual claim of days overdue.
	overdueDaysClaimRe = regexp.MustCompile(`เกินกำหนด(?:ชำระ)?\s*(?:มา)?(?:แล้ว)?\s*(\d+)\s*วัน`)

	// Bare "เกินกำหนดแล้ว" assertion (no number).
	bareOverdueAssertRe = regexp.MustCompile(`เกินกำหนด(?:ชำระ)?(?:มา)?แล้ว`)

	// "(มี)ค่าปรับ N บาท" — a factual claim of an accrued penalty. "วันละ"
	// between ปรับ and the number never matches (\s* only), which is what
	// keeps rate statements ("ค่าปรับวันละ 100 บาท") out.
	penaltyAmtClaimRe = regexp.MustCompile(`(?:(?:มี|โดน|ถูก|เสีย)?ค่าปรับ|โดนปรับ|ถูกปรับ)(?:ล่าช้า|สะสม|รวม|แล้ว|ตอนนี้|อีก)?\s*([\d,]+(?:\.\d+)?)\s*บาท`)

	// "ยังไม่เกินกำหนด" — false reassurance when calendar-overdue.
	notOverdueAssertRe = regexp.MustCompile(`ยังไม่เกินกำหนด|ไม่ได้เกินกำหนด`)

	// "ไม่มีค่าปรับ" — false reassurance when a penalty HAS accrued. Kept
	// separate from the date assertion: a penalty-disabled bill can be
	// overdue AND truthfully have no penalty.
	noPenaltyAssertRe = regexp.MustCompile(`ยังไม่มีค่าปรับ|ไม่มีค่าปรับ|ไม่คิดค่าปรับ|ไม่โดนปรับ|ไม่ถูกปรับ|ไม่ต้องเสียค่าปรับ`)

	// Lines that explain policy/conditions rather than state facts.
	conditionalWordRe = regexp.MustCompile(`ถ้า|หาก|กรณี|เมื่อ|สมมติ|เผื่อ`)
)

// bangkokTodayISO returns "today" in Asia/Bangkok as YYYY-MM-DD — the same
// day boundary ComputePenalty uses.
func bangkokTodayISO(now time.Time) string {
	loc, err := time.LoadLocation("Asia/Bangkok")
	if err != nil {
		loc = time.FixedZone("ICT", 7*60*60)
	}
	return now.In(loc).Format("2006-01-02")
}

// dueTodaySuffix marks a due date that is today — "ครบกำหนดชำระวันที่ 5
// สิงหาคม 2569 (วันนี้)" — so neither the tenant nor the model has to work
// out that the date is today.
func dueTodaySuffix(dueDateISO string) string {
	if dueDateISO != "" && dueDateISO == bangkokTodayISO(time.Now()) {
		return " (วันนี้)"
	}
	return ""
}

// calendarOverdueDays is days past the due date regardless of penalty
// settings — a penalty-disabled bill can still be truthfully "overdue".
func calendarOverdueDays(dueDate string, now time.Time) int {
	d, _ := helpers.ComputePenalty(dueDate, 1, true, now)
	return d
}

// pendingDueTruths computes the due/penalty truth of every pending bill of
// the room, newest first (repository order). days is CALENDAR days past due;
// pen is the actual accrued penalty (0 when penalties are off).
func (h *LineAIHandler) pendingDueTruths(
	ctx context.Context, ownerID, roomID bson.ObjectID, apartment *models.Apartment,
) []billDueTruth {
	if h.Bills == nil {
		return nil
	}
	pend, err := h.Bills.ListByRoom(ctx, ownerID, roomID, "pending", 24)
	if err != nil {
		return nil
	}
	now := time.Now()
	out := make([]billDueTruth, 0, len(pend))
	for i := range pend {
		b := &pend[i]
		due, perDay, enabled := resolveBillPenaltyTerms(b, apartment)
		_, p := helpers.ComputePenalty(due, perDay, enabled, now)
		out = append(out, billDueTruth{
			monthTh: thaiMonthName(b.Month), yearBE: b.Year + 543,
			days: calendarOverdueDays(due, now), pen: p,
			base: b.GrandTotal, total: b.GrandTotal + p, due: due,
			current: b.Year == now.Year() && b.Month == int(now.Month()),
		})
	}
	return out
}

// canonicalDueLine renders the one true due-status sentence for the most
// relevant bill (current month first, else the most-overdue pending one).
func canonicalDueLine(truths []billDueTruth) string {
	var t *billDueTruth
	for i := range truths {
		if truths[i].current {
			t = &truths[i]
			break
		}
	}
	if t == nil {
		for i := range truths {
			if t == nil || truths[i].days > t.days {
				t = &truths[i]
			}
		}
	}
	if t == nil {
		return "ตอนนี้ไม่มีบิลค้างชำระค่ะ"
	}
	if t.days > 0 && t.pen > 0 {
		return fmt.Sprintf("บิลเดือน%s %d เกินกำหนดมาแล้ว %d วัน มีค่าปรับ %s บาท รวมที่ต้องชำระตอนนี้ %s บาทค่ะ",
			t.monthTh, t.yearBE, t.days, bahtF(t.pen), bahtF(t.total))
	}
	if t.days > 0 { // overdue but the apartment doesn't charge penalties
		return fmt.Sprintf("บิลเดือน%s %d เกินกำหนดมาแล้ว %d วันค่ะ (หอไม่คิดค่าปรับ) ยอดที่ต้องชำระ %s บาทค่ะ",
			t.monthTh, t.yearBE, t.days, bahtF(t.base))
	}
	return fmt.Sprintf("บิลเดือน%s %d ยังไม่เกินกำหนดค่ะ ครบกำหนดชำระวันที่ %s%s ยอดที่ต้องชำระ %s บาทค่ะ",
		t.monthTh, t.yearBE, thaiDateISO(t.due), dueTodaySuffix(t.due), bahtF(t.base))
}

// sanitizeOverdueClaims verifies every overdue/penalty claim in the reply
// against the computed truths. Returns the corrected reply and whether
// anything changed. Pure function — the Handle wrapper fetches the bills.
func sanitizeOverdueClaims(reply string, truths []billDueTruth) (string, bool) {
	if !overdueMentionRe.MatchString(reply) {
		return reply, false
	}
	anyOverdue := false
	currentDaysOver := false
	currentPenOver := false
	for _, t := range truths {
		if t.days > 0 {
			anyOverdue = true
			if t.current {
				currentDaysOver = true
			}
		}
		if t.current && t.pen > 0 {
			currentPenOver = true
		}
	}
	daysMatchesTruth := func(d int) bool {
		for _, t := range truths {
			if t.days > 0 && t.days == d {
				return true
			}
		}
		return false
	}
	penMatchesTruth := func(v float64) bool {
		for _, t := range truths {
			if t.days > 0 && v > t.pen-0.5 && v < t.pen+0.5 {
				return true
			}
		}
		return false
	}

	lines := strings.Split(reply, "\n")
	kept := lines[:0]
	changed := false
	for _, ln := range lines {
		bad := false
		conditional := conditionalWordRe.MatchString(ln)
		if !conditional {
			for _, m := range overdueDaysClaimRe.FindAllStringSubmatch(ln, -1) {
				d, _ := strconv.Atoi(m[1])
				if !daysMatchesTruth(d) {
					bad = true
				}
			}
			// Bare "เกินกำหนดแล้ว" with nothing actually overdue. The ยังไม่
			// check keeps "ยังไม่เกินกำหนด…แล้ว…" phrasings safe.
			if !bad && !anyOverdue && bareOverdueAssertRe.MatchString(ln) &&
				!strings.Contains(ln, "ยังไม่") && !strings.Contains(ln, "ไม่ได้เกิน") {
				bad = true
			}
			if !bad {
				for _, idx := range penaltyAmtClaimRe.FindAllStringSubmatchIndex(ln, -1) {
					after := ln[idx[1]:]
					if strings.HasPrefix(after, "ต่อวัน") || strings.HasPrefix(after, "/วัน") {
						continue // per-day rate = policy, not a claim
					}
					v, _ := strconv.ParseFloat(strings.ReplaceAll(ln[idx[2]:idx[3]], ",", ""), 64)
					if !penMatchesTruth(v) {
						bad = true
						break
					}
				}
			}
			if !bad && currentDaysOver && notOverdueAssertRe.MatchString(ln) {
				bad = true
			}
			if !bad && currentPenOver && noPenaltyAssertRe.MatchString(ln) {
				bad = true
			}
		}
		if bad {
			changed = true
			continue
		}
		kept = append(kept, ln)
	}
	if !changed {
		return reply, false
	}
	canonical := canonicalDueLine(truths)
	out := strings.TrimSpace(strings.Join(kept, "\n"))
	if !strings.Contains(out, canonical) {
		if out != "" {
			out += "\n"
		}
		out += canonical
	}
	return out, true
}
