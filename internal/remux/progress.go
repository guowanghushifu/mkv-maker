package remux

import (
	"strings"
)

func FormatCommandPreview(binary string, args []string) string {
	trimmedBinary := strings.TrimSpace(binary)
	if trimmedBinary == "" {
		trimmedBinary = "makemkvcon"
	}

	lines := make([]string, 1, len(args)+1)
	lines[0] = trimmedBinary
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if strings.HasPrefix(arg, "--") && i+1 < len(args) {
			next := args[i+1]
			if next != "" && next != "+" && !strings.HasPrefix(next, "--") {
				lines = append(lines, "  "+arg+" "+next)
				i++
				continue
			}
		}
		lines = append(lines, "  "+arg)
	}
	return strings.Join(lines, "\n")
}

// ScaleDirectProgress converts a direct progress ratio (current/total) into a
// clamped percentage in [0, 100].
func ScaleDirectProgress(current, total int) int {
	if total <= 0 || current <= 0 {
		return 0
	}
	if current >= total {
		return 100
	}
	percent := int((int64(current) * 100) / int64(total))
	if percent < 0 {
		return 0
	}
	if percent > 100 {
		return 100
	}
	return percent
}
