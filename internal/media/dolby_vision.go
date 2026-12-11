package media

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	dvFourCCPattern = regexp.MustCompile(`(?i)\b(?:dvhe|dvh1|dvav|dva1)\.(\d{2})(?:\.\d{2})?\b`)
	dvTextPattern   = regexp.MustCompile(`(?i)(?:dolby\s+vision|\bdv\b)[^/]*?\b(?:profile\s*(\d{1,2})(?:\.(\d+))?|p([4-9]|10)(?:\.(\d+))?)\b`)
	dvLayerPattern  = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(FEL|MEL)(?:$|[^a-z0-9])`)
)

// HasDolbyVisionSignal reports whether raw metadata contains an explicit Dolby Vision marker.
func HasDolbyVisionSignal(raw string) bool {
	lower := strings.ToLower(raw)
	return strings.Contains(lower, "dvhe.") ||
		strings.Contains(lower, "dvh1.") ||
		strings.Contains(lower, "dvav.") ||
		strings.Contains(lower, "dva1.") ||
		strings.Contains(lower, "dolby vision")
}

// ParseDolbyVisionProfile extracts a concise Dolby Vision profile and enhancement-layer label
// (such as "P7 FEL", "P7 MEL", "P7", "P8", or "P8.1") from MakeMKV or BDInfo video metadata.
func ParseDolbyVisionProfile(raw string) string {
	if !HasDolbyVisionSignal(raw) {
		return ""
	}

	layer := ""
	if match := dvLayerPattern.FindStringSubmatch(raw); len(match) == 2 {
		layer = strings.ToUpper(match[1])
	}

	profile := 0
	subProfile := ""
	if match := dvFourCCPattern.FindStringSubmatch(raw); len(match) == 2 {
		if n, err := strconv.Atoi(match[1]); err == nil && n > 0 {
			profile = n
		}
	} else if match := dvTextPattern.FindStringSubmatch(raw); len(match) == 5 {
		profileRaw := match[1]
		subRaw := match[2]
		if profileRaw == "" {
			profileRaw = match[3]
			subRaw = match[4]
		}
		if n, err := strconv.Atoi(profileRaw); err == nil && n > 0 {
			profile = n
			if profile == 8 && (subRaw == "1" || subRaw == "2" || subRaw == "4") {
				subProfile = subRaw
			}
		}
	}

	if profile == 0 && layer != "" {
		profile = 7
	}
	if profile == 0 {
		return ""
	}

	base := fmt.Sprintf("P%d", profile)
	if subProfile != "" {
		base += "." + subProfile
	}
	if layer != "" {
		return base + " " + layer
	}
	return base
}

// FormatVideoSourceAttributes formats normalized video attributes as
// "<codec> / <resolution> / <hdrType> (<dvProfile>)".
func FormatVideoSourceAttributes(codec, resolution, hdrType, dvProfile string) string {
	c := strings.TrimSpace(codec)
	r := strings.TrimSpace(resolution)
	hdr := strings.TrimSpace(hdrType)
	dv := strings.TrimSpace(dvProfile)

	hdrPart := hdr
	switch {
	case hdr != "" && dv != "":
		if !strings.Contains(hdr, "(") && !strings.Contains(strings.ToUpper(hdr), strings.ToUpper(dv)) {
			hdrPart = fmt.Sprintf("%s (%s)", hdr, dv)
		}
	case hdr == "" && dv != "":
		hdrPart = dv
	}

	parts := make([]string, 0, 3)
	for _, part := range []string{c, r, hdrPart} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, " / ")
}
