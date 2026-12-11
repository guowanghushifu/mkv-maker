package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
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

func TestLoginRateLimiterClientIPWithTrustedProxies(t *testing.T) {
	trusted := []netip.Prefix{
		netip.MustParsePrefix("127.0.0.1/32"),
		netip.MustParsePrefix("::1/128"),
		netip.MustParsePrefix("172.16.0.0/12"),
	}

	t.Run("ignores X-Forwarded-For when no trusted proxies configured", func(t *testing.T) {
		limiter := NewLoginRateLimiter()
		req := httptest.NewRequest(http.MethodPost, "/api/login", nil)
		req.RemoteAddr = "172.17.0.1:4567"
		req.Header.Set("X-Forwarded-For", "203.0.113.9")

		if got := limiter.ClientIP(req); got != "172.17.0.1" {
			t.Fatalf("expected direct peer IP 172.17.0.1, got %q", got)
		}
	})

	t.Run("ignores X-Forwarded-For when direct peer is not trusted", func(t *testing.T) {
		limiter := NewLoginRateLimiter().WithTrustedProxies(trusted)
		req := httptest.NewRequest(http.MethodPost, "/api/login", nil)
		req.RemoteAddr = "198.51.100.2:4567"
		req.Header.Set("X-Forwarded-For", "203.0.113.9")

		if got := limiter.ClientIP(req); got != "198.51.100.2" {
			t.Fatalf("expected untrusted direct peer IP 198.51.100.2, got %q", got)
		}
	})

	t.Run("extracts rightmost untrusted IP and resists left-side spoofing", func(t *testing.T) {
		limiter := NewLoginRateLimiter().WithTrustedProxies(trusted)
		req := httptest.NewRequest(http.MethodPost, "/api/login", nil)
		req.RemoteAddr = "[::ffff:172.17.0.1]:54321"
		req.Header.Add("X-Forwarded-For", "1.1.1.1, 203.0.113.9")
		req.Header.Add("X-Forwarded-For", "127.0.0.1")

		if got := limiter.ClientIP(req); got != "203.0.113.9" {
			t.Fatalf("expected real client IP 203.0.113.9, got %q", got)
		}
	})

	t.Run("stops at malformed XFF token and falls back safely", func(t *testing.T) {
		limiter := NewLoginRateLimiter().WithTrustedProxies(trusted)

		reqWithSpoofedText := httptest.NewRequest(http.MethodPost, "/api/login", nil)
		reqWithSpoofedText.RemoteAddr = "127.0.0.1:1234"
		reqWithSpoofedText.Header.Set("X-Forwarded-For", "garbage, 172.18.0.5")
		if got := limiter.ClientIP(reqWithSpoofedText); got != "172.18.0.5" {
			t.Fatalf("expected fallback to last valid hop 172.18.0.5, got %q", got)
		}

		reqAllGarbage := httptest.NewRequest(http.MethodPost, "/api/login", nil)
		reqAllGarbage.RemoteAddr = "127.0.0.1:1234"
		reqAllGarbage.Header.Set("X-Forwarded-For", "not-an-ip")
		if got := limiter.ClientIP(reqAllGarbage); got != "127.0.0.1" {
			t.Fatalf("expected fallback to direct peer 127.0.0.1, got %q", got)
		}
	})
}
