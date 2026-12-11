package config

import (
	"net/netip"
	"os"
	"testing"
	"time"
)

func TestLoadRejectsEmptyPassword(t *testing.T) {
	t.Setenv("APP_PASSWORD", "")
	_, err := Load()
	if err == nil {
		t.Fatal("expected empty APP_PASSWORD to fail")
	}
}

func TestLoadDefaultsSessionCookieSecureToFalse(t *testing.T) {
	t.Setenv("APP_PASSWORD", "secret")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if cfg.SessionCookieSecure {
		t.Fatal("expected secure session cookies to be disabled by default for HTTP compatibility")
	}
}

func TestLoadAllowsEnablingSecureCookieForHTTPS(t *testing.T) {
	t.Setenv("APP_PASSWORD", "secret")
	t.Setenv("SESSION_COOKIE_SECURE", "1")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if !cfg.SessionCookieSecure {
		t.Fatal("expected SESSION_COOKIE_SECURE=1 to enable the secure cookie flag")
	}
}

func TestLoadParsesMakeMKVExpireDate(t *testing.T) {
	t.Setenv("APP_PASSWORD", "secret")
	t.Setenv("MAKEMKV_EXPIRE_DATE", "2026-04-11")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if cfg.MakeMKVExpireDate == nil {
		t.Fatal("expected valid MAKEMKV_EXPIRE_DATE to be parsed")
	}
	if got := cfg.MakeMKVExpireDate.Format("2006-01-02"); got != "2026-04-11" {
		t.Fatalf("expected parsed expire date 2026-04-11, got %s", got)
	}
}

func TestLoadIgnoresInvalidMakeMKVExpireDate(t *testing.T) {
	t.Setenv("APP_PASSWORD", "secret")
	t.Setenv("MAKEMKV_EXPIRE_DATE", "2026/04/11")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if cfg.MakeMKVExpireDate != nil {
		t.Fatalf("expected invalid MAKEMKV_EXPIRE_DATE to be ignored, got %s", cfg.MakeMKVExpireDate.Format(time.RFC3339))
	}
}

func TestLoadDefaultsMakeMKVPaidKeyToEmpty(t *testing.T) {
	t.Setenv("APP_PASSWORD", "secret")
	t.Setenv("MAKEMKV_PAID_KEY", "")
	if err := os.Unsetenv("MAKEMKV_PAID_KEY"); err != nil {
		t.Fatalf("Unsetenv returned error: %v", err)
	}
	t.Setenv("MAKEMKV_EXPIRE_DATE", "2026-04-11")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if cfg.MakeMKVPaidKey != "" {
		t.Fatalf("expected empty MakeMKVPaidKey by default, got %q", cfg.MakeMKVPaidKey)
	}
	if cfg.HasMakeMKVPaidKey() {
		t.Fatal("expected HasMakeMKVPaidKey to be false when MAKEMKV_PAID_KEY is unset")
	}
	effective := cfg.EffectiveMakeMKVExpireDate()
	if effective == nil {
		t.Fatal("expected EffectiveMakeMKVExpireDate to return parsed expire date when paid key is unset")
	}
	if got := effective.Format("2006-01-02"); got != "2026-04-11" {
		t.Fatalf("expected effective expire date 2026-04-11, got %s", got)
	}
}

func TestLoadTrimsMakeMKVPaidKeyAndDisablesEffectiveExpireDate(t *testing.T) {
	t.Setenv("APP_PASSWORD", "secret")
	t.Setenv("MAKEMKV_PAID_KEY", "  M-paid-key  ")
	t.Setenv("MAKEMKV_EXPIRE_DATE", "2026-04-11")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if cfg.MakeMKVPaidKey != "M-paid-key" {
		t.Fatalf("expected trimmed MakeMKVPaidKey M-paid-key, got %q", cfg.MakeMKVPaidKey)
	}
	if !cfg.HasMakeMKVPaidKey() {
		t.Fatal("expected HasMakeMKVPaidKey to be true when MAKEMKV_PAID_KEY is set")
	}
	if cfg.MakeMKVExpireDate == nil {
		t.Fatal("expected MakeMKVExpireDate to remain parsed in config")
	}
	if effective := cfg.EffectiveMakeMKVExpireDate(); effective != nil {
		t.Fatalf("expected EffectiveMakeMKVExpireDate to be nil when paid key is set, got %s", effective.Format(time.RFC3339))
	}
}

func TestLoadTreatsWhitespaceOnlyMakeMKVPaidKeyAsUnset(t *testing.T) {
	t.Setenv("APP_PASSWORD", "secret")
	t.Setenv("MAKEMKV_PAID_KEY", "   ")
	t.Setenv("MAKEMKV_EXPIRE_DATE", "2026-04-11")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if cfg.MakeMKVPaidKey != "" {
		t.Fatalf("expected whitespace-only MAKEMKV_PAID_KEY to normalize to empty string, got %q", cfg.MakeMKVPaidKey)
	}
	if cfg.HasMakeMKVPaidKey() {
		t.Fatal("expected HasMakeMKVPaidKey to be false for whitespace-only MAKEMKV_PAID_KEY")
	}
	effective := cfg.EffectiveMakeMKVExpireDate()
	if effective == nil || effective.Format("2006-01-02") != "2026-04-11" {
		t.Fatalf("expected EffectiveMakeMKVExpireDate to remain 2026-04-11, got %v", effective)
	}
}

func TestLoadTrustedProxies(t *testing.T) {
	t.Run("defaults to empty when unset", func(t *testing.T) {
		t.Setenv("APP_PASSWORD", "secret")
		t.Setenv("TRUSTED_PROXIES", "")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load returned error: %v", err)
		}
		if len(cfg.TrustedProxies) != 0 {
			t.Fatalf("expected empty TrustedProxies by default, got %v", cfg.TrustedProxies)
		}
	})

	t.Run("parses mixed IPs and CIDRs with whitespace and IPv4-mapped IPv6", func(t *testing.T) {
		t.Setenv("APP_PASSWORD", "secret")
		t.Setenv("TRUSTED_PROXIES", " 127.0.0.1 , ::1 , 172.16.0.0/12 , ::ffff:10.0.0.5 , fd00::/8 , ")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load returned error: %v", err)
		}
		want := []netip.Prefix{
			netip.MustParsePrefix("127.0.0.1/32"),
			netip.MustParsePrefix("::1/128"),
			netip.MustParsePrefix("172.16.0.0/12"),
			netip.MustParsePrefix("10.0.0.5/32"),
			netip.MustParsePrefix("fd00::/8"),
		}
		if len(cfg.TrustedProxies) != len(want) {
			t.Fatalf("expected %d prefixes, got %d (%v)", len(want), len(cfg.TrustedProxies), cfg.TrustedProxies)
		}
		for i := range want {
			if cfg.TrustedProxies[i] != want[i] {
				t.Fatalf("prefix[%d] = %v, want %v", i, cfg.TrustedProxies[i], want[i])
			}
		}
	})

	t.Run("rejects invalid IP or CIDR entry", func(t *testing.T) {
		for _, bad := range []string{"not-an-ip", "172.16.0.0/99", "127.0.0.1,bad-cidr/8"} {
			t.Setenv("APP_PASSWORD", "secret")
			t.Setenv("TRUSTED_PROXIES", bad)

			if _, err := Load(); err == nil {
				t.Fatalf("expected TRUSTED_PROXIES=%q to fail Load", bad)
			}
		}
	})
}
