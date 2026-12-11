package handlers

import (
	"fmt"
	"testing"
	"time"
)

func TestLoginRateLimiterBackoffAndCooldown(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	limiter := NewLoginRateLimiter()
	limiter.now = func() time.Time { return now }

	for i := 0; i < 4; i++ {
		if block := limiter.RecordFailure("10.0.0.1"); block != 0 {
			t.Fatalf("failure %d should not trigger block, got %v", i+1, block)
		}
		if allowed, _ := limiter.Allow("10.0.0.1"); !allowed {
			t.Fatalf("failure %d should still allow subsequent attempts", i+1)
		}
	}

	// 5th failure triggers 1m block.
	if block := limiter.RecordFailure("10.0.0.1"); block != time.Minute {
		t.Fatalf("expected 1m initial block, got %v", block)
	}
	allowed, retryAfter := limiter.Allow("10.0.0.1")
	if allowed || retryAfter != time.Minute {
		t.Fatalf("expected blocked with 1m retryAfter, got allowed=%v retryAfter=%v", allowed, retryAfter)
	}

	// Advance past 1m cooldown; next 5 failures within window trigger 2m block.
	now = now.Add(61 * time.Second)
	if ok, _ := limiter.Allow("10.0.0.1"); !ok {
		t.Fatal("expected cooldown expiry to allow attempt")
	}
	for i := 0; i < 4; i++ {
		limiter.RecordFailure("10.0.0.1")
	}
	if block := limiter.RecordFailure("10.0.0.1"); block != 2*time.Minute {
		t.Fatalf("expected exponential backoff 2m block, got %v", block)
	}

	// RecordSuccess resets backoff state completely.
	limiter.RecordSuccess("10.0.0.1")
	if ok, _ := limiter.Allow("10.0.0.1"); !ok {
		t.Fatal("expected RecordSuccess to clear block")
	}
	if block := limiter.RecordFailure("10.0.0.1"); block != 0 {
		t.Fatalf("expected fresh counter after RecordSuccess, got block %v", block)
	}
}

func TestLoginRateLimiterBoundsTrackedIPs(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	limiter := NewLoginRateLimiter()
	limiter.now = func() time.Time { return now }

	for i := 0; i < maxTrackedLoginIPs+50; i++ {
		limiter.RecordFailure(fmt.Sprintf("10.0.%d.%d", i/256, i%256))
	}

	limiter.mu.Lock()
	count := len(limiter.entries)
	limiter.mu.Unlock()
	if count > maxTrackedLoginIPs {
		t.Fatalf("expected tracked IP count <= %d, got %d", maxTrackedLoginIPs, count)
	}
}
