package makemkv

import "strings"

func NormalizeAudioCodecLabel(parts ...string) string {
	cleaned := compactAudioCodecParts(parts...)
	if len(cleaned) == 0 {
		return ""
	}

	combined := strings.ToUpper(strings.Join(cleaned, " / "))
	codec := ""
	for _, part := range cleaned {
		if detected := detectAudioCodecBase(part); detected != "" {
			codec = detected
			break
		}
	}
	if strings.Contains(combined, "DTS:X") || strings.Contains(combined, "DTS-X") || strings.Contains(combined, "DTSX") {
		codec = "DTS-HD.MA"
	}
	if codec == "" {
		return ""
	}

	resolved := make([]string, 0, 3)
	resolved = append(resolved, codec)
	if (codec == "TrueHD" || codec == "DDP") && strings.Contains(combined, "ATMOS") {
		resolved = append(resolved, "Atmos")
	}
	for _, part := range cleaned {
		if channels := extractChannelLayout(strings.ToUpper(part)); channels != "" {
			resolved = append(resolved, channels)
			break
		}
	}
	return strings.Join(resolved, ".")
}

func detectAudioCodecBase(value string) string {
	normalized := normalizeAudioCodecShortname(value)
	switch normalized {
	case "DD", "AC3", "DOLBYDIGITAL":
		return "DD"
	case "DDPLUS", "EAC3", "DDP", "DDPLUSATMOS", "DDPATMOS", "EAC3ATMOS", "DOLBYDIGITALPLUS":
		return "DDP"
	case "TRUEHD", "TRUEHDATMOS":
		return "TrueHD"
	case "DTSHDMA", "DTSX", "DTSXMA", "DTSHDMADTSX", "DTSHDX":
		return "DTS-HD.MA"
	case "DTSHD", "DTSHDHRA", "DTSHDHIGHRESOLUTIONAUDIO":
		return "DTS-HD"
	case "DTS":
		return "DTS"
	case "AAC":
		return "AAC"
	case "FLAC":
		return "FLAC"
	case "LPCM":
		return "LPCM"
	default:
		return ""
	}
}

func normalizeAudioCodecShortname(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	replacer := strings.NewReplacer(" ", "", "-", "", "_", "", ".", "", "/", "", ":", "", "(", "", ")", "")
	return replacer.Replace(value)
}

func compactAudioCodecParts(parts ...string) []string {
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func extractChannelLayout(value string) string {
	for _, candidate := range []string{"7.1", "6.1", "5.1", "2.1", "2.0", "1.0"} {
		if strings.Contains(value, candidate) {
			return candidate
		}
	}
	switch {
	case strings.Contains(value, "STEREO"):
		return "2.0"
	case strings.Contains(value, "MONO"):
		return "1.0"
	default:
		return ""
	}
}
