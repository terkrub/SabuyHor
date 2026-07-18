package helpers

import (
	"sync"
	"time"
)

// KeyedLimiter is a thread-safe fixed-window rate limiter: it allows at most
// `max` events per `window` for each key. Used to cap OTP sends per client IP and
// globally, so a flood can't burn the SMS budget. A max <= 0 disables it (always
// allows). Stale keys are lazily garbage-collected so memory stays bounded.
type KeyedLimiter struct {
	mu      sync.Mutex
	max     int
	window  time.Duration
	entries map[string]*limiterWindow
	lastGC  time.Time
}

type limiterWindow struct {
	count   int
	resetAt time.Time
}

func NewKeyedLimiter(max int, window time.Duration) *KeyedLimiter {
	return &KeyedLimiter{
		max:     max,
		window:  window,
		entries: make(map[string]*limiterWindow),
		lastGC:  time.Now(),
	}
}

// Allow consumes one slot for key and reports whether it was permitted. When the
// key's window has elapsed it resets. Concurrency-safe.
func (l *KeyedLimiter) Allow(key string) bool {
	if l == nil || l.max <= 0 {
		return true // disabled
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	l.gcLocked(now)

	e := l.entries[key]
	if e == nil || now.After(e.resetAt) {
		l.entries[key] = &limiterWindow{count: 1, resetAt: now.Add(l.window)}
		return true
	}
	if e.count >= l.max {
		return false
	}
	e.count++
	return true
}

// gcLocked drops expired windows at most once per window (caller holds the lock).
func (l *KeyedLimiter) gcLocked(now time.Time) {
	if now.Sub(l.lastGC) < l.window {
		return
	}
	l.lastGC = now
	for k, e := range l.entries {
		if now.After(e.resetAt) {
			delete(l.entries, k)
		}
	}
}
