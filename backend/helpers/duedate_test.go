package helpers

import (
	"testing"
	"time"
)

func TestComputeDueDate(t *testing.T) {
	cases := []struct {
		name        string
		year, month int
		dueDay      int
		want        string
	}{
		{"jan-period-due-feb-5", 2026, 1, 5, "2026-02-05"},
		{"dec-rolls-to-next-year", 2026, 12, 5, "2027-01-05"},
		{"clamps-day-31-to-28", 2026, 1, 31, "2026-02-28"},
		{"zero-day-uses-default-5", 2026, 1, 0, "2026-02-05"},
		{"negative-day-uses-default-5", 2026, 1, -3, "2026-02-05"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ComputeDueDate(tc.year, tc.month, tc.dueDay)
			if got != tc.want {
				t.Fatalf("ComputeDueDate(%d, %d, %d) = %q, want %q",
					tc.year, tc.month, tc.dueDay, got, tc.want)
			}
		})
	}
}

func TestComputePenalty(t *testing.T) {
	bkk := bangkokLocation()
	due := "2026-02-05"
	cases := []struct {
		name        string
		now         time.Time
		perDay      float64
		enabled     bool
		wantDays    int
		wantAmount  float64
	}{
		{
			name:    "on-due-date-not-overdue",
			now:     time.Date(2026, 2, 5, 23, 59, 0, 0, bkk),
			perDay:  100, enabled: true,
			wantDays: 0, wantAmount: 0,
		},
		{
			name:    "one-day-late",
			now:     time.Date(2026, 2, 6, 0, 0, 0, 0, bkk),
			perDay:  100, enabled: true,
			wantDays: 1, wantAmount: 100,
		},
		{
			name:    "nine-days-late",
			now:     time.Date(2026, 2, 14, 12, 0, 0, 0, bkk),
			perDay:  100, enabled: true,
			wantDays: 9, wantAmount: 900,
		},
		{
			name:    "disabled-returns-zero",
			now:     time.Date(2026, 2, 14, 0, 0, 0, 0, bkk),
			perDay:  100, enabled: false,
			wantDays: 0, wantAmount: 0,
		},
		{
			name:    "zero-perday-returns-zero",
			now:     time.Date(2026, 2, 14, 0, 0, 0, 0, bkk),
			perDay:  0, enabled: true,
			wantDays: 0, wantAmount: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			days, amount := ComputePenalty(due, tc.perDay, tc.enabled, tc.now)
			if days != tc.wantDays {
				t.Errorf("days = %d, want %d", days, tc.wantDays)
			}
			if amount != tc.wantAmount {
				t.Errorf("amount = %v, want %v", amount, tc.wantAmount)
			}
		})
	}
}

func TestComputePenalty_EmptyDueDate(t *testing.T) {
	days, amount := ComputePenalty("", 100, true, time.Now())
	if days != 0 || amount != 0 {
		t.Fatalf("legacy bill with empty due date should yield zero, got (%d, %v)", days, amount)
	}
}

// NextDueDate is the NEW rule for fresh bills: first dueDay on/after the
// bill date. The table pins the exact cases the owner approved.
func TestNextDueDate(t *testing.T) {
	bkk, _ := time.LoadLocation("Asia/Bangkok")
	d := func(y int, m time.Month, day int) time.Time {
		return time.Date(y, m, day, 10, 0, 0, 0, bkk)
	}
	cases := []struct {
		name   string
		from   time.Time
		dueDay int
		want   string
	}{
		{"issued 1 Aug → due 5 Aug", d(2026, time.August, 1), 5, "2026-08-05"},
		{"issued 29 Jul → due 5 Aug", d(2026, time.July, 29), 5, "2026-08-05"},
		{"issued ON the 5th → due same day", d(2026, time.August, 5), 5, "2026-08-05"},
		{"issued 6 Aug → due 5 Sep", d(2026, time.August, 6), 5, "2026-09-05"},
		{"December rolls into January", d(2026, time.December, 20), 5, "2027-01-05"},
		{"dueDay 28 late in month", d(2026, time.August, 29), 28, "2026-09-28"},
		{"dueDay clamped from 31 to 28", d(2026, time.February, 1), 31, "2026-02-28"},
		{"dueDay 0 falls back to default 5", d(2026, time.August, 1), 0, "2026-08-05"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := NextDueDate(c.from, c.dueDay); got != c.want {
				t.Errorf("NextDueDate(%s, %d) = %s, want %s",
					c.from.Format("2006-01-02"), c.dueDay, got, c.want)
			}
		})
	}
}
