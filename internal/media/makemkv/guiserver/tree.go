package guiserver

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/guowanghushifu/mkv-maker/internal/media"
	makemkv "github.com/guowanghushifu/mkv-maker/internal/media/makemkv"
)

const (
	hiddenAudioStreamFlags    = StreamFlagCoreAudio | StreamFlagDerivedStream | StreamFlagProfileSecondaryStream
	hiddenSubtitleStreamFlags = StreamFlagForcedSubtitles | StreamFlagDerivedStream | StreamFlagProfileSecondaryStream
)

// TitleCollection holds hydrated MakeMKV titles and tracks from a guiserver session.
type TitleCollection struct {
	Handle uint64
	Titles []Title
}

// Title represents one MakeMKV playlist/title node and its streams.
type Title struct {
	Index                  int
	Handle                 uint64
	ChaptersHandle         uint64
	Chapters               []uint64
	Enabled                bool
	Type                   string
	Name                   string
	NameWritable           bool
	ChapterCount           int
	Duration               string
	DiskSize               string
	DiskSizeBytes          uint64
	SourceFileName         string
	OutputFileName         string
	OutputFileNameWritable bool
	SegmentsCount          int
	SegmentsMap            string
	TreeInfo               string
	Tracks                 []Track
}

// Track represents one stream inside a MakeMKV Title.
type Track struct {
	Index               int
	Handle              uint64
	Enabled             bool
	Checkable           bool
	Type                string
	Name                string
	NameWritable        bool
	LangCode            string
	LangCodeWritable    bool
	LangName            string
	CodecID             string
	CodecShort          string
	CodecLong           string
	AudioChannels       int
	AudioSampleRate     string
	ChannelLayout       string
	VideoSize           string
	VideoFrameRate      string
	StreamFlags         uint64
	TreeInfo            string
	OrderWeight         string
	OrderWeightWritable bool
	MkvFlags            string
	MkvFlagsWritable    bool
	MkvFlagsText        string
	OutputCodecShort    string
}

// VisibleTrack represents a user-facing audio or subtitle track after filtering hidden/core/forced streams.
type VisibleTrack struct {
	ID          string `json:"id"`
	SourceIndex int    `json:"sourceIndex"`
	TrackIndex  int    `json:"trackIndex"`
	Handle      uint64 `json:"handle"`
	Name        string `json:"name"`
	Language    string `json:"language"`
	CodecLabel  string `json:"codecLabel,omitempty"`
	Selected    bool   `json:"selected"`
	Default     bool   `json:"default"`
	Forced      bool   `json:"forced,omitempty"`
}

// VisibleVideo represents the primary video stream attributes extracted from MakeMKV.
type VisibleVideo struct {
	Name        string `json:"name"`
	Codec       string `json:"codec"`
	Resolution  string `json:"resolution"`
	DolbyVision bool   `json:"dolbyVision"`
	DVProfile   string `json:"dvProfile,omitempty"`
}

// TrackExportSpec defines the desired selection and metadata for one audio or subtitle track.
type TrackExportSpec struct {
	Handle     uint64
	TrackIndex *int
	Name       *string
	Language   *string
	Default    bool
	Forced     bool
}

// ExportSpec describes the target playlist, optional output filename/video name, and selected tracks.
type ExportSpec struct {
	Playlist       string
	TitleIndex     int
	OutputFileName string
	TitleName      *string
	VideoName      *string
	Tracks         []TrackExportSpec
}

// TrackApplyResult captures normalized language metadata and any non-writable attribute fallbacks for a track.
type TrackApplyResult struct {
	Handle               uint64
	TrackIndex           int
	Type                 string
	Selector             string
	OrderWeight          int
	NormalizedLangCode   string
	OriginalLanguage     string
	NeedsPropEditChinese bool
	NameFallback         *string
	LangFallback         *string
	OrderWeightFallback  *int
	MkvFlagsFallback     *string
	DefaultFallback      *bool
	ForcedFallback       *bool
}

// ApplyResult summarizes the mutations performed by ApplyExportSelection and any fallbacks
// that must be handled post-export (e.g. via mkvpropedit or os.Rename).
type ApplyResult struct {
	TitleHandle            uint64
	TitleIndex             int
	Playlist               string
	OutputFileNameApplied  bool
	OutputFileNameFallback string
	TitleNameFallback      *string
	VideoNameFallback      *string
	Tracks                 []TrackApplyResult
}

// HydrateCollection queries UI item states and attributes for all titles and tracks
// currently recorded in client's raw handle tree.
func HydrateCollection(ctx context.Context, client *Client) (TitleCollection, error) {
	if client == nil {
		return TitleCollection{}, errors.New("guiserver client is required")
	}

	raw := client.RawTitleCollection()
	coll := TitleCollection{
		Handle: raw.Handle,
		Titles: make([]Title, 0, len(raw.Titles)),
	}

	for _, rawTitle := range raw.Titles {
		title, err := hydrateTitle(ctx, client, rawTitle)
		if err != nil {
			return TitleCollection{}, err
		}
		coll.Titles = append(coll.Titles, title)
	}
	return coll, nil
}

// HydrateCollectionForPlaylist locates the Title matching playlistName by querying only
// AttrSourceFileName until a match is found, then hydrates only that matched Title while
// keeping lightweight handle stubs for all other Titles so ApplyExportSelection can disable them.
func HydrateCollectionForPlaylist(ctx context.Context, client *Client, playlistName string) (TitleCollection, Title, error) {
	coll, title, _, err := hydrateCollectionForPlaylist(ctx, client, playlistName, false)
	return coll, title, err
}

// HydrateCollectionForPlaylistDetailed locates the first Title matching playlistName,
// counts all matching Titles across the collection (to surface multi-angle playlists),
// and hydrates only the matched Title.
func HydrateCollectionForPlaylistDetailed(ctx context.Context, client *Client, playlistName string) (TitleCollection, Title, int, error) {
	return hydrateCollectionForPlaylist(ctx, client, playlistName, true)
}

func hydrateCollectionForPlaylist(ctx context.Context, client *Client, playlistName string, countAllMatches bool) (TitleCollection, Title, int, error) {
	if client == nil {
		return TitleCollection{}, Title{}, 0, errors.New("guiserver client is required")
	}
	target := normalizePlaylistName(playlistName)
	if target == "" {
		return TitleCollection{}, Title{}, 0, errors.New("playlist name is required")
	}

	raw := client.RawTitleCollection()
	coll := TitleCollection{
		Handle: raw.Handle,
		Titles: make([]Title, len(raw.Titles)),
	}
	matchedIdx := -1
	matchCount := 0

	for i, rawTitle := range raw.Titles {
		coll.Titles[i] = Title{
			Index:  rawTitle.Index,
			Handle: rawTitle.Handle,
		}
		if matchedIdx >= 0 && !countAllMatches {
			continue
		}
		srcInfo, err := client.GetUiItemInfo(ctx, rawTitle.Handle, AttrSourceFileName)
		if err != nil {
			return TitleCollection{}, Title{}, 0, fmt.Errorf("get title %d source filename: %w", rawTitle.Index, err)
		}
		coll.Titles[i].SourceFileName = srcInfo.Value
		if normalizePlaylistName(srcInfo.Value) == target {
			matchCount++
			if matchedIdx < 0 {
				matchedIdx = i
			}
		}
	}

	if matchedIdx < 0 {
		return TitleCollection{}, Title{}, 0, fmt.Errorf("playlist %s not found in title collection", target)
	}

	hydrated, err := hydrateTitle(ctx, client, raw.Titles[matchedIdx])
	if err != nil {
		return TitleCollection{}, Title{}, 0, err
	}
	coll.Titles[matchedIdx] = hydrated
	return coll, hydrated, matchCount, nil
}

func hydrateTitle(ctx context.Context, client *Client, raw RawTitle) (Title, error) {
	state, err := client.GetUiItemState(ctx, raw.Handle)
	if err != nil {
		return Title{}, fmt.Errorf("get title %d state: %w", raw.Index, err)
	}

	title := Title{
		Index:          raw.Index,
		Handle:         raw.Handle,
		ChaptersHandle: raw.ChaptersHandle,
		Chapters:       append([]uint64(nil), raw.Chapters...),
		Enabled:        state&UiItemStateEnabled != 0,
		Tracks:         make([]Track, 0, len(raw.Tracks)),
	}

	typeInfo, err := client.GetUiItemInfo(ctx, raw.Handle, AttrType)
	if err != nil {
		return Title{}, fmt.Errorf("get title %d type: %w", raw.Index, err)
	}
	title.Type = typeInfo.Value

	nameInfo, err := client.GetUiItemInfo(ctx, raw.Handle, AttrName)
	if err != nil {
		return Title{}, fmt.Errorf("get title %d name: %w", raw.Index, err)
	}
	title.Name = nameInfo.Value
	title.NameWritable = nameInfo.Writable

	chapCountInfo, err := client.GetUiItemInfo(ctx, raw.Handle, AttrChapterCount)
	if err != nil {
		return Title{}, fmt.Errorf("get title %d chapter count: %w", raw.Index, err)
	}
	title.ChapterCount = parseIntOrZero(chapCountInfo.Value)

	durInfo, err := client.GetUiItemInfo(ctx, raw.Handle, AttrDuration)
	if err != nil {
		return Title{}, fmt.Errorf("get title %d duration: %w", raw.Index, err)
	}
	title.Duration = durInfo.Value

	diskSizeInfo, err := client.GetUiItemInfo(ctx, raw.Handle, AttrDiskSize)
	if err != nil {
		return Title{}, fmt.Errorf("get title %d disk size: %w", raw.Index, err)
	}
	title.DiskSize = diskSizeInfo.Value

	diskBytesInfo, err := client.GetUiItemInfo(ctx, raw.Handle, AttrDiskSizeBytes)
	if err != nil {
		return Title{}, fmt.Errorf("get title %d disk size bytes: %w", raw.Index, err)
	}
	title.DiskSizeBytes = parseUintOrZero(diskBytesInfo.Value)

	srcInfo, err := client.GetUiItemInfo(ctx, raw.Handle, AttrSourceFileName)
	if err != nil {
		return Title{}, fmt.Errorf("get title %d source filename: %w", raw.Index, err)
	}
	title.SourceFileName = srcInfo.Value

	segCntInfo, err := client.GetUiItemInfo(ctx, raw.Handle, AttrSegmentsCount)
	if err != nil {
		return Title{}, fmt.Errorf("get title %d segments count: %w", raw.Index, err)
	}
	title.SegmentsCount = parseIntOrZero(segCntInfo.Value)

	segMapInfo, err := client.GetUiItemInfo(ctx, raw.Handle, AttrSegmentsMap)
	if err != nil {
		return Title{}, fmt.Errorf("get title %d segments map: %w", raw.Index, err)
	}
	title.SegmentsMap = segMapInfo.Value

	outNameInfo, err := client.GetUiItemInfo(ctx, raw.Handle, AttrOutputFileName)
	if err != nil {
		return Title{}, fmt.Errorf("get title %d output filename: %w", raw.Index, err)
	}
	title.OutputFileName = outNameInfo.Value
	title.OutputFileNameWritable = outNameInfo.Writable

	treeInfo, err := client.GetUiItemInfo(ctx, raw.Handle, AttrTreeInfo)
	if err != nil {
		return Title{}, fmt.Errorf("get title %d tree info: %w", raw.Index, err)
	}
	title.TreeInfo = treeInfo.Value

	for _, rawTrack := range raw.Tracks {
		track, err := hydrateTrack(ctx, client, raw.Index, rawTrack)
		if err != nil {
			return Title{}, err
		}
		title.Tracks = append(title.Tracks, track)
	}
	return title, nil
}

func hydrateTrack(ctx context.Context, client *Client, titleIdx int, raw RawTrack) (Track, error) {
	state, err := client.GetUiItemState(ctx, raw.Handle)
	if err != nil {
		return Track{}, fmt.Errorf("get title %d track %d state: %w", titleIdx, raw.Index, err)
	}

	track := Track{
		Index:     raw.Index,
		Handle:    raw.Handle,
		Enabled:   state&UiItemStateEnabled != 0,
		Checkable: raw.Index != 0,
	}

	attrs := []uint32{
		AttrType,
		AttrName,
		AttrLangCode,
		AttrLangName,
		AttrCodecId,
		AttrCodecShort,
		AttrCodecLong,
		AttrAudioChannelsCount,
		AttrAudioSampleRate,
		AttrVideoSize,
		AttrVideoFrameRate,
		AttrStreamFlags,
		AttrTreeInfo,
		AttrOrderWeight,
		AttrMkvFlags,
		AttrMkvFlagsText,
		AttrAudioChannelLayoutName,
		AttrOutputCodecShort,
	}

	for _, attr := range attrs {
		info, err := client.GetUiItemInfo(ctx, raw.Handle, attr)
		if err != nil {
			return Track{}, fmt.Errorf("get title %d track %d attr %d: %w", titleIdx, raw.Index, attr, err)
		}
		switch attr {
		case AttrType:
			track.Type = info.Value
		case AttrName:
			track.Name = info.Value
			track.NameWritable = info.Writable
		case AttrLangCode:
			track.LangCode = info.Value
			track.LangCodeWritable = info.Writable
		case AttrLangName:
			track.LangName = info.Value
		case AttrCodecId:
			track.CodecID = info.Value
		case AttrCodecShort:
			track.CodecShort = info.Value
		case AttrCodecLong:
			track.CodecLong = info.Value
		case AttrAudioChannelsCount:
			track.AudioChannels = parseIntOrZero(info.Value)
		case AttrAudioSampleRate:
			track.AudioSampleRate = info.Value
		case AttrVideoSize:
			track.VideoSize = info.Value
		case AttrVideoFrameRate:
			track.VideoFrameRate = info.Value
		case AttrStreamFlags:
			track.StreamFlags = parseUintOrZero(info.Value)
		case AttrTreeInfo:
			track.TreeInfo = info.Value
		case AttrOrderWeight:
			track.OrderWeight = info.Value
			track.OrderWeightWritable = info.Writable
		case AttrMkvFlags:
			track.MkvFlags = info.Value
			track.MkvFlagsWritable = info.Writable
		case AttrMkvFlagsText:
			track.MkvFlagsText = info.Value
		case AttrAudioChannelLayoutName:
			track.ChannelLayout = info.Value
		case AttrOutputCodecShort:
			track.OutputCodecShort = info.Value
		}
	}

	return track, nil
}

// FindTitleByPlaylist finds the Title matching playlistName (e.g. "00800" or "00800.MPLS").
func FindTitleByPlaylist(coll TitleCollection, playlistName string) (Title, error) {
	normalized := normalizePlaylistName(playlistName)
	if normalized == "" {
		return Title{}, errors.New("playlist name is required")
	}
	for _, title := range coll.Titles {
		if normalizePlaylistName(title.SourceFileName) == normalized {
			return title, nil
		}
	}
	return Title{}, fmt.Errorf("playlist %s not found in title collection", normalized)
}

func normalizePlaylistName(value string) string {
	trimmed := strings.Trim(strings.TrimSpace(value), `"`)
	if trimmed == "" {
		return ""
	}
	trimmed = filepath.Base(trimmed)
	if filepath.Ext(trimmed) == "" {
		trimmed += ".MPLS"
	}
	return strings.ToUpper(trimmed)
}

// CollectVisibleTracks filters hidden CoreAudio/Derived/ProfileSecondary/ForcedSubtitles streams
// (including compatibility-core audio fallback) and returns user-facing audio
// and subtitle tracks.
func CollectVisibleTracks(title Title) (audio []VisibleTrack, subtitles []VisibleTrack) {
	rawAudio := make([]Track, 0, len(title.Tracks))
	for _, track := range title.Tracks {
		if !strings.EqualFold(strings.TrimSpace(track.Type), "Audio") {
			continue
		}
		if isHiddenAudioTrack(track) {
			continue
		}
		if len(rawAudio) > 0 && isCompatibilityAudioTrack(rawAudio[len(rawAudio)-1], track) {
			continue
		}
		rawAudio = append(rawAudio, track)
	}

	rawSubtitles := make([]Track, 0, len(title.Tracks))
	for _, track := range title.Tracks {
		if !isSubtitleType(track.Type) {
			continue
		}
		if isHiddenSubtitleTrack(track) {
			continue
		}
		rawSubtitles = append(rawSubtitles, track)
	}

	audio = make([]VisibleTrack, 0, len(rawAudio))
	for i, track := range rawAudio {
		audio = append(audio, VisibleTrack{
			ID:          fmt.Sprintf("A%d", i+1),
			SourceIndex: i,
			TrackIndex:  track.Index,
			Handle:      track.Handle,
			Name:        audioDisplayName(track),
			Language:    trackLanguage(track),
			CodecLabel:  audioCodecLabel(track),
			Selected:    track.Enabled,
			Default:     isDefaultTrack(track),
		})
	}

	subtitles = make([]VisibleTrack, 0, len(rawSubtitles))
	for i, track := range rawSubtitles {
		subtitles = append(subtitles, VisibleTrack{
			ID:          fmt.Sprintf("S%d", i+1),
			SourceIndex: i,
			TrackIndex:  track.Index,
			Handle:      track.Handle,
			Name:        subtitleDisplayName(track),
			Language:    trackLanguage(track),
			Selected:    track.Enabled,
			Default:     isDefaultTrack(track),
			Forced:      isForcedTrack(track),
		})
	}

	return audio, subtitles
}

// CollectVisibleVideo extracts normalized video codec, resolution, and Dolby Vision metadata
// from the primary video track of title.
func CollectVisibleVideo(title Title) VisibleVideo {
	var videoTrack Track
	found := false
	for _, track := range title.Tracks {
		if strings.EqualFold(strings.TrimSpace(track.Type), "Video") {
			videoTrack = track
			found = true
			break
		}
		if track.Index == 0 && strings.TrimSpace(track.Type) == "" {
			videoTrack = track
			found = true
		}
	}
	if !found {
		return VisibleVideo{}
	}

	combined := strings.Join([]string{
		videoTrack.CodecID,
		videoTrack.CodecShort,
		videoTrack.CodecLong,
		videoTrack.TreeInfo,
	}, " ")

	dv := media.HasDolbyVisionSignal(combined)
	dvProfile := ""
	if dv {
		dvProfile = media.ParseDolbyVisionProfile(combined)
	}

	name := strings.TrimSpace(videoTrack.Name)
	if name == "" {
		name = strings.TrimSpace(videoTrack.TreeInfo)
	}

	return VisibleVideo{
		Name:        name,
		Codec:       normalizeMakeMKVVideoCodec(videoTrack),
		Resolution:  parseMakeMKVVideoResolution(videoTrack.VideoSize),
		DolbyVision: dv,
		DVProfile:   dvProfile,
	}
}

func normalizeMakeMKVVideoCodec(track Track) string {
	combined := strings.ToUpper(strings.Join([]string{track.CodecID, track.CodecShort, track.CodecLong}, " "))
	switch {
	case strings.Contains(combined, "HEVC"), strings.Contains(combined, "MPEGH"), strings.Contains(combined, "H.265"), strings.Contains(combined, "H265"):
		return "HEVC"
	case strings.Contains(combined, "AVC"), strings.Contains(combined, "MPEG4"), strings.Contains(combined, "H.264"), strings.Contains(combined, "H264"):
		return "AVC"
	case strings.Contains(combined, "VC-1"), strings.Contains(combined, "VC1"), strings.Contains(combined, "WVC1"):
		return "VC-1"
	case strings.Contains(combined, "MPEG-2"), strings.Contains(combined, "MPEG2"):
		return "MPEG-2"
	default:
		return ""
	}
}

func parseMakeMKVVideoResolution(videoSize string) string {
	trimmed := strings.TrimSpace(strings.ToLower(videoSize))
	if trimmed == "" {
		return ""
	}
	_, heightPart, ok := strings.Cut(trimmed, "x")
	if !ok {
		return ""
	}
	height, err := strconv.Atoi(strings.TrimSpace(heightPart))
	if err != nil || height <= 0 {
		return ""
	}
	return strconv.Itoa(height) + "p"
}

func isAudioType(trackType string) bool {
	return strings.EqualFold(strings.TrimSpace(trackType), "Audio")
}

func isSubtitleType(trackType string) bool {
	trimmed := strings.TrimSpace(trackType)
	return strings.EqualFold(trimmed, "Subtitles") || strings.EqualFold(trimmed, "Subpicture")
}

func isHiddenAudioTrack(track Track) bool {
	return track.StreamFlags&hiddenAudioStreamFlags != 0
}

func isHiddenSubtitleTrack(track Track) bool {
	if track.StreamFlags&hiddenSubtitleStreamFlags != 0 {
		return true
	}
	if strings.Contains(strings.ToLower(track.TreeInfo), "(forced only)") {
		return true
	}
	return strings.Contains(strings.ToLower(track.Name), "(forced only)")
}

func isHiddenTrack(track Track) bool {
	switch {
	case isAudioType(track.Type):
		return isHiddenAudioTrack(track)
	case isSubtitleType(track.Type):
		return isHiddenSubtitleTrack(track)
	default:
		return track.StreamFlags&(StreamFlagDerivedStream|StreamFlagProfileSecondaryStream) != 0
	}
}

func isCompatibilityAudioTrack(previous, current Track) bool {
	if current.Enabled && previous.StreamFlags&StreamFlagHasCoreAudio == 0 {
		return false
	}
	if current.Index != previous.Index+1 {
		return false
	}
	if !sameTrackLanguage(previous, current) {
		return false
	}
	if previous.AudioChannels >= 6 && current.AudioChannels <= 2 {
		return false
	}
	isDolbyCore := (previous.CodecID == "A_TRUEHD" || previous.CodecID == "A_EAC3") && current.CodecID == "A_AC3"
	if isDolbyCore {
		return true
	}
	isDTSCore := previous.CodecID == "A_DTS" && current.CodecID == "A_DTS" &&
		!strings.EqualFold(strings.TrimSpace(previous.CodecShort), "DTS") &&
		strings.EqualFold(strings.TrimSpace(current.CodecShort), "DTS")
	return isDTSCore
}

func sameTrackLanguage(previous, current Track) bool {
	prevLang := strings.ToLower(strings.TrimSpace(previous.LangCode))
	currLang := strings.ToLower(strings.TrimSpace(current.LangCode))
	if prevLang != "" || currLang != "" {
		return prevLang == currLang
	}
	return strings.EqualFold(strings.TrimSpace(previous.LangName), strings.TrimSpace(current.LangName))
}

func audioDisplayName(track Track) string {
	if s := strings.TrimSpace(track.TreeInfo); s != "" {
		return s
	}
	if s := strings.TrimSpace(track.Name); s != "" {
		return s
	}
	parts := make([]string, 0, 3)
	codec := strings.TrimSpace(track.CodecShort)
	if codec == "" {
		codec = strings.TrimSpace(track.CodecLong)
	}
	if codec != "" {
		parts = append(parts, codec)
	}
	if layout := strings.TrimSpace(track.ChannelLayout); layout != "" {
		parts = append(parts, layout)
	}
	if lang := strings.TrimSpace(track.LangName); lang != "" {
		parts = append(parts, lang)
	}
	if len(parts) > 0 {
		return strings.Join(parts, " ")
	}
	if s := strings.TrimSpace(track.LangName); s != "" {
		return s
	}
	return strings.TrimSpace(track.LangCode)
}

func subtitleDisplayName(track Track) string {
	if s := strings.TrimSpace(track.LangName); s != "" {
		return s
	}
	if s := strings.TrimSpace(track.TreeInfo); s != "" {
		return s
	}
	if s := strings.TrimSpace(track.Name); s != "" {
		return s
	}
	return strings.TrimSpace(track.LangCode)
}

func trackLanguage(track Track) string {
	if s := strings.TrimSpace(track.LangCode); s != "" {
		return s
	}
	return strings.TrimSpace(track.LangName)
}

func audioCodecLabel(track Track) string {
	label := makemkv.NormalizeAudioCodecLabel(track.CodecShort, track.ChannelLayout, track.CodecLong)
	if strings.TrimSpace(label) != "" {
		return label
	}
	base := strings.TrimSpace(track.CodecShort)
	layout := strings.TrimSpace(track.ChannelLayout)
	switch {
	case base != "" && layout != "":
		return base + "." + layout
	case base != "":
		return base
	default:
		return strings.TrimSpace(track.CodecID)
	}
}

func isDefaultTrack(track Track) bool {
	return hasMkvFlag(track.MkvFlags, 'd', "default") || hasMkvFlag(track.MkvFlagsText, 0, "default")
}

func isForcedTrack(track Track) bool {
	if track.StreamFlags&StreamFlagForcedSubtitles != 0 {
		return true
	}
	return hasMkvFlag(track.MkvFlags, 'f', "forced") || hasMkvFlag(track.MkvFlagsText, 0, "forced")
}

func hasMkvFlag(value string, shortChar byte, word string) bool {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if normalized == "" {
		return false
	}
	for _, part := range strings.FieldsFunc(normalized, func(r rune) bool {
		return r == ',' || r == ';' || r == '|' || r == '/'
	}) {
		token := strings.TrimSpace(part)
		if token == "" {
			continue
		}
		if token == word {
			return true
		}
		if shortChar != 0 && isCompactFlagToken(token) && strings.IndexByte(token, shortChar) >= 0 {
			return true
		}
	}
	return false
}

func isCompactFlagToken(token string) bool {
	for i := 0; i < len(token); i++ {
		switch token[i] {
		case 'd', 'f':
		default:
			return false
		}
	}
	return len(token) > 0
}

// NormalizeMakeMKVLangCode maps Chinese language tags (chi, zho, zh, zh-*) to ISO 639-2 "chi"
// and reports whether a post-export mkvpropedit BCP 47 "zh-Hans" patch is needed.
func NormalizeMakeMKVLangCode(language string) (code string, needsPropEditChinese bool) {
	trimmed := strings.TrimSpace(language)
	normalized := strings.ToLower(trimmed)
	if normalized == "chi" || normalized == "zho" || normalized == "zh" || strings.HasPrefix(normalized, "zh-") {
		return "chi", true
	}
	return normalized, false
}

// FormatMkvFlags encodes Default and Forced flags into MakeMKV's ap_iaMkvFlags string.
func FormatMkvFlags(defaultFlag, forcedFlag bool) string {
	switch {
	case defaultFlag && forcedFlag:
		return "df"
	case defaultFlag:
		return "d"
	case forcedFlag:
		return "f"
	default:
		return ""
	}
}

// ApplyExportSelection applies the export selection onto client in strict MakeMKV order:
// (1) SetUiItemState on all Titles and target Title's tracks (keeping j==0 enabled and disabling unselected/hidden tracks),
// (2) SetUiItemInfo for AttrOrderWeight (10, 20, ...), AttrName, AttrLangCode,
// (3) LAST: SetUiItemInfo for AttrMkvFlags ("d", "f", "df", or "" via Mode=0, dataSize=0),
// (4) SetUiItemInfo for Title AttrOutputFileName if specified and writable.
func ApplyExportSelection(ctx context.Context, client *Client, coll TitleCollection, spec ExportSpec) (ApplyResult, error) {
	if client == nil {
		return ApplyResult{}, errors.New("guiserver client is required")
	}

	targetTitle, err := resolveTargetTitle(coll, spec)
	if err != nil {
		return ApplyResult{}, err
	}

	resolvedTracks, err := resolveSelectedTracks(targetTitle, spec.Tracks)
	if err != nil {
		return ApplyResult{}, err
	}

	selectedByHandle := make(map[uint64]resolvedTrackSelection, len(resolvedTracks))
	for _, rt := range resolvedTracks {
		selectedByHandle[rt.track.Handle] = rt
	}

	// Step (1): SetUiItemState on all Titles, then on target Title's tracks.
	for _, title := range coll.Titles {
		if err := client.SetUiItemState(ctx, title.Handle, title.Handle == targetTitle.Handle); err != nil {
			return ApplyResult{}, fmt.Errorf("set title %d state: %w", title.Index, err)
		}
	}

	for _, track := range targetTitle.Tracks {
		if track.Index == 0 {
			if !track.Enabled {
				if err := client.SetUiItemState(ctx, track.Handle, true); err != nil {
					return ApplyResult{}, fmt.Errorf("keep video track enabled: %w", err)
				}
			}
			continue
		}
		_, selected := selectedByHandle[track.Handle]
		wantEnabled := selected && !isHiddenTrack(track)
		if err := client.SetUiItemState(ctx, track.Handle, wantEnabled); err != nil {
			return ApplyResult{}, fmt.Errorf("set track %d state: %w", track.Index, err)
		}
	}

	result := ApplyResult{
		TitleHandle: targetTitle.Handle,
		TitleIndex:  targetTitle.Index,
		Playlist:    normalizePlaylistName(targetTitle.SourceFileName),
		Tracks:      make([]TrackApplyResult, len(resolvedTracks)),
	}

	// Step (2): Write Title AttrName, Video AttrName (if specified) and per-track AttrOrderWeight, AttrName, AttrLangCode.
	if spec.TitleName != nil {
		titleName := *spec.TitleName
		if targetTitle.NameWritable {
			if _, err := client.SetUiItemInfo(ctx, targetTitle.Handle, AttrName, titleName); err != nil {
				return ApplyResult{}, fmt.Errorf("set title name: %w", err)
			}
		} else {
			result.TitleNameFallback = stringPtr(titleName)
		}
	}

	if spec.VideoName != nil && len(targetTitle.Tracks) > 0 {
		videoTrack := targetTitle.Tracks[0]
		videoName := *spec.VideoName
		if videoTrack.NameWritable {
			if _, err := client.SetUiItemInfo(ctx, videoTrack.Handle, AttrName, videoName); err != nil {
				return ApplyResult{}, fmt.Errorf("set video track name: %w", err)
			}
		} else {
			result.VideoNameFallback = stringPtr(videoName)
		}
	}

	audioHasOrderFallback := false
	subtitleHasOrderFallback := false
	for i, rt := range resolvedTracks {
		trResult := TrackApplyResult{
			Handle:      rt.track.Handle,
			TrackIndex:  rt.track.Index,
			Type:        rt.track.Type,
			Selector:    rt.selector,
			OrderWeight: rt.orderWeight,
		}

		if rt.track.OrderWeightWritable {
			if _, err := client.SetUiItemInfo(ctx, rt.track.Handle, AttrOrderWeight, strconv.Itoa(rt.orderWeight)); err != nil {
				return ApplyResult{}, fmt.Errorf("set track %d order weight: %w", rt.track.Index, err)
			}
		} else {
			w := rt.orderWeight
			trResult.OrderWeightFallback = &w
			if isAudioType(rt.track.Type) {
				audioHasOrderFallback = true
			} else if isSubtitleType(rt.track.Type) {
				subtitleHasOrderFallback = true
			}
		}

		if rt.spec.Name != nil {
			nameVal := *rt.spec.Name
			if rt.track.NameWritable {
				if _, err := client.SetUiItemInfo(ctx, rt.track.Handle, AttrName, nameVal); err != nil {
					return ApplyResult{}, fmt.Errorf("set track %d name: %w", rt.track.Index, err)
				}
			} else {
				trResult.NameFallback = stringPtr(nameVal)
			}
		}

		effectiveLang := rt.track.LangCode
		writeLang := false
		if rt.spec.Language != nil && strings.TrimSpace(*rt.spec.Language) != "" {
			effectiveLang = *rt.spec.Language
			writeLang = true
		}
		mkLang, needsChinese := NormalizeMakeMKVLangCode(effectiveLang)
		trResult.NormalizedLangCode = mkLang
		trResult.OriginalLanguage = strings.TrimSpace(effectiveLang)
		trResult.NeedsPropEditChinese = needsChinese
		if writeLang && mkLang != "" {
			if rt.track.LangCodeWritable {
				if _, err := client.SetUiItemInfo(ctx, rt.track.Handle, AttrLangCode, mkLang); err != nil {
					return ApplyResult{}, fmt.Errorf("set track %d lang code: %w", rt.track.Index, err)
				}
			} else {
				trResult.LangFallback = stringPtr(mkLang)
			}
		}

		result.Tracks[i] = trResult
	}

	if audioHasOrderFallback {
		reassignSelectorsBySourceOrder(result.Tracks, isAudioType, "a")
	}
	if subtitleHasOrderFallback {
		reassignSelectorsBySourceOrder(result.Tracks, isSubtitleType, "s")
	}

	// Step (3) LAST: Write AttrMkvFlags on all selected audio/subtitle tracks.
	for i, rt := range resolvedTracks {
		flags := FormatMkvFlags(rt.spec.Default, rt.spec.Forced)
		if rt.track.MkvFlagsWritable {
			if _, err := client.SetUiItemInfo(ctx, rt.track.Handle, AttrMkvFlags, flags); err != nil {
				return ApplyResult{}, fmt.Errorf("set track %d mkv flags: %w", rt.track.Index, err)
			}
		} else {
			def := rt.spec.Default
			forced := rt.spec.Forced
			result.Tracks[i].MkvFlagsFallback = stringPtr(flags)
			result.Tracks[i].DefaultFallback = &def
			result.Tracks[i].ForcedFallback = &forced
		}
	}

	// Step (4): Write Title AttrOutputFileName if specified and writable.
	if outName := strings.TrimSpace(spec.OutputFileName); outName != "" {
		if targetTitle.OutputFileNameWritable {
			if _, err := client.SetUiItemInfo(ctx, targetTitle.Handle, AttrOutputFileName, outName); err != nil {
				return ApplyResult{}, fmt.Errorf("set title output filename: %w", err)
			}
			result.OutputFileNameApplied = true
		} else {
			result.OutputFileNameFallback = outName
		}
	}

	return result, nil
}

type resolvedTrackSelection struct {
	spec        TrackExportSpec
	track       Track
	selector    string
	orderWeight int
}

func resolveTargetTitle(coll TitleCollection, spec ExportSpec) (Title, error) {
	if strings.TrimSpace(spec.Playlist) != "" {
		return FindTitleByPlaylist(coll, spec.Playlist)
	}
	if spec.TitleIndex >= 0 && spec.TitleIndex < len(coll.Titles) {
		return coll.Titles[spec.TitleIndex], nil
	}
	return Title{}, errors.New("target title not specified or out of range")
}

func resolveSelectedTracks(target Title, specs []TrackExportSpec) ([]resolvedTrackSelection, error) {
	byHandle := make(map[uint64]Track, len(target.Tracks))
	byIndex := make(map[int]Track, len(target.Tracks))
	for _, track := range target.Tracks {
		byHandle[track.Handle] = track
		byIndex[track.Index] = track
	}

	seen := make(map[uint64]struct{}, len(specs))
	resolved := make([]resolvedTrackSelection, 0, len(specs))
	audioOrdinal := 0
	subtitleOrdinal := 0

	for _, ts := range specs {
		var track Track
		var ok bool
		switch {
		case ts.Handle != 0:
			track, ok = byHandle[ts.Handle]
			if !ok {
				return nil, fmt.Errorf("track handle 0x%x not found in title %d", ts.Handle, target.Index)
			}
		case ts.TrackIndex != nil:
			track, ok = byIndex[*ts.TrackIndex]
			if !ok {
				return nil, fmt.Errorf("track index %d not found in title %d", *ts.TrackIndex, target.Index)
			}
		default:
			return nil, errors.New("track export spec requires non-zero Handle or TrackIndex")
		}

		if track.Index == 0 {
			return nil, errors.New("video track (index 0) cannot be included in audio/subtitle export track list")
		}
		if isHiddenTrack(track) {
			return nil, fmt.Errorf("hidden/derived track %d cannot be selected", track.Index)
		}
		if _, dup := seen[track.Handle]; dup {
			return nil, fmt.Errorf("duplicate track handle 0x%x in export spec", track.Handle)
		}
		seen[track.Handle] = struct{}{}

		var selector string
		var weight int
		switch {
		case isAudioType(track.Type):
			audioOrdinal++
			selector = fmt.Sprintf("a%d", audioOrdinal)
			weight = audioOrdinal * 10
		case isSubtitleType(track.Type):
			subtitleOrdinal++
			selector = fmt.Sprintf("s%d", subtitleOrdinal)
			weight = subtitleOrdinal * 10
		default:
			return nil, fmt.Errorf("unsupported export track %d type %q", track.Index, track.Type)
		}

		resolved = append(resolved, resolvedTrackSelection{
			spec:        ts,
			track:       track,
			selector:    selector,
			orderWeight: weight,
		})
	}
	return resolved, nil
}

func reassignSelectorsBySourceOrder(tracks []TrackApplyResult, matchType func(string) bool, prefix string) {
	indices := make([]int, 0, len(tracks))
	for i, tr := range tracks {
		if matchType(tr.Type) {
			indices = append(indices, i)
		}
	}
	slices.SortFunc(indices, func(i, j int) int {
		return tracks[i].TrackIndex - tracks[j].TrackIndex
	})
	for ordinal, idx := range indices {
		tracks[idx].Selector = fmt.Sprintf("%s%d", prefix, ordinal+1)
	}
}

func stringPtr(s string) *string {
	v := s
	return &v
}

func parseIntOrZero(value string) int {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0
	}
	return n
}

func parseUintOrZero(value string) uint64 {
	n, err := strconv.ParseUint(strings.TrimSpace(value), 0, 64)
	if err != nil {
		return 0
	}
	return n
}
