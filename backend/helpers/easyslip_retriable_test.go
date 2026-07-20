package helpers

import (
	"errors"
	"fmt"
	"testing"
)

// TestIsRetriable_Classification pins which EasySlip outcomes get another
// attempt. Getting this wrong costs REAL MONEY in both directions: a transient
// code classified as permanent drops a genuine payment on attempt one, and a
// permanent code classified as transient burns the API quota for an hour.
func TestIsRetriable_Classification(t *testing.T) {
	cases := []struct {
		name   string
		code   string
		status int
		want   bool
		why    string
	}{
		// ── Transient: the bank/EasySlip just isn't ready yet ──
		{"slip_not_found", "slip_not_found", 404, true, "bank hasn't published the transfer yet"},
		{"rate_limit", "rate_limit", 429, true, "back off and retry"},
		{"internal_server_error", "internal_server_error", 500, true, "their side broke"},
		{
			// THE PRODUCTION BUG (2026-07-20): a real tenant payment reached
			// EasySlip, came back slip_pending, and we treated it as permanent —
			// failed_final on attempt one, no retries at all.
			"slip_pending is transient", "slip_pending", 404, true,
			"EasySlip has the slip but the bank hasn't finished processing it",
		},

		// ── Permanent: retrying cannot help ──
		{"invalid_image", "invalid_image", 400, false, "the image is unreadable; time won't fix it"},
		{"invalid_payload", "invalid_payload", 400, false, "the QR payload is malformed"},
		{"unauthorized", "unauthorized", 401, false, "bad API key — retrying just repeats it"},

		// ── Unknown codes fall back to the HTTP status ──
		{"unknown 4xx is permanent", "some_new_code", 400, false, "client-side problem"},
		{"unknown 429 is transient", "some_new_code", 429, true, "throttled regardless of code"},
		{"unknown 500 is transient", "some_new_code", 500, true, "server-side, may recover"},
		{"unknown 503 is transient", "some_new_code", 503, true, "server-side, may recover"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := &EasySlipError{Code: tc.code, HTTPStatus: tc.status}
			if got := IsRetriable(err); got != tc.want {
				t.Fatalf("IsRetriable(code=%q status=%d) = %v, want %v — %s",
					tc.code, tc.status, got, tc.want, tc.why)
			}
		})
	}
}

// Non-EasySlip errors (network, DNS, timeouts) stay transient, and nil is never
// retriable — the fallback tiebreak calls IsRetriable on a possibly-nil error.
func TestIsRetriable_NonEasySlipErrors(t *testing.T) {
	if IsRetriable(nil) {
		t.Fatal("nil must not be retriable — verifyWithFallback's tiebreak passes a possibly-nil qrErr")
	}
	if !IsRetriable(errors.New("dial tcp: i/o timeout")) {
		t.Fatal("network errors must stay retriable")
	}
	// Wrapped EasySlip errors must still classify correctly (errors.As).
	wrapped := fmt.Errorf("verify slip: %w", &EasySlipError{Code: "slip_pending", HTTPStatus: 404})
	if !IsRetriable(wrapped) {
		t.Fatal("a wrapped slip_pending must still be retriable")
	}
}
