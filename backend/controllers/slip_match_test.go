package controllers

import (
	"testing"

	"sabuyhor/backend/models"
)

func TestDecideSlipMatch(t *testing.T) {
	type tc struct {
		name       string
		bill       models.Bill
		slip       float64
		penalty    float64
		wantAction slipMatchAction
		wantCredit float64
		wantExpect float64
	}
	cases := []tc{
		{
			name:       "one-slip-full-pay-no-penalty",
			bill:       models.Bill{GrandTotal: 4500},
			slip:       4500, penalty: 0,
			wantAction: slipMatchComplete, wantCredit: 4500, wantExpect: 4500,
		},
		{
			name:       "one-slip-full-pay-with-penalty",
			bill:       models.Bill{GrandTotal: 4500},
			slip:       5000, penalty: 500,
			wantAction: slipMatchComplete, wantCredit: 5000, wantExpect: 5000,
		},
		{
			// CRITICAL: a tenant paying just grandTotal while a
			// penalty is outstanding must NOT auto-close the bill.
			// The system records this as a PARTIAL credit so the
			// penalty stays visible until an admin either collects
			// or explicitly waives it. Prevents tenants from
			// silently self-waiving by short-paying.
			name:       "base-only-when-penalty-outstanding-is-partial",
			bill:       models.Bill{GrandTotal: 4500},
			slip:       4500, penalty: 500,
			wantAction: slipMatchPartial, wantCredit: 4500, wantExpect: 5000,
		},
		{
			name:       "no-penalty-base-pays-bill",
			bill:       models.Bill{GrandTotal: 4500},
			slip:       4500, penalty: 0,
			wantAction: slipMatchComplete, wantCredit: 4500, wantExpect: 4500,
		},
		{
			name:       "partial-first-slip",
			bill:       models.Bill{GrandTotal: 4500},
			slip:       2000, penalty: 500,
			wantAction: slipMatchPartial, wantCredit: 2000, wantExpect: 5000,
		},
		{
			name:       "second-slip-completes-locked-partial",
			bill:       models.Bill{GrandTotal: 4500, ExpectedTotal: 5000, PaidAmount: 4500},
			slip:       500, penalty: 999, // current penalty IGNORED because expected_total is locked
			wantAction: slipMatchComplete, wantCredit: 500, wantExpect: 5000,
		},
		{
			name:       "slip-too-big-skips",
			bill:       models.Bill{GrandTotal: 4500},
			slip:       6000, penalty: 0,
			wantAction: slipMatchSkip,
		},
		{
			name:       "zero-slip-skips",
			bill:       models.Bill{GrandTotal: 4500},
			slip:       0, penalty: 0,
			wantAction: slipMatchSkip,
		},
		{
			name:       "forgiving-skipped-when-partial-already-started",
			bill:       models.Bill{GrandTotal: 4500, ExpectedTotal: 5000, PaidAmount: 1000},
			slip:       4500, penalty: 500,
			// expected=5000, residual=4000, slip=4500 — overshoots residual
			// AND paid_amount > 0 so forgiving is off. → skip.
			wantAction: slipMatchSkip,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out := decideSlipMatch(&c.bill, c.slip, c.penalty)
			if out.Action != c.wantAction {
				t.Fatalf("action = %s, want %s", out.Action, c.wantAction)
			}
			if c.wantAction == slipMatchSkip {
				return
			}
			if !approxEq(out.AmountCredited, c.wantCredit) {
				t.Errorf("credit = %v, want %v", out.AmountCredited, c.wantCredit)
			}
			if !approxEq(out.LockExpected, c.wantExpect) {
				t.Errorf("lockExpected = %v, want %v", out.LockExpected, c.wantExpect)
			}
		})
	}
}

func TestEffectiveResidual(t *testing.T) {
	cases := []struct {
		name     string
		bill     models.Bill
		penalty  float64
		want     float64
	}{
		{
			name: "fresh-bill-no-payment-no-penalty",
			bill: models.Bill{GrandTotal: 4500},
			penalty: 0, want: 4500,
		},
		{
			name: "fresh-bill-with-penalty",
			bill: models.Bill{GrandTotal: 4500},
			penalty: 500, want: 5000,
		},
		{
			name: "locked-after-partial",
			bill: models.Bill{GrandTotal: 4500, ExpectedTotal: 5000, PaidAmount: 1000},
			penalty: 999, // ignored
			want: 4000,
		},
		{
			name: "fully-paid-residual-zero",
			bill: models.Bill{GrandTotal: 4500, ExpectedTotal: 4500, PaidAmount: 4500},
			penalty: 0, want: 0,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := effectiveResidual(&c.bill, c.penalty)
			if !approxEq(got, c.want) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}
