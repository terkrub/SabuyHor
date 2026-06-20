package controllers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The dev-only self-topup must be refused at the handler when disabled, so a
// deployed instance can't mint free credits via a direct API call. The gate is
// checked before anything else, so no auth context / repos are needed here.
func TestTopupGate(t *testing.T) {
	t.Run("disabled → 403", func(t *testing.T) {
		c := &CreditsController{AllowSelfTopup: false}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/credits/topup",
			strings.NewReader(`{"amount":9999}`))
		c.Topup(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 when self-topup disabled, got %d (%s)", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "topup_disabled") {
			t.Errorf("expected topup_disabled code, got %s", rec.Body.String())
		}
	})

	// When enabled, the gate lets the request through to auth — with no token it
	// must fail at 401 (NOT 403), proving the gate isn't what's blocking.
	t.Run("enabled → passes gate (401 unauthenticated)", func(t *testing.T) {
		c := &CreditsController{AllowSelfTopup: true}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/credits/topup",
			strings.NewReader(`{"amount":1}`))
		c.Topup(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 (past the gate, no auth) when enabled, got %d (%s)", rec.Code, rec.Body.String())
		}
	})
}
