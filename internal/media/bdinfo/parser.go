package bdinfo

import (
	"bufio"
	"errors"
	"regexp"
	"strings"
	"unicode"

	"github.com/guowanghushifu/mkv-maker/internal/media"
)

var ErrNoRecognizedFields = errors.New("no recognized bdinfo fields")
var ErrMissingPlaylist = errors.New("missing playlist name")

type Parsed struct {
	PlaylistName   string   `json:"playlistName"`
	DiscTitle      string   `json:"discTitle,omitempty"`
	Duration       string   `json:"duration,omitempty"`
	AudioLabels    []string `json:"audioLabels"`
	AudioLanguages []string `json:"-"`
	AudioCodecs    []string `json:"-"`
	AudioChannels  []string `json:"-"`
	SubtitleLabels []string `json:"subtitleLabels"`
	SubtitleLanguages []string `json:"-"`
	RawText        string   `json:"rawText"`
	Video          Video    `json:"-"`
	DVMergeEnabled bool     `json:"-"`
}

type Video struct {
	Name       string `json:"name"`
	Codec      string `json:"codec"`
	Resolution string `json:"resolution"`
	HDRType    string `json:"hdrType,omitempty"`
	DVProfile  string `json:"dvProfile,omitempty"`
}

type section int

const (
	sectionUnknown section = iota
	sectionPlaylistReport
	sectionVideo
	sectionAudio
	sectionSubtitles
	sectionIgnored
)

type audioRow struct {
	Codec       string
	Language    string
	Description string
	Annotation  string
	Hidden      bool
}

type subtitleRow struct {
	Language    string
	Description string
	Hidden      bool
}

type videoRow struct {
	Codec       string
	Description string
	Hidden      bool
}

var (
	multiSpacePattern    = regexp.MustCompile(`\s{2,}`)
	playlistPattern      = regexp.MustCompile(`(?i)\b(\d{5}\.MPLS)\b`)
	resolutionPattern    = regexp.MustCompile(`(?i)\b(\d{3,4}[pi])\b`)
	bitrateUnitPattern   = regexp.MustCompile(`(?i)\b\d+(?:,\d{3})*(?:\.\d+)?\s*[km]?bps\b`)
	timestampRowPattern  = regexp.MustCompile(`^(?:\d+\.\s+)?\d+:\d{2}:\d{2}(?:[.,]\d+)?\b`)
	techLeadingUnitRe    = regexp.MustCompile(`(?i)^(?:(?:\d+(?:,\d{3})*(?:\.\d+)?\s*(?:kbps|mbps|khz|-bit)|dn\s*[+-]?\d+(?:\.\d+)?\s*db)\s*)+`)
	audioPureTechTokenRe = regexp.MustCompile(
		`(?i)^(?:` +
			`\d+(?:,\d{3})*(?:\.\d+)?\s*(?:kbps|mbps|bps|khz|-bit)` +
			`|dn\s*[+-]?\d+(?:\.\d+)?\s*db` +
			`|\d+\.\d+(?:\+\d+\s*objects?)?(?:-ex)?` +
			`|(?:mono|stereo)` +
			`)$`,
	)
	subtitleLeadingBitrateRe     = regexp.MustCompile(`(?i)^\d+(?:,\d{3})*(?:\.\d+)?\s*[km]?bps\b`)
	subtitleLeadingDimRe         = regexp.MustCompile(`(?i)^(?:0\s*[x×]\s*0|\d{3,4}\s*[x×]\s*\d{3,4})\b`)
	subtitleLeadingResSlashRe    = regexp.MustCompile(`(?i)^\d{3,4}[pi]\s*(?:/|$)`)
	subtitleLeadingFPSRe         = regexp.MustCompile(`(?i)^\d+(?:\.\d+)?\s*fps\b`)
	subtitleLeadingCaptionsRe    = regexp.MustCompile(`(?i)^(?:\d+(?:,\d{3})*|no)\s+captions?\b`)
	subtitleLeadingForcedCountRe = regexp.MustCompile(`(?i)^(?:\d+(?:,\d{3})*|no)\s+forced(?:\s+captions?)?\b`)
	subtitleLeadingForcedParenRe = regexp.MustCompile(`(?i)^[(（]\s*(?:(?:\d+(?:,\d{3})*|no)\s+forced(?:\s+captions?)?|(?:\d+(?:,\d{3})*|no)\s+captions?)\s*[)）]`)
	colorSpacePrefixPattern      = regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9])(?:bt|rec)[.\s_-]?$`)
	releaseMetadataPattern       = regexp.MustCompile(
		`(?i)(?:^|[^A-Za-z0-9])(` +
			`2160p|1080[pi]|720p|576[pi]|480[pi]|4k|` +
			`uhd|blu-?ray|bd-?remux|remux|bdmv|bdiso|bdrip|brrip|bd(?:25|50|66|100)|uhd(?:25|50|66|100)|web-?dl|webrip|hdtv|dvdrip|dvdremux|` +
			`hevc|avc|vc-?1|[xh]\.?26[45]|mpeg-?[24]|av1|bt\.?2020|rec\.?2020|` +
			`hdr10(?:\+|plus)?|hdr|hlg|dovi|dolby[\s._-]+vision|dv|` +
			`atmos|truehd(?:\.?[0-9]\.[0-9])?|dts-?hd(?:\.?ma)?|dts[:.-]?x|dts(?:\.?[0-9]\.[0-9])?|lpcm|flac|ddp(?:\.?[0-9]\.[0-9])?|dd\+(?:\.?[0-9]\.[0-9])?|dd\.?[0-9]\.[0-9]|e-?ac-?3|ac-?3|aac(?:\.?[0-9]\.[0-9])?` +
			`)(?:$|[^A-Za-z0-9])|(-[A-Za-z0-9_]+@[A-Za-z0-9._-]+)(?:$|[^A-Za-z0-9])`,
	)
)

func Parse(rawText string) (Parsed, error) {
	normalizedText := normalizeBDInfoText(rawText)
	parsed := Parsed{
		RawText:           rawText,
		AudioLabels:       []string{},
		AudioLanguages:    []string{},
		AudioCodecs:       []string{},
		AudioChannels:     []string{},
		SubtitleLabels:    []string{},
		SubtitleLanguages: []string{},
		Video: Video{
			Name: "Main Video",
		},
	}

	foundField := false
	currentSection := sectionUnknown
	audioRows := make([]audioRow, 0, 8)
	subtitleRows := make([]subtitleRow, 0, 8)
	videoRows := make([]videoRow, 0, 2)
	scanner := bufio.NewScanner(strings.NewReader(normalizedText))

scanLoop:
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		if val, ok := trimPrefixFold(line, "DISC TITLE:"); ok {
			parsed.DiscTitle = ExtractMovieTitle(val)
			foundField = true
			continue
		}
		if _, ok := trimPrefixFold(line, "DISC INFO"); ok {
			currentSection = sectionIgnored
			foundField = true
			continue
		}
		if _, ok := trimPrefixFold(line, "PLAYLIST REPORT"); ok {
			currentSection = sectionPlaylistReport
			foundField = true
			continue
		}
		if val, ok := trimPrefixFold(line, "PLAYLIST:"); ok {
			parsed.PlaylistName = extractPlaylistName(val)
			foundField = true
			continue
		}
		if _, ok := trimPrefixFold(line, "QUICK SUMMARY:"); ok {
			if parsed.PlaylistName != "" || len(videoRows) > 0 || len(audioRows) > 0 || len(subtitleRows) > 0 {
				break scanLoop
			}
			currentSection = sectionUnknown
			foundField = true
			continue
		}
		if val, ok := trimPrefixFold(line, "VIDEO:"); ok {
			if val != "" {
				videoRows = append(videoRows, videoRow{
					Codec:       "Video",
					Description: val,
				})
				foundField = true
				continue
			}
			currentSection = sectionVideo
			foundField = true
			continue
		}
		if val, ok := trimPrefixFold(line, "AUDIO:"); ok {
			if val != "" {
				audioRows = append(audioRows, parseInlineTrackRow(val))
				foundField = true
				continue
			}
			currentSection = sectionAudio
			foundField = true
			continue
		}
		if _, ok := trimPrefixFold(line, "SUBTITLES:"); ok {
			currentSection = sectionSubtitles
			foundField = true
			continue
		}
		if val, ok := trimPrefixFold(line, "SUBTITLE:"); ok {
			if val != "" {
				subtitleRows = append(subtitleRows, parseInlineSubtitleRow(val))
				foundField = true
				continue
			}
			currentSection = sectionSubtitles
			foundField = true
			continue
		}
		if _, ok := trimPrefixFold(line, "FILES:"); ok {
			currentSection = sectionIgnored
			foundField = true
			continue
		}
		if _, ok := trimPrefixFold(line, "CHAPTERS:"); ok {
			currentSection = sectionIgnored
			foundField = true
			continue
		}
		if _, ok := trimPrefixFold(line, "STREAM DIAGNOSTICS:"); ok {
			currentSection = sectionIgnored
			foundField = true
			continue
		}
		if _, ok := trimPrefixFold(line, "NOTES:"); ok {
			currentSection = sectionIgnored
			continue
		}

		switch currentSection {
		case sectionPlaylistReport:
			if val, ok := trimPrefixFold(line, "NAME:"); ok {
				parsed.PlaylistName = extractPlaylistName(val)
				foundField = true
				continue
			}
			if val, ok := trimPrefixFold(line, "LENGTH:"); ok {
				parsed.Duration = val
				foundField = true
				continue
			}
		case sectionVideo:
			if row, ok := parseVideoTableRow(line); ok {
				videoRows = append(videoRows, row)
				foundField = true
			}
		case sectionAudio:
			if row, ok := parseAudioTableRow(line); ok {
				audioRows = append(audioRows, row)
				foundField = true
			}
		case sectionSubtitles:
			if row, ok := parseSubtitleTableRow(line); ok {
				subtitleRows = append(subtitleRows, row)
				foundField = true
			}
		case sectionIgnored:
			continue
		}
	}

	if err := scanner.Err(); err != nil {
		return Parsed{}, err
	}
	if !foundField {
		return Parsed{}, ErrNoRecognizedFields
	}
	if parsed.PlaylistName == "" {
		if match := playlistPattern.FindStringSubmatch(normalizedText); len(match) == 2 {
			parsed.PlaylistName = strings.ToUpper(match[1])
		}
	}
	if parsed.PlaylistName == "" {
		return Parsed{}, ErrMissingPlaylist
	}

	for _, row := range audioRows {
		if row.Hidden {
			continue
		}
		parsed.AudioLabels = append(parsed.AudioLabels, buildAudioLabel(row))
		parsed.AudioLanguages = append(parsed.AudioLanguages, row.Language)
		parsed.AudioCodecs = append(parsed.AudioCodecs, extractBDInfoAudioCodec(row))
		parsed.AudioChannels = append(parsed.AudioChannels, extractBDInfoAudioChannels(row))
	}
	for _, row := range subtitleRows {
		if row.Hidden {
			continue
		}
		parsed.SubtitleLabels = append(parsed.SubtitleLabels, buildSubtitleLabel(row))
		parsed.SubtitleLanguages = append(parsed.SubtitleLanguages, row.Language)
	}
	if len(videoRows) > 0 {
		parsed.Video, parsed.DVMergeEnabled = buildVideo(videoRows)
	} else {
		parsed.Video.HDRType = inferHDRType(normalizedText, false)
		parsed.DVMergeEnabled = strings.Contains(strings.ToUpper(normalizedText), "DOLBY VISION")
	}

	return parsed, nil
}

func trimPrefixFold(line, prefix string) (string, bool) {
	if len(line) < len(prefix) || !strings.EqualFold(line[:len(prefix)], prefix) {
		return "", false
	}
	return strings.TrimSpace(line[len(prefix):]), true
}

func extractPlaylistName(value string) string {
	trimmed := strings.TrimSpace(value)
	if match := playlistPattern.FindStringSubmatch(trimmed); len(match) == 2 {
		return strings.ToUpper(match[1])
	}
	return trimmed
}

func normalizeBDInfoText(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))

	for _, r := range raw {
		switch {
		case isZeroWidthRune(r):
			continue
		case r == '：':
			b.WriteByte(':')
		case r == '\n' || r == '\r':
			b.WriteRune(r)
		case unicode.IsSpace(r):
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}

	return b.String()
}

func isZeroWidthRune(r rune) bool {
	switch r {
	case '\u200b', '\u200c', '\u200d', '\ufeff':
		return true
	default:
		return false
	}
}

func parseVideoTableRow(line string) (videoRow, bool) {
	if shouldIgnoreTableLine(line) {
		return videoRow{}, false
	}
	normalized := strings.TrimSpace(line)
	hidden := strings.HasPrefix(normalized, "*")
	if hidden {
		normalized = strings.TrimSpace(strings.TrimPrefix(normalized, "*"))
	}
	columns := splitColumns(normalized)
	if len(columns) == 0 {
		return videoRow{}, false
	}
	upperColumns := strings.ToUpper(strings.Join(columns, " "))
	if strings.Contains(upperColumns, "CODEC") && strings.Contains(upperColumns, "DESCRIPTION") {
		return videoRow{}, false
	}

	row := videoRow{
		Codec:  columns[0],
		Hidden: hidden,
	}
	if len(columns) > 1 {
		row.Description = columns[len(columns)-1]
	}
	return row, true
}

func parseAudioTableRow(line string) (audioRow, bool) {
	if shouldIgnoreTableLine(line) {
		return audioRow{}, false
	}
	normalized := strings.TrimSpace(line)
	hidden := strings.HasPrefix(normalized, "*")
	if hidden {
		normalized = strings.TrimSpace(strings.TrimPrefix(normalized, "*"))
	}
	columns := splitColumns(normalized)
	if len(columns) < 2 {
		return audioRow{}, false
	}
	if looksLikeAudioHeader(columns) {
		return audioRow{}, false
	}

	row := audioRow{
		Codec:    columns[0],
		Language: columns[1],
		Hidden:   hidden,
	}
	if len(columns) >= 5 {
		row.Description = strings.TrimSpace(strings.Join(columns[3:], " "))
		start := len(columns)
		for i := len(columns) - 1; i >= 4; i-- {
			col := strings.TrimSpace(columns[i])
			if containsBitrateUnit(col) || looksLikeTechnicalAudioSpec(col) {
				break
			}
			start = i
		}
		if start < len(columns) {
			candidate := strings.TrimSpace(strings.Join(columns[start:], " "))
			if !containsBitrateUnit(candidate) && !looksLikeTechnicalAudioSpec(candidate) {
				row.Annotation = trimDescriptiveSegment(candidate)
			}
		}
	} else if len(columns) > 3 {
		row.Description = strings.TrimSpace(strings.Join(columns[3:], " "))
	} else if len(columns) > 2 {
		row.Description = columns[len(columns)-1]
	}
	return row, true
}

func parseSubtitleTableRow(line string) (subtitleRow, bool) {
	if shouldIgnoreTableLine(line) {
		return subtitleRow{}, false
	}
	normalized := strings.TrimSpace(line)
	if strings.HasPrefix(normalized, "[") || timestampRowPattern.MatchString(normalized) {
		return subtitleRow{}, false
	}
	hidden := strings.HasPrefix(normalized, "*")
	if hidden {
		normalized = strings.TrimSpace(strings.TrimPrefix(normalized, "*"))
	}
	columns := splitColumns(normalized)
	if len(columns) < 2 {
		return subtitleRow{}, false
	}
	if looksLikeSubtitleHeader(columns) {
		return subtitleRow{}, false
	}

	row := subtitleRow{Hidden: hidden}
	hasCodecCol := looksLikeSubtitleCodec(columns[0])
	switch {
	case len(columns) >= 4:
		if hasCodecCol {
			row.Language = columns[1]
			row.Description = strings.Join(columns[3:], " ")
		} else if containsBitrateUnit(columns[1]) {
			row.Language = columns[0]
			row.Description = strings.Join(columns[2:], " ")
		} else {
			return subtitleRow{}, false
		}
	case len(columns) == 3:
		if hasCodecCol {
			row.Language = columns[1]
			row.Description = extractTrackDescriptionFromBitrateColumn(columns[2])
		} else if containsBitrateUnit(columns[1]) {
			row.Language = columns[0]
			row.Description = columns[2]
		} else {
			return subtitleRow{}, false
		}
	case len(columns) == 2:
		if hasCodecCol {
			row.Language = columns[1]
		} else if containsBitrateUnit(columns[1]) {
			row.Language = columns[0]
			row.Description = extractTrackDescriptionFromBitrateColumn(columns[1])
		} else {
			return subtitleRow{}, false
		}
	}
	return row, true
}

func splitColumns(line string) []string {
	parts := multiSpacePattern.Split(strings.TrimSpace(line), -1)
	columns := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			columns = append(columns, part)
		}
	}
	return columns
}

func shouldIgnoreTableLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return true
	}
	if strings.Trim(trimmed, "- \t") == "" {
		return true
	}
	return false
}

func containsBitrateUnit(value string) bool {
	return bitrateUnitPattern.MatchString(value)
}

func looksLikeAudioHeader(columns []string) bool {
	joined := strings.ToUpper(strings.Join(columns, " "))
	return strings.Contains(joined, "CODEC") && strings.Contains(joined, "LANGUAGE")
}

func looksLikeSubtitleHeader(columns []string) bool {
	joined := strings.ToUpper(strings.Join(columns, " "))
	return strings.Contains(joined, "LANGUAGE") && strings.Contains(joined, "DESCRIPTION")
}

func looksLikeSubtitleCodec(value string) bool {
	upper := strings.ToUpper(strings.TrimSpace(value))
	return strings.Contains(upper, "GRAPHICS") ||
		strings.Contains(upper, "PGS") ||
		strings.Contains(upper, "VOBSUB") ||
		strings.Contains(upper, "SUBTITLE")
}

func looksLikeTechnicalAudioSpec(value string) bool {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return true
	}
	upper := strings.ToUpper(trimmed)
	if strings.HasPrefix(trimmed, "(") && strings.HasSuffix(trimmed, ")") &&
		(strings.Contains(upper, "CORE:") || strings.Contains(upper, "EMBEDDED:") || containsBitrateUnit(trimmed)) {
		return true
	}
	if strings.Contains(upper, "CORE:") || strings.Contains(upper, "EMBEDDED:") {
		closeIdx := strings.LastIndex(trimmed, ")")
		if closeIdx < 0 || strings.TrimSpace(trimmed[closeIdx+1:]) == "" {
			return true
		}
	}
	segments := strings.Split(trimmed, "/")
	hasSegment := false
	allPureTech := true
	for _, seg := range segments {
		seg = strings.TrimSpace(seg)
		seg = strings.TrimSpace(strings.Trim(seg, "()"))
		if seg == "" {
			continue
		}
		hasSegment = true
		if !audioPureTechTokenRe.MatchString(seg) {
			allPureTech = false
			break
		}
	}
	if hasSegment && allPureTech {
		return true
	}
	return containsBitrateUnit(trimmed) && !hasDescriptiveContent(trimmed)
}

func buildAudioLabel(row audioRow) string {
	if row.Annotation != "" {
		return row.Annotation
	}
	suffix := extractDescriptiveSuffix(row.Description)
	if suffix != "" {
		return suffix
	}
	return strings.TrimSpace(strings.Join(compactLabelParts(row.Language, row.Codec), " "))
}

func buildSubtitleLabel(row subtitleRow) string {
	desc := cleanSubtitleDescription(row.Description)
	if desc != "" {
		if containsBitrateUnit(desc) {
			if suffix := cleanSubtitleDescription(extractDescriptiveSuffix(desc)); suffix != "" {
				return suffix
			}
		} else {
			return desc
		}
	}
	if row.Language != "" {
		return strings.TrimSpace(row.Language)
	}
	return ""
}

func cleanSubtitleDescription(description string) string {
	remaining := strings.TrimSpace(description)
	for remaining != "" {
		next, ok := stripLeadingSubtitleTechToken(remaining)
		if !ok {
			break
		}
		remaining = strings.TrimSpace(next)
		switch {
		case strings.HasPrefix(remaining, "/"):
			remaining = strings.TrimSpace(remaining[1:])
		case strings.HasPrefix(remaining, ","):
			remaining = strings.TrimSpace(remaining[1:])
		case strings.HasPrefix(remaining, "|"):
			remaining = strings.TrimSpace(remaining[1:])
		case strings.HasPrefix(remaining, "- "):
			remaining = strings.TrimSpace(remaining[2:])
		}
	}
	return remaining
}

func stripLeadingSubtitleTechToken(s string) (string, bool) {
	for _, re := range []*regexp.Regexp{
		subtitleLeadingBitrateRe,
		subtitleLeadingDimRe,
		subtitleLeadingResSlashRe,
		subtitleLeadingFPSRe,
		subtitleLeadingCaptionsRe,
		subtitleLeadingForcedCountRe,
		subtitleLeadingForcedParenRe,
	} {
		if loc := re.FindStringIndex(s); loc != nil && loc[0] == 0 {
			return s[loc[1]:], true
		}
	}
	return s, false
}

func extractTrackDescriptionFromBitrateColumn(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	fields := strings.Fields(value)
	for i := 0; i < len(fields)-1; i++ {
		if strings.EqualFold(fields[i+1], "kbps") || strings.EqualFold(fields[i+1], "mbps") || strings.EqualFold(fields[i+1], "bps") {
			if i+2 < len(fields) {
				return strings.TrimSpace(strings.Join(fields[i+2:], " "))
			}
			return ""
		}
	}
	return ""
}

func parseInlineTrackRow(body string) audioRow {
	parts := strings.Split(body, "/")
	row := audioRow{}
	if len(parts) > 0 {
		row.Language = strings.TrimSpace(parts[0])
	}
	if len(parts) > 1 {
		row.Codec = strings.TrimSpace(parts[1])
	}
	if len(parts) > 2 {
		row.Description = strings.TrimSpace(strings.Join(parts[2:], "/"))
	}
	return row
}

func parseInlineSubtitleRow(body string) subtitleRow {
	parts := strings.Split(body, "/")
	row := subtitleRow{}
	if len(parts) > 0 {
		row.Language = strings.TrimSpace(parts[0])
	}
	if len(parts) > 1 {
		row.Description = strings.TrimSpace(strings.Join(parts[1:], "/"))
	}
	return row
}

func compactLabelParts(parts ...string) []string {
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		out = append(out, part)
	}
	return out
}

func extractDescriptiveSuffix(description string) string {
	description = strings.TrimSpace(description)
	if description == "" {
		return ""
	}
	segments := strings.Split(description, "/")
	collected := make([]string, 0, len(segments))
	for i := len(segments) - 1; i >= 0; i-- {
		segment := strings.TrimSpace(segments[i])
		if segment == "" {
			continue
		}
		if isDescriptiveSegment(segment) {
			trimmed := trimDescriptiveSegment(segment)
			if trimmed != "" {
				collected = append(collected, trimmed)
			}
			continue
		}
		break
	}
	if len(collected) > 0 {
		for left, right := 0, len(collected)-1; left < right; left, right = left+1, right-1 {
			collected[left], collected[right] = collected[right], collected[left]
		}
		return strings.Join(collected, " / ")
	}
	if isDescriptiveSegment(description) {
		return trimDescriptiveSegment(description)
	}
	return ""
}

func trimDescriptiveSegment(segment string) string {
	trimmed := strings.TrimSpace(segment)
	if trimmed == "" {
		return ""
	}
	// Strip a leading parenthesized technical block such as "640 kbps / DN -29dB) TVB粤语"
	// while keeping non-technical prefixes like "TVB粤语" or "[特效]简体" intact.
	if closeIdx := strings.LastIndex(trimmed, ")"); closeIdx >= 0 && closeIdx+1 < len(trimmed) {
		head := strings.TrimSpace(trimmed[:closeIdx+1])
		tail := strings.TrimSpace(trimmed[closeIdx+1:])
		if tail != "" && (containsBitrateUnit(head) || strings.Contains(strings.ToUpper(head), "DN ") || strings.Contains(strings.ToUpper(head), "KHZ") || strings.Contains(strings.ToUpper(head), "-BIT")) {
			return tail
		}
	}
	// Strip leading technical bitrate/sample-rate/bit-depth tokens such as "640 kbps TVB粤语".
	stripped := strings.TrimSpace(techLeadingUnitRe.ReplaceAllString(trimmed, ""))
	if stripped != "" && stripped != trimmed {
		return stripped
	}
	return trimmed
}

func hasDescriptiveContent(segment string) bool {
	if isDescriptiveSegment(segment) {
		return true
	}
	return len(strings.Fields(segment)) > 0 && !containsBitrateUnit(segment)
}

func isDescriptiveSegment(segment string) bool {
	for _, r := range segment {
		if unicode.In(r, unicode.Han) {
			return true
		}
	}
	lowered := strings.ToLower(segment)
	for _, kw := range []string{
		"commentary",
		"forced",
		"sdh",
		"director",
		"descriptive",
		"visually impaired",
		"hearing impaired",
		"signs",
		"songs",
		"isolated score",
		"chs",
		"cht",
		"cantonese",
		"mandarin",
		"diy",
		"narrat",
	} {
		if strings.Contains(lowered, kw) {
			return true
		}
	}
	return false
}

func extractBDInfoAudioCodec(row audioRow) string {
	// Check primary Codec column before Description so embedded "(AC3 Core: ...)" does not shadow TrueHD/DTS-HD.
	if codec := normalizeBDInfoAudioCodecToken(row.Codec); codec != "" {
		return codec
	}
	return normalizeBDInfoAudioCodecToken(row.Description)
}

func normalizeBDInfoAudioCodecToken(value string) string {
	upper := strings.ToUpper(strings.TrimSpace(value))
	switch {
	case upper == "":
		return ""
	case strings.Contains(upper, "TRUEHD"):
		return "TrueHD"
	case strings.Contains(upper, "DOLBY DIGITAL PLUS"), strings.Contains(upper, "E-AC-3"), strings.Contains(upper, "EAC3"), strings.Contains(upper, "DD+"), strings.Contains(upper, "DDP"):
		return "DDP"
	case strings.Contains(upper, "DOLBY DIGITAL"), strings.Contains(upper, "AC-3"), strings.Contains(upper, "AC3"), upper == "DD":
		return "DD"
	case strings.Contains(upper, "DTS-HD MASTER"), strings.Contains(upper, "DTS:X"), strings.Contains(upper, "DTS-X"), strings.Contains(upper, "DTS-HD MA"):
		return "DTS-HD.MA"
	case strings.Contains(upper, "DTS-HD"):
		return "DTS-HD"
	case strings.Contains(upper, "DTS"):
		return "DTS"
	case strings.Contains(upper, "LPCM"), strings.Contains(upper, "PCM"):
		return "LPCM"
	case strings.Contains(upper, "FLAC"):
		return "FLAC"
	case strings.Contains(upper, "AAC"):
		return "AAC"
	default:
		return ""
	}
}

func extractBDInfoAudioChannels(row audioRow) string {
	desc := row.Description
	if idx := strings.Index(desc, "("); idx >= 0 {
		desc = desc[:idx]
	}
	upper := strings.ToUpper(desc)
	for _, candidate := range []string{"7.1", "6.1", "5.1", "2.1", "2.0", "1.0"} {
		if strings.Contains(upper, candidate) {
			return candidate
		}
	}
	switch {
	case strings.Contains(upper, "STEREO"):
		return "2.0"
	case strings.Contains(upper, "MONO"):
		return "1.0"
	default:
		return ""
	}
}

func buildVideo(rows []videoRow) (Video, bool) {
	video := Video{
		Name: "Main Video",
	}
	main := pickMainVideoRow(rows)
	video.Codec = normalizeVideoCodec(main.Codec)
	video.Resolution = extractResolution(main.Description)

	dvDetected := false
	var combined strings.Builder
	for _, row := range rows {
		combined.WriteByte(' ')
		combined.WriteString(row.Codec)
		combined.WriteByte(' ')
		combined.WriteString(row.Description)
		rowText := row.Description + " " + row.Codec
		if media.HasDolbyVisionSignal(rowText) {
			dvDetected = true
			if video.DVProfile == "" {
				video.DVProfile = media.ParseDolbyVisionProfile(rowText)
			}
		}
		if video.Resolution == "" {
			video.Resolution = extractResolution(row.Description)
		}
	}
	video.HDRType = inferHDRType(combined.String(), dvDetected)
	if formatted := media.FormatVideoSourceAttributes(video.Codec, video.Resolution, video.HDRType, video.DVProfile); formatted != "" {
		video.Name = formatted
	}
	return video, dvDetected
}

func pickMainVideoRow(rows []videoRow) videoRow {
	for _, row := range rows {
		if !row.Hidden {
			return row
		}
	}
	return rows[0]
}

func extractResolution(description string) string {
	match := resolutionPattern.FindStringSubmatch(description)
	if len(match) == 2 {
		return strings.ToLower(match[1])
	}
	return ""
}

func inferHDRType(input string, dvDetected bool) string {
	upper := strings.ToUpper(input)
	if dvDetected || strings.Contains(upper, "HDR.DV") || strings.Contains(upper, "DV.HDR") || strings.Contains(upper, "DOLBY VISION") {
		return "DV.HDR"
	}
	if strings.Contains(upper, "HDR10+") {
		return "HDR10+"
	}
	if strings.Contains(upper, "HLG") {
		return "HLG"
	}
	if strings.Contains(upper, "HDR") {
		return "HDR"
	}
	return ""
}

func normalizeVideoCodec(value string) string {
	upper := strings.ToUpper(value)
	switch {
	case strings.Contains(upper, "HEVC"):
		return "HEVC"
	case strings.Contains(upper, "AVC"), strings.Contains(upper, "H.264"):
		return "AVC"
	case strings.Contains(upper, "VC-1"):
		return "VC-1"
	case strings.Contains(upper, "MPEG-2"):
		return "MPEG-2"
	default:
		return strings.TrimSpace(value)
	}
}

type textSpan struct {
	start int
	end   int
}

// ExtractMovieTitle trims release and technical metadata after the release year
// from release-style disc or source titles while leaving plain movie titles intact.
func ExtractMovieTitle(raw string) string {
	title := strings.TrimSpace(raw)
	if title == "" {
		return ""
	}

	spans := findYearSpans(title)
	if len(spans) == 0 {
		return title
	}

	chosenIdx := -1
	chosenTechStart := 0
	for i, span := range spans {
		relTech := findReleaseMetadataStart(title[span.end:])
		if relTech < 0 {
			continue
		}
		absTech := span.end + relTech
		if chosenIdx < 0 || span.end <= chosenTechStart {
			chosenIdx = i
			chosenTechStart = absTech
			continue
		}
		break
	}
	if chosenIdx < 0 {
		return title
	}

	chosen := spans[chosenIdx]
	prefix := title[:chosen.start]
	if strings.HasSuffix(prefix, "(") || strings.HasSuffix(prefix, "[") || strings.HasSuffix(prefix, "（") {
		return title
	}
	if !hasLetterOrDigit(prefix) && hasLetterOrDigit(title[chosen.end:chosenTechStart]) {
		return title
	}

	return strings.TrimSpace(title[:chosen.end])
}

func findYearSpans(s string) []textSpan {
	var spans []textSpan
	for i := 0; i+4 <= len(s); i++ {
		if !isYearFourDigits(s[i : i+4]) {
			continue
		}
		if i > 0 && isASCIIAlphaNum(s[i-1]) {
			continue
		}
		if i+4 < len(s) && isASCIIAlphaNum(s[i+4]) {
			continue
		}
		if s[i:i+4] == "2020" && colorSpacePrefixPattern.MatchString(s[:i]) {
			continue
		}

		start, end := i, i+4
		switch {
		case strings.HasSuffix(s[:start], "(") && strings.HasPrefix(s[end:], ")"):
			start--
			end++
		case strings.HasSuffix(s[:start], "[") && strings.HasPrefix(s[end:], "]"):
			start--
			end++
		case strings.HasSuffix(s[:start], "（") && strings.HasPrefix(s[end:], "）"):
			start -= len("（")
			end += len("）")
		}

		spans = append(spans, textSpan{start: start, end: end})
		i += 3
	}
	return spans
}

func findReleaseMetadataStart(tail string) int {
	idx := releaseMetadataPattern.FindStringSubmatchIndex(tail)
	if len(idx) < 6 {
		return -1
	}
	if idx[2] >= 0 {
		return idx[2]
	}
	return idx[4]
}

func isYearFourDigits(s string) bool {
	if len(s) != 4 {
		return false
	}
	for i := 0; i < 4; i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s[:2] == "19" || s[:2] == "20"
}

func isASCIIAlphaNum(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func hasLetterOrDigit(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}
