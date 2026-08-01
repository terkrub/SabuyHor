package helpers

import (
	"time"
)

// Defaults for bills. Owners can override per-apartment via the
// apartment edit form; the apartment values are then snapshotted onto
// each bill at creation so historical bills preserve their terms even
// if the apartment defaults change later.
const (
	DefaultDueDay        = 5
	DefaultPenaltyPerDay = 100.0
)

// NormalizeDueDay clamps the requested day-of-month into [1, 28]. Why
// not 31? Because not every month has a 31st — using 31 would mean
// February's due date silently rolls to March 3. Capping at 28 keeps
// the date stable across all months. Owners who really want "the 30th"
// can pick 28; tenants don't care about the 2-day difference.
func NormalizeDueDay(d int) int {
	if d < 1 {
		return DefaultDueDay
	}
	if d > 28 {
		return 28
	}
	return d
}

// NormalizePenaltyPerDay returns a sensible non-negative value. A
// negative penalty makes no sense (the apartment would owe the tenant
// for being late); collapse it to zero.
func NormalizePenaltyPerDay(v float64) float64 {
	if v < 0 {
		return 0
	}
	return v
}

// NextDueDate returns the first occurrence of dueDay ON OR AFTER `from`
// (Bangkok), as YYYY-MM-DD. This is how "จ่ายภายในวันที่ 5" works in
// practice: a bill issued 1 Aug is due 5 Aug; issued 6 Aug → 5 Sep;
// issued exactly on the 5th is due that same day (overdue starts the day
// AFTER the due date, so same-day is still on time). Never in the past —
// a late-created bill can never start life already accruing penalty.
// Used for NEW bills; ComputeDueDate below remains the legacy period
// convention for old bills that predate the due-date snapshot.
func NextDueDate(from time.Time, dueDay int) string {
	dueDay = NormalizeDueDay(dueDay)
	f := from.In(bangkokLocation())
	y, m := f.Year(), f.Month()
	if f.Day() > dueDay {
		m++ // time.Date normalizes December overflow into January
	}
	return time.Date(y, m, dueDay, 0, 0, 0, 0, bangkokLocation()).Format("2006-01-02")
}

// ComputeDueDate returns the due date string (YYYY-MM-DD) for a bill
// covering (year, month). LEGACY convention: a bill for period N falls
// due on the dueDay of month N+1 (so a January bill is due February 5 by
// default). Kept ONLY for resolveBillPenaltyTerms' fallback on historical
// bills that predate the due-date snapshot — their penalty terms must
// stay what they were when issued. New bills use NextDueDate above.
func ComputeDueDate(year, month, dueDay int) string {
	dueDay = NormalizeDueDay(dueDay)
	// Month+1 with December-roll. time.Date normalizes overflow but
	// keeping it explicit makes the intent obvious to a reader.
	dueMonth := time.Month(month + 1)
	dueYear := year
	if month >= 12 {
		dueMonth = time.January
		dueYear = year + 1
	}
	t := time.Date(dueYear, dueMonth, dueDay, 0, 0, 0, 0, bangkokLocation())
	return t.Format("2006-01-02")
}

// ComputePenalty returns the days overdue and the monetary penalty for
// a pending bill, given its due date, the daily penalty, and whether
// the apartment has overdue penalties enabled at all. now is passed in
// so callers can pin "today" to whatever timezone they care about
// (typically Asia/Bangkok). Returns (0, 0) when:
//   - penalties are disabled
//   - perDay <= 0
//   - dueDateStr is unparseable / empty (legacy bills predating this feature)
//   - now is not yet past the due date
//
// Penalties only apply to PENDING bills — callers are expected to
// short-circuit when bill.Status != pending.
func ComputePenalty(
	dueDateStr string,
	penaltyPerDay float64,
	penaltyEnabled bool,
	now time.Time,
) (daysOverdue int, amount float64) {
	if !penaltyEnabled || penaltyPerDay <= 0 || dueDateStr == "" {
		return 0, 0
	}
	due, err := time.ParseInLocation("2006-01-02", dueDateStr, bangkokLocation())
	if err != nil {
		return 0, 0
	}
	// "Overdue" starts the day AFTER the due date — i.e. paying on the
	// due date itself is on time. We compute days by truncating both
	// sides to the start of their day in Bangkok, so a bill due
	// 2026-02-05 first becomes overdue at 2026-02-06 00:00 +07:00.
	dueStart := time.Date(due.Year(), due.Month(), due.Day(), 0, 0, 0, 0, bangkokLocation())
	nowBkk := now.In(bangkokLocation())
	nowStart := time.Date(nowBkk.Year(), nowBkk.Month(), nowBkk.Day(), 0, 0, 0, 0, bangkokLocation())
	diffDays := int(nowStart.Sub(dueStart).Hours() / 24)
	if diffDays <= 0 {
		return 0, 0
	}
	return diffDays, float64(diffDays) * penaltyPerDay
}

// bangkokLocation lazily resolves Asia/Bangkok with a UTC fallback so
// systems without tzdata still produce a stable answer. UTC+7 has no
// DST so the fallback is fine.
func bangkokLocation() *time.Location {
	if bkk != nil {
		return bkk
	}
	loc, err := time.LoadLocation("Asia/Bangkok")
	if err != nil {
		bkk = time.FixedZone("ICT", 7*60*60)
	} else {
		bkk = loc
	}
	return bkk
}

var bkk *time.Location
