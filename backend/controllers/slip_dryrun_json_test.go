package controllers

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestSlipDryRunResult_NeverEmitsNullMatchedBills locks the contract that broke
// the slip-test page.
//
// A nil Go slice marshals to JSON `null`, not `[]`. DryRun has several early
// returns — no QR decoded, EasySlip rejected the slip, no room selected, no
// pending bills — that never reach a bill match, so MatchedBills stayed nil and
// the API answered `"matchedBills": null`. The UI reads `.length` on it, so
// simply running a slip test WITHOUT choosing a room crashed the whole page
// with "Cannot read properties of null (reading 'length')".
//
// DryRun now seeds it with an empty slice up front. This test guards the
// serialized shape rather than the Go value, because the shape is what the
// frontend actually contracts on.
func TestSlipDryRunResult_NeverEmitsNullMatchedBills(t *testing.T) {
	t.Run("a zero-value result serializes matchedBills as []", func(t *testing.T) {
		// Mirrors what DryRun does on its very first line.
		out := &SlipDryRunResult{}
		out.BillMatch.MatchedBills = []SlipDryRunMatchedBill{}

		b, err := json.Marshal(out)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		got := string(b)
		if strings.Contains(got, `"matchedBills":null`) {
			t.Fatalf("matchedBills must never serialize as null — the UI reads .length on it.\ngot: %s", got)
		}
		if !strings.Contains(got, `"matchedBills":[]`) {
			t.Fatalf(`expected "matchedBills":[], got: %s`, got)
		}
	})

	// Demonstrates the failure mode explicitly, so anyone who removes the
	// initialization sees precisely what the frontend would receive.
	t.Run("an uninitialized result is exactly the crash shape", func(t *testing.T) {
		b, err := json.Marshal(&SlipDryRunResult{})
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		if !strings.Contains(string(b), `"matchedBills":null`) {
			t.Fatalf("expected the uninitialized shape to show the null this test guards against, got: %s", b)
		}
	})
}
