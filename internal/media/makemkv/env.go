package makemkv

import "strings"

var sensitiveEnvVars = map[string]struct{}{
	"APP_PASSWORD":    {},
	"MAKEMKV_PAID_KEY": {},
}

// SanitizeProcessEnv copies environ while stripping sensitive application
// credentials and applying any explicit KEY=VALUE overrides.
func SanitizeProcessEnv(environ []string, overrides ...string) []string {
	overrideKeys := make(map[string]struct{}, len(overrides))
	validOverrides := make([]string, 0, len(overrides))
	for _, entry := range overrides {
		key, _, ok := strings.Cut(entry, "=")
		if !ok || strings.TrimSpace(key) == "" {
			continue
		}
		overrideKeys[strings.ToUpper(key)] = struct{}{}
		validOverrides = append(validOverrides, entry)
	}

	out := make([]string, 0, len(environ)+len(validOverrides))
	for _, entry := range environ {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		upperKey := strings.ToUpper(key)
		if _, sensitive := sensitiveEnvVars[upperKey]; sensitive {
			continue
		}
		if _, overridden := overrideKeys[upperKey]; overridden {
			continue
		}
		out = append(out, entry)
	}
	return append(out, validOverrides...)
}
