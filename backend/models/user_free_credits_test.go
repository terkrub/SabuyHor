package models

import (
	"testing"
	"time"
)

func ptrTime(t time.Time) *time.Time { return &t }

// TestEffectiveFreeCredits covers the expiry semantics of the free wallet.
func TestEffectiveFreeCredits(t *testing.T) {
	now := time.Date(2026, 7, 12, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		u      User
		want   int64
	}{
		{"no free credits", User{FreeCredits: 0, FreeCreditsExpireAt: ptrTime(now.Add(time.Hour))}, 0},
		{"unexpired", User{FreeCredits: 100, FreeCreditsExpireAt: ptrTime(now.Add(time.Hour))}, 100},
		{"expired", User{FreeCredits: 100, FreeCreditsExpireAt: ptrTime(now.Add(-time.Hour))}, 0},
		{"expires exactly now = expired", User{FreeCredits: 100, FreeCreditsExpireAt: ptrTime(now)}, 0},
		{"no expiry set = never expires", User{FreeCredits: 100, FreeCreditsExpireAt: nil}, 100},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.u.EffectiveFreeCredits(now); got != c.want {
				t.Fatalf("EffectiveFreeCredits = %d, want %d", got, c.want)
			}
		})
	}
}

// TestTotalSpendable sums paid + un-expired free.
func TestTotalSpendable(t *testing.T) {
	now := time.Date(2026, 7, 12, 10, 0, 0, 0, time.UTC)
	u := User{Credits: 40, FreeCredits: 100, FreeCreditsExpireAt: ptrTime(now.Add(time.Hour))}
	if got := u.TotalSpendable(now); got != 140 {
		t.Fatalf("TotalSpendable (unexpired) = %d, want 140", got)
	}
	expired := User{Credits: 40, FreeCredits: 100, FreeCreditsExpireAt: ptrTime(now.Add(-time.Hour))}
	if got := expired.TotalSpendable(now); got != 40 {
		t.Fatalf("TotalSpendable (expired free) = %d, want 40 (paid only)", got)
	}
}

// TestPublicBreakdown asserts Public() reports total in Credits and never leaks
// a stale expiry once the free wallet is spent/expired.
func TestPublicBreakdown(t *testing.T) {
	// Expired free wallet: Credits must be paid-only, expiry suppressed.
	past := time.Now().UTC().Add(-time.Hour)
	u := User{Credits: 25, FreeCredits: 100, FreeCreditsExpireAt: &past}
	p := u.Public()
	if p.Credits != 25 || p.PaidCredits != 25 || p.FreeCredits != 0 {
		t.Fatalf("expired: got total=%d paid=%d free=%d, want 25/25/0", p.Credits, p.PaidCredits, p.FreeCredits)
	}
	if p.FreeCreditsExpireAt != nil {
		t.Fatalf("expired: FreeCreditsExpireAt should be nil, got %v", p.FreeCreditsExpireAt)
	}

	// Active free wallet: total = paid + free, expiry surfaced.
	future := time.Now().UTC().Add(24 * time.Hour)
	u2 := User{Credits: 25, FreeCredits: 100, FreeCreditsExpireAt: &future}
	p2 := u2.Public()
	if p2.Credits != 125 || p2.PaidCredits != 25 || p2.FreeCredits != 100 {
		t.Fatalf("active: got total=%d paid=%d free=%d, want 125/25/100", p2.Credits, p2.PaidCredits, p2.FreeCredits)
	}
	if p2.FreeCreditsExpireAt == nil {
		t.Fatalf("active: FreeCreditsExpireAt should be surfaced")
	}
}

// TestServiceConfigSanitizeFreeCredits guards against the free-credit policy
// being truncated by the per-action charge clamp (0..100).
func TestServiceConfigSanitizeFreeCredits(t *testing.T) {
	c := ServiceConfig{FreeCredits: 500, FreeCreditsValidDays: 30, BillCharge: 1}
	c.Sanitize()
	if c.FreeCredits != 500 {
		t.Fatalf("FreeCredits truncated to %d — must NOT share the 0..100 charge clamp", c.FreeCredits)
	}
	if c.FreeCreditsValidDays != 30 {
		t.Fatalf("FreeCreditsValidDays = %d, want 30", c.FreeCreditsValidDays)
	}
	// Out-of-range values still clamp to their own wide bounds.
	c2 := ServiceConfig{FreeCredits: 999999, FreeCreditsValidDays: 99999}
	c2.Sanitize()
	if c2.FreeCredits != 100000 || c2.FreeCreditsValidDays != 3650 {
		t.Fatalf("clamp = %d/%d, want 100000/3650", c2.FreeCredits, c2.FreeCreditsValidDays)
	}
}
