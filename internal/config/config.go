package config

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"time"
)

type Config struct {
	AppPassword         string
	InputDir            string
	OutputDir           string
	DataDir             string
	ListenAddr          string
	MakeMKVExpireDate   *time.Time
	MakeMKVPaidKey      string
	SessionMaxAge       int
	SessionCookieSecure bool
	TrustedProxies      []netip.Prefix
}

func Load() (Config, error) {
	trustedProxies, err := parseTrustedProxies(os.Getenv("TRUSTED_PROXIES"))
	if err != nil {
		return Config{}, fmt.Errorf("invalid TRUSTED_PROXIES: %w", err)
	}

	cfg := Config{
		AppPassword:         os.Getenv("APP_PASSWORD"),
		InputDir:            getenvDefault("BD_INPUT_DIR", "/bd_input"),
		OutputDir:           getenvDefault("REMUX_OUTPUT_DIR", "/remux"),
		DataDir:             getenvDefault("APP_DATA_DIR", "/app/data"),
		ListenAddr:          getenvDefault("LISTEN_ADDR", ":8080"),
		MakeMKVExpireDate:   getenvDate("MAKEMKV_EXPIRE_DATE"),
		MakeMKVPaidKey:      strings.TrimSpace(os.Getenv("MAKEMKV_PAID_KEY")),
		SessionMaxAge:       86400,
		SessionCookieSecure: getenvBoolDefault("SESSION_COOKIE_SECURE", false),
		TrustedProxies:      trustedProxies,
	}
	if cfg.AppPassword == "" {
		return Config{}, errors.New("APP_PASSWORD is required")
	}
	return cfg, nil
}

// HasMakeMKVPaidKey reports whether a non-empty MakeMKV paid key is configured.
func (c Config) HasMakeMKVPaidKey() bool {
	return strings.TrimSpace(c.MakeMKVPaidKey) != ""
}

// EffectiveMakeMKVExpireDate returns nil when a paid key is configured so
// callers skip expire-date checks and host clock adjustments.
func (c Config) EffectiveMakeMKVExpireDate() *time.Time {
	if c.HasMakeMKVPaidKey() {
		return nil
	}
	return c.MakeMKVExpireDate
}

func getenvDefault(key, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}

func getenvBoolDefault(key string, fallback bool) bool {
	value := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	switch value {
	case "", "default":
		return fallback
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func getenvDate(key string) *time.Time {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return nil
	}
	parsed, err := time.ParseInLocation("2006-01-02", value, time.Local)
	if err != nil {
		return nil
	}
	return &parsed
}

func parseTrustedProxies(raw string) ([]netip.Prefix, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}

	parts := strings.Split(raw, ",")
	prefixes := make([]netip.Prefix, 0, len(parts))
	for _, part := range parts {
		token := strings.TrimSpace(part)
		if token == "" {
			continue
		}
		if strings.Contains(token, "/") {
			prefix, err := netip.ParsePrefix(token)
			if err != nil {
				return nil, fmt.Errorf("invalid CIDR %q: %w", token, err)
			}
			if prefix.Addr().Is4In6() && prefix.Bits() >= 96 {
				prefix = netip.PrefixFrom(prefix.Addr().Unmap(), prefix.Bits()-96)
			}
			prefixes = append(prefixes, prefix.Masked())
			continue
		}

		addr, err := netip.ParseAddr(token)
		if err != nil {
			return nil, fmt.Errorf("invalid IP %q: %w", token, err)
		}
		unmapped := addr.Unmap()
		prefixes = append(prefixes, netip.PrefixFrom(unmapped, unmapped.BitLen()))
	}
	return prefixes, nil
}
