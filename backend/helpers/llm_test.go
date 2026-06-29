package helpers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const okBody = `{"choices":[{"message":{"role":"assistant","content":"hi"}}]}`

// A 429 (then a 200) must be retried SILENTLY — the caller gets the real reply,
// never an error, proving the tenant never sees the rate-limit blip.
func TestComplete_RetriesOn429ThenSucceeds(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) == 1 {
			w.Header().Set("Retry-After", "0") // retry immediately
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"rate limited"}}`))
			return
		}
		_, _ = w.Write([]byte(okBody))
	}))
	defer srv.Close()

	c := NewLLMClient("key", srv.URL, "model")
	reply, _, err := c.RunAgent(context.Background(), "sys", nil, "hello", nil, nil, 1)
	if err != nil {
		t.Fatalf("expected silent recovery, got error: %v", err)
	}
	if reply != "hi" {
		t.Fatalf("reply = %q, want %q", reply, "hi")
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("expected 2 calls (1 retry), got %d", got)
	}
}

// Persistent 429s exhaust the 3 attempts and surface an error — that's what
// triggers the apology fallback upstream (acceptable last resort).
func TestComplete_GivesUpAfterMaxRetries(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate"}}`))
	}))
	defer srv.Close()

	c := NewLLMClient("key", srv.URL, "model")
	_, _, err := c.RunAgent(context.Background(), "sys", nil, "hello", nil, nil, 1)
	if err == nil {
		t.Fatal("expected error after retries exhausted")
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Fatalf("expected 3 attempts, got %d", got)
	}
}

// A plain 4xx (e.g. bad request) must NOT be retried — it won't fix itself.
func TestComplete_DoesNotRetry4xx(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"bad"}}`))
	}))
	defer srv.Close()

	c := NewLLMClient("key", srv.URL, "model")
	if _, _, err := c.RunAgent(context.Background(), "sys", nil, "hi", nil, nil, 1); err == nil {
		t.Fatal("expected error on 400")
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("400 should not retry; got %d calls", got)
	}
}

// The shared limiter lets a burst through up to `burst`, then paces the rest.
func TestTokenBucket_PacesAfterBurst(t *testing.T) {
	b := newTokenBucket(600, 2) // 10 tokens/sec, burst 2
	ctx := context.Background()

	start := time.Now()
	_ = b.wait(ctx)
	_ = b.wait(ctx)
	if d := time.Since(start); d > 30*time.Millisecond {
		t.Fatalf("burst of 2 should be ~instant, took %v", d)
	}
	// 3rd token must wait ~100ms (1 / 10-per-sec).
	_ = b.wait(ctx)
	if d := time.Since(start); d < 80*time.Millisecond {
		t.Fatalf("3rd call should be paced, only waited %v", d)
	}
}

// wait must bail out when the context is cancelled rather than block forever.
func TestTokenBucket_RespectsContext(t *testing.T) {
	b := newTokenBucket(60, 1) // 1/sec; 2nd call would wait ~1s
	_ = b.wait(context.Background())
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := b.wait(ctx); err == nil {
		t.Fatal("expected ctx deadline error while waiting for a token")
	}
}
