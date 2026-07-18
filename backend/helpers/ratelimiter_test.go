package helpers

import (
	"sync"
	"testing"
	"time"
)

func TestKeyedLimiterAllows(t *testing.T) {
	l := NewKeyedLimiter(3, time.Minute)
	key := "1.2.3.4"
	for i := 0; i < 3; i++ {
		if !l.Allow(key) {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}
	if l.Allow(key) {
		t.Fatal("4th request in the window must be blocked")
	}
	// A different key has its own budget.
	if !l.Allow("5.6.7.8") {
		t.Fatal("a different key must not be affected")
	}
}

func TestKeyedLimiterWindowResets(t *testing.T) {
	l := NewKeyedLimiter(1, 20*time.Millisecond)
	if !l.Allow("k") {
		t.Fatal("first allowed")
	}
	if l.Allow("k") {
		t.Fatal("second blocked within window")
	}
	time.Sleep(30 * time.Millisecond)
	if !l.Allow("k") {
		t.Fatal("must allow again after the window elapses")
	}
}

func TestKeyedLimiterDisabled(t *testing.T) {
	var nilLimiter *KeyedLimiter
	if !nilLimiter.Allow("k") {
		t.Fatal("nil limiter must allow (disabled)")
	}
	zero := NewKeyedLimiter(0, time.Minute)
	for i := 0; i < 100; i++ {
		if !zero.Allow("k") {
			t.Fatal("max<=0 must allow everything (disabled)")
		}
	}
}

func TestKeyedLimiterConcurrent(t *testing.T) {
	l := NewKeyedLimiter(50, time.Minute)
	var wg sync.WaitGroup
	var mu sync.Mutex
	allowed := 0
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if l.Allow("same") {
				mu.Lock()
				allowed++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if allowed != 50 {
		t.Fatalf("exactly 50 of 200 concurrent requests should pass, got %d", allowed)
	}
}
