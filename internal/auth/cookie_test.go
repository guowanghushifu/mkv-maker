package auth

import (
	"testing"
	"time"
)

func TestCookieAuthIssueAndValidate(t *testing.T) {
	auth := NewCookieAuth("app-password", time.Hour)

	token, err := auth.Issue()
	if err != nil {
		t.Fatalf("Issue returned error: %v", err)
	}
	if token == "" {
		t.Fatal("expected non-empty token")
	}

	valid, err := auth.Valid(token)
	if err != nil {
		t.Fatalf("Valid returned error: %v", err)
	}
	if !valid {
		t.Fatal("expected issued token to validate")
	}
}

func TestCookieAuthRejectsTamperedToken(t *testing.T) {
	auth := NewCookieAuth("app-password", time.Hour)

	token, err := auth.Issue()
	if err != nil {
		t.Fatalf("Issue returned error: %v", err)
	}

	valid, err := auth.Valid(token + "x")
	if err != nil {
		t.Fatalf("Valid returned error: %v", err)
	}
	if valid {
		t.Fatal("expected tampered token to be rejected")
	}
}

func TestCookieAuthRejectsExpiredToken(t *testing.T) {
	auth := NewCookieAuth("app-password", 0)

	token, err := auth.Issue()
	if err != nil {
		t.Fatalf("Issue returned error: %v", err)
	}

	valid, err := auth.Valid(token)
	if err != nil {
		t.Fatalf("Valid returned error: %v", err)
	}
	if valid {
		t.Fatal("expected token to be expired")
	}
}

func TestCookieAuthExpiresAtBoundary(t *testing.T) {
	base := time.Unix(1_700_000_000, 0)
	auth := NewCookieAuth("app-password", time.Second)
	auth.clockNow = func() time.Time { return base }

	token, err := auth.Issue()
	if err != nil {
		t.Fatalf("Issue returned error: %v", err)
	}

	auth.clockNow = func() time.Time { return base.Add(999 * time.Millisecond) }
	valid, err := auth.Valid(token)
	if err != nil {
		t.Fatalf("Valid returned error before expiry: %v", err)
	}
	if !valid {
		t.Fatal("expected token to be valid before expiry boundary")
	}

	auth.clockNow = func() time.Time { return base.Add(time.Second) }
	valid, err = auth.Valid(token)
	if err != nil {
		t.Fatalf("Valid returned error at expiry boundary: %v", err)
	}
	if valid {
		t.Fatal("expected token to be invalid at expiry boundary")
	}
}

func TestCookieAuthRejectsTokenFromPreviousInstanceWithSamePassword(t *testing.T) {
	first := NewCookieAuth("app-password", time.Hour)
	token, err := first.Issue()
	if err != nil {
		t.Fatalf("Issue returned error: %v", err)
	}

	second := NewCookieAuth("app-password", time.Hour)
	valid, err := second.Valid(token)
	if err != nil {
		t.Fatalf("Valid returned error: %v", err)
	}
	if valid {
		t.Fatal("expected token from previous instance to be rejected")
	}
}

func TestCookieAuthWithClockUsesCustomNow(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	auth := NewCookieAuth("app-password", 30*time.Second).WithClock(func() time.Time { return now })

	token, err := auth.Issue()
	if err != nil {
		t.Fatalf("Issue returned error: %v", err)
	}

	now = now.Add(20 * time.Second)
	valid, err := auth.Valid(token)
	if err != nil || !valid {
		t.Fatalf("expected token to be valid before custom clock expiry, valid=%v err=%v", valid, err)
	}

	now = now.Add(15 * time.Second)
	valid, err = auth.Valid(token)
	if err != nil || valid {
		t.Fatalf("expected token to expire on custom clock, valid=%v err=%v", valid, err)
	}
}
