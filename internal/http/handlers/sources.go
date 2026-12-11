package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/go-chi/chi/v5"
	"github.com/guowanghushifu/mkv-maker/internal/media"
	mediabdinfo "github.com/guowanghushifu/mkv-maker/internal/media/bdinfo"
	makemkv "github.com/guowanghushifu/mkv-maker/internal/media/makemkv"
	"github.com/guowanghushifu/mkv-maker/internal/media/makemkv/guiserver"
	"github.com/guowanghushifu/mkv-maker/internal/remux"
)

type SourceScanner interface {
	Scan(root string) ([]media.SourceEntry, error)
}

type SourcesHandler struct {
	InputDir  string
	OutputDir string
	Scanner   SourceScanner
	Inspector PlaylistInspector
}

type sourcesErrorResponse struct {
	Error sourcesErrorDetail `json:"error"`
}

type sourcesErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Path    string `json:"path,omitempty"`
}

type resolveSourceRequest struct {
	SourceID string             `json:"sourceId"`
	RawText  string             `json:"rawText"`
	LogText  string             `json:"logText"`
	BDInfo   resolveBDInfoInput `json:"bdinfo"`
}

type resolveBDInfoInput struct {
	PlaylistName   string   `json:"playlistName"`
	DiscTitle      string   `json:"discTitle"`
	AudioLabels    []string `json:"audioLabels"`
	SubtitleLabels []string `json:"subtitleLabels"`
	RawText        string   `json:"rawText"`
}

type resolveSourceResponse struct {
	SourceID       string                  `json:"sourceId"`
	PlaylistName   string                  `json:"playlistName"`
	OutputDir      string                  `json:"outputDir"`
	Title          string                  `json:"title"`
	DVMergeEnabled bool                    `json:"dvMergeEnabled"`
	Video          resolveVideo            `json:"video"`
	Audio          []resolveTrack          `json:"audio"`
	Subtitles      []resolveTrack          `json:"subtitles"`
	MakeMKV        remux.MakeMKVTitleCache `json:"makemkv"`
	BDInfo         mediabdinfo.Parsed      `json:"bdinfo"`
}

type resolveVideo struct {
	Name       string `json:"name"`
	Codec      string `json:"codec"`
	Resolution string `json:"resolution"`
	HDRType    string `json:"hdrType,omitempty"`
}

type resolveTrack struct {
	ID          string `json:"id"`
	SourceIndex int    `json:"sourceIndex"`
	Name        string `json:"name"`
	Language    string `json:"language"`
	CodecLabel  string `json:"codecLabel,omitempty"`
	Selected    bool   `json:"selected"`
	Default     bool   `json:"default"`
	Forced      bool   `json:"forced,omitempty"`
}

type PlaylistInspector interface {
	Inspect(ctx context.Context, sourcePath, playlistPath string) (MakeMKVInspection, error)
}

type MakeMKVInspection struct {
	TitleID      int
	PlaylistName string
	Audio        []resolveTrack
	Subtitles    []resolveTrack
	Cache        remux.MakeMKVTitleCache
}

var playlistNamePattern = regexp.MustCompile(`(?i)^\d{5}\.MPLS$`)

const resolveSourceBodyLimit = 2 << 20

func NewSourcesHandler(inputDir, outputDir string, scanner SourceScanner, inspector PlaylistInspector) *SourcesHandler {
	if scanner == nil {
		scanner = media.NewScanner()
	}
	if inspector == nil {
		inspector = MakeMKVPlaylistInspector{}
	}
	return &SourcesHandler{
		InputDir:  inputDir,
		OutputDir: outputDir,
		Scanner:   scanner,
		Inspector: inspector,
	}
}

func (h *SourcesHandler) Scan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	h.writeScannedSources(w)
}

func (h *SourcesHandler) List(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	h.writeScannedSources(w)
}

func (h *SourcesHandler) Resolve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	pathSourceID := chi.URLParam(r, "id")
	if strings.TrimSpace(pathSourceID) == "" {
		log.Printf("resolve: missing source id in route")
		http.Error(w, "missing source id", http.StatusBadRequest)
		return
	}
	normalizedPathSourceID := normalizeSourceID(pathSourceID)

	var req resolveSourceRequest
	if !decodeJSONBodyLimited(w, r, resolveSourceBodyLimit, &req) {
		return
	}
	if normalizedBodySourceID := normalizeSourceID(req.SourceID); normalizedBodySourceID != "" && normalizedBodySourceID != normalizedPathSourceID {
		logResolveFailure(pathSourceID, req.BDInfo.PlaylistName, "source id mismatch bodySourceID=%s", req.SourceID)
		http.Error(w, "source id mismatch", http.StatusBadRequest)
		return
	}

	sources, err := h.Scanner.Scan(h.InputDir)
	if err != nil {
		logResolveFailure(pathSourceID, req.BDInfo.PlaylistName, "scan failed: %v", err)
		h.writeScanError(w, err)
		return
	}
	source, ok := findSourceByID(sources, normalizedPathSourceID)
	if !ok {
		logResolveFailure(pathSourceID, req.BDInfo.PlaylistName, "source not found")
		http.Error(w, "source not found", http.StatusNotFound)
		return
	}
	if !isPathWithinRoot(h.InputDir, source.Path) {
		logResolveFailure(pathSourceID, req.BDInfo.PlaylistName, "source path is outside input root path=%s inputRoot=%s", source.Path, h.InputDir)
		http.Error(w, "source path is outside input root", http.StatusBadRequest)
		return
	}
	sourcePath := source.Path
	switch source.Type {
	case media.SourceISO:
		// ISO sources are inspected directly through MakeMKV.
	case media.SourceBDMV:
		// already rooted at the BDMV source directory
	default:
		logResolveFailure(pathSourceID, req.BDInfo.PlaylistName, "unsupported source type=%s", source.Type)
		http.Error(w, "only bdmv and iso sources are supported", http.StatusBadRequest)
		return
	}

	rawBDInfo := req.BDInfo.RawText
	if strings.TrimSpace(rawBDInfo) == "" {
		rawBDInfo = req.RawText
	}
	if strings.TrimSpace(rawBDInfo) == "" {
		rawBDInfo = req.LogText
	}

	parsed, err := mediabdinfo.Parse(rawBDInfo)
	if err != nil {
		logResolveFailure(pathSourceID, req.BDInfo.PlaylistName, "bdinfo parse failed: %v", err)
		http.Error(w, bdinfoParseErrorMessage(err), http.StatusBadRequest)
		return
	}

	playlistName := strings.ToUpper(strings.TrimSpace(parsed.PlaylistName))
	if requested := strings.ToUpper(strings.TrimSpace(req.BDInfo.PlaylistName)); requested != "" && requested != playlistName {
		logResolveFailure(pathSourceID, playlistName, "bdinfo playlist mismatch requested=%s parsed=%s", requested, playlistName)
		http.Error(w, "bdinfo playlist mismatch", http.StatusBadRequest)
		return
	}
	playlistName = strings.ToUpper(filepath.Base(playlistName))
	if !playlistNamePattern.MatchString(playlistName) {
		logResolveFailure(pathSourceID, playlistName, "invalid playlist name")
		http.Error(w, "invalid playlist name", http.StatusBadRequest)
		return
	}
	playlistRef := playlistName
	if source.Type == media.SourceBDMV {
		playlistPath, err := findPlaylistFilePath(sourcePath, playlistName)
		if err != nil {
			log.Printf("resolve source=%s playlist=%s: playlist lookup failed: %v", sourcePath, playlistName, err)
			if errors.Is(err, os.ErrNotExist) {
				http.Error(w, "playlist does not exist in selected source", http.StatusBadRequest)
				return
			}
			http.Error(w, "failed to validate playlist", http.StatusInternalServerError)
			return
		}
		playlistRef = playlistPath
	}
	inspection, err := h.Inspector.Inspect(r.Context(), sourcePath, playlistRef)
	if err != nil {
		log.Printf(
			"resolve source=%s playlist=%s playlistRef=%s: playlist inspection failed: %v",
			sourcePath,
			playlistName,
			playlistRef,
			err,
		)
		http.Error(w, "failed to inspect playlist tracks", http.StatusInternalServerError)
		return
	}

	video := resolveVideo{
		Name:       "Main Video",
		Codec:      fallbackString(parsed.Video.Codec, "HEVC"),
		Resolution: fallbackString(parsed.Video.Resolution, "2160p"),
		HDRType:    parsed.Video.HDRType,
	}
	title := firstNonEmpty(req.BDInfo.DiscTitle, parsed.DiscTitle, source.Name)
	dvMergeEnabled := parsed.DVMergeEnabled || strings.Contains(strings.ToUpper(parsed.Video.HDRType), "DV")

	audioLabels := parsed.AudioLabels
	audioLanguages := parsed.AudioLanguages
	if hasNonEmptyLabels(req.BDInfo.AudioLabels) {
		audioLabels = req.BDInfo.AudioLabels
		if len(audioLanguages) != len(audioLabels) {
			audioLanguages = nil
		}
	}
	subtitleLabels := parsed.SubtitleLabels
	subtitleLanguages := parsed.SubtitleLanguages
	if hasNonEmptyLabels(req.BDInfo.SubtitleLabels) {
		subtitleLabels = req.BDInfo.SubtitleLabels
		if len(subtitleLanguages) != len(subtitleLabels) {
			subtitleLanguages = nil
		}
	}

	audio, audioMatched, audioMismatch := overlayResolveTrackNames(inspection.Audio, audioLabels, audioLanguages)
	if audioMismatch {
		log.Printf(
			"resolve sourceID=%s playlist=%s: audio track alignment mismatch makemkv=%d bdinfo=%d matched=%d",
			pathSourceID,
			playlistName,
			len(inspection.Audio),
			len(audioLabels),
			audioMatched,
		)
	}
	subtitles, subMatched, subMismatch := overlayResolveTrackNames(inspection.Subtitles, subtitleLabels, subtitleLanguages)
	if subMismatch {
		log.Printf(
			"resolve sourceID=%s playlist=%s: subtitle track alignment mismatch makemkv=%d bdinfo=%d matched=%d",
			pathSourceID,
			playlistName,
			len(inspection.Subtitles),
			len(subtitleLabels),
			subMatched,
		)
	}

	resolvedBDInfo := parsed
	resolvedBDInfo.PlaylistName = playlistName

	response := resolveSourceResponse{
		SourceID:       source.ID,
		PlaylistName:   playlistName,
		OutputDir:      fallbackString(h.OutputDir, "/remux"),
		Title:          title,
		DVMergeEnabled: dvMergeEnabled,
		Video:          video,
		Audio:          audio,
		Subtitles:      subtitles,
		MakeMKV:        buildResolveMakeMKVCache(inspection, playlistName),
		BDInfo:         resolvedBDInfo,
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		logResolveFailure(pathSourceID, playlistName, "failed to encode response: %v", err)
		http.Error(w, "failed to encode response", http.StatusInternalServerError)
	}
}

func bdinfoParseErrorMessage(err error) string {
	switch {
	case errors.Is(err, mediabdinfo.ErrNoRecognizedFields):
		return "no recognized bdinfo fields; please paste the full BDInfo output"
	case errors.Is(err, mediabdinfo.ErrMissingPlaylist):
		return "missing playlist name; please confirm the BDInfo text includes the playlist report"
	default:
		return err.Error()
	}
}

func logResolveFailure(sourceID, playlistName, format string, args ...any) {
	logArgs := append([]any{sourceID, strings.ToUpper(strings.TrimSpace(playlistName))}, args...)
	log.Printf("resolve sourceID=%s playlist=%s: "+format, logArgs...)
}

func (h *SourcesHandler) writeScannedSources(w http.ResponseWriter) {
	items, err := h.Scanner.Scan(h.InputDir)
	if err != nil {
		h.writeScanError(w, err)
		return
	}
	if items == nil {
		items = []media.SourceEntry{}
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(items); err != nil {
		http.Error(w, "failed to encode response", http.StatusInternalServerError)
	}
}

func (h *SourcesHandler) writeScanError(w http.ResponseWriter, err error) {
	response := sourcesErrorResponse{
		Error: sourcesErrorDetail{
			Code:    "scan_failed",
			Message: "failed to scan sources",
		},
	}

	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		response.Error.Path = pathErr.Path
	}

	switch {
	case errors.Is(err, os.ErrNotExist):
		response.Error.Code = "input_dir_not_found"
		response.Error.Message = "input directory does not exist"
		if response.Error.Path == "" {
			response.Error.Path = h.InputDir
		}
	case errors.Is(err, os.ErrPermission):
		response.Error.Code = "input_dir_unreadable"
		response.Error.Message = "input directory is not readable"
		if response.Error.Path == "" {
			response.Error.Path = h.InputDir
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusInternalServerError)
	_ = json.NewEncoder(w).Encode(response)
}

func findSourceByID(sources []media.SourceEntry, id string) (media.SourceEntry, bool) {
	normalizedID := normalizeSourceID(id)
	for _, source := range sources {
		if normalizeSourceID(source.ID) == normalizedID {
			return source, true
		}
	}
	return media.SourceEntry{}, false
}

func normalizeSourceID(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	decoded, err := url.PathUnescape(trimmed)
	if err != nil {
		return trimmed
	}
	return decoded
}

func findPlaylistFilePath(sourcePath, playlistName string) (string, error) {
	playlistDir := filepath.Join(sourcePath, "BDMV", "PLAYLIST")
	exactPath := filepath.Join(playlistDir, playlistName)
	if _, err := os.Stat(exactPath); err == nil {
		return exactPath, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	entries, err := os.ReadDir(playlistDir)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.EqualFold(entry.Name(), playlistName) {
			return filepath.Join(playlistDir, entry.Name()), nil
		}
	}
	return "", os.ErrNotExist
}

func hasNonEmptyLabels(labels []string) bool {
	for _, label := range labels {
		if strings.TrimSpace(label) != "" {
			return true
		}
	}
	return false
}

func fallbackString(value, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	return value
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	}
	return ""
}

const (
	defaultMakeMKVBinary       = "/opt/makemkv/bin/makemkvcon"
	defaultMakeMKVHomeDir      = "/config"
	primaryMakeMKVProfileName  = "MKV Maker Direct"
	fallbackMakeMKVProfileName = "Keep All But No Core"
)

type MakeMKVPlaylistInspector struct {
	Binary       string
	HomeDir      string
	ExpireDate   *time.Time
	dateOverride makemkv.CommandDateOverride
}

func (i MakeMKVPlaylistInspector) Inspect(ctx context.Context, sourcePath, playlistPath string) (MakeMKVInspection, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	trimmedPlaylist := strings.TrimSpace(playlistPath)
	if trimmedPlaylist == "" {
		return MakeMKVInspection{}, errors.New("playlist name is required")
	}
	playlistTarget := filepath.Base(trimmedPlaylist)

	binary := strings.TrimSpace(i.Binary)
	if binary == "" {
		binary = defaultMakeMKVBinary
	}
	homeDir := strings.TrimSpace(i.HomeDir)
	if homeDir == "" {
		homeDir = defaultMakeMKVHomeDir
	}
	override := i.dateOverride
	if !override.IsConfigured() {
		override = makemkv.NewCommandDateOverride(i.ExpireDate)
	}

	openPath, err := guiserver.ResolveOpenFilePath(sourcePath)
	if err != nil {
		return MakeMKVInspection{}, err
	}

	client, err := guiserver.Open(ctx, guiserver.Config{
		Binary:       binary,
		HomeDir:      homeDir,
		DateOverride: override,
	})
	if err != nil {
		return MakeMKVInspection{}, err
	}
	defer client.Close()

	if err := client.UpdateAvailableDrives(ctx, 0); err != nil {
		return MakeMKVInspection{}, fmt.Errorf("initialize makemkv drives: %w", err)
	}
	if err := client.SetSettingInt(ctx, guiserver.SettingAppExpertMode, 1); err != nil {
		return MakeMKVInspection{}, fmt.Errorf("enable makemkv expert mode: %w", err)
	}

	if err := client.OpenFile(ctx, openPath, 0); err != nil {
		return MakeMKVInspection{}, fmt.Errorf("open makemkv source %q: %w", openPath, err)
	}
	if err := selectInspectionProfile(ctx, client); err != nil {
		return MakeMKVInspection{}, err
	}

	_, title, err := guiserver.HydrateCollectionForPlaylist(ctx, client, playlistTarget)
	if err != nil {
		return MakeMKVInspection{}, err
	}

	audio, subtitles := guiserver.CollectVisibleTracks(title)
	if len(audio) == 0 && len(subtitles) == 0 {
		return MakeMKVInspection{}, errors.New("title does not contain usable tracks")
	}

	resolvedPlaylist := firstNonEmpty(normalizePlaylistName(title.SourceFileName), normalizePlaylistName(playlistTarget))
	inspection := MakeMKVInspection{
		TitleID:      title.Index,
		PlaylistName: resolvedPlaylist,
		Audio:        makeResolveTracks(audio, true, false),
		Subtitles:    makeResolveTracks(subtitles, false, true),
	}
	inspection.Cache = remux.MakeMKVTitleCache{
		PlaylistName: inspection.PlaylistName,
		TitleID:      inspection.TitleID,
	}
	return inspection, nil
}

func selectInspectionProfile(ctx context.Context, client *guiserver.Client) error {
	profiles, current, err := client.ListProfiles(ctx)
	if err != nil {
		return fmt.Errorf("list makemkv profiles: %w", err)
	}
	for _, target := range []string{primaryMakeMKVProfileName, fallbackMakeMKVProfileName} {
		if idx := findProfileIndex(profiles, target); idx >= 0 {
			if idx == current {
				return nil
			}
			if _, _, err := client.SetProfile(ctx, idx); err != nil {
				return fmt.Errorf("select makemkv profile %q: %w", target, err)
			}
			return nil
		}
	}
	log.Printf("makemkv guiserver: preferred profiles %q and %q not found (available=%v); continuing with active profile",
		primaryMakeMKVProfileName, fallbackMakeMKVProfileName, profiles)
	return nil
}

func findProfileIndex(profiles []string, target string) int {
	for i, name := range profiles {
		if strings.TrimSpace(name) == target {
			return i
		}
	}
	for i, name := range profiles {
		if strings.EqualFold(strings.TrimSpace(name), target) {
			return i
		}
	}
	return -1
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

func makeResolveTracks(tracks []guiserver.VisibleTrack, includeCodec, includeForced bool) []resolveTrack {
	resolved := make([]resolveTrack, 0, len(tracks))
	for _, track := range tracks {
		item := resolveTrack{
			ID:          track.ID,
			SourceIndex: track.SourceIndex,
			Name:        track.Name,
			Language:    track.Language,
			Selected:    track.Selected,
			Default:     track.Default,
		}
		if includeCodec {
			item.CodecLabel = track.CodecLabel
		}
		if includeForced {
			item.Forced = track.Forced
		}
		resolved = append(resolved, item)
	}
	return resolved
}

type trackAlignmentPair struct {
	baseIdx  int
	labelIdx int
}

func overlayResolveTrackNames(base []resolveTrack, labels []string, bdLanguages []string) ([]resolveTrack, int, bool) {
	tracks := append([]resolveTrack{}, base...)
	if len(tracks) == 0 || len(labels) == 0 {
		return tracks, 0, false
	}

	applyPair := func(baseIdx, labelIdx int) {
		if labelIdx >= 0 && labelIdx < len(labels) {
			if label := strings.TrimSpace(labels[labelIdx]); label != "" {
				tracks[baseIdx].Name = label
			}
		}
	}

	bdLangs := make([]string, len(labels))
	hasUsableBDLang := len(bdLanguages) == len(labels)
	if hasUsableBDLang {
		anyNonEmpty := false
		for i, lang := range bdLanguages {
			norm := canonicalTrackLanguage(lang)
			bdLangs[i] = norm
			if norm != "" {
				anyNonEmpty = true
			}
		}
		hasUsableBDLang = anyNonEmpty
	}

	if !hasUsableBDLang {
		if len(tracks) == len(labels) {
			for i := range tracks {
				applyPair(i, i)
			}
			return tracks, len(tracks), false
		}
		return tracks, 0, true
	}

	mkLangs := make([]string, len(tracks))
	for i, track := range tracks {
		mkLangs[i] = canonicalTrackLanguage(track.Language)
	}

	if len(tracks) == len(labels) {
		comparable := 0
		posMatches := 0
		for i := range tracks {
			if mkLangs[i] != "" && bdLangs[i] != "" {
				comparable++
				if mkLangs[i] == bdLangs[i] {
					posMatches++
				}
			}
		}
		if comparable == 0 || posMatches == comparable {
			for i := range tracks {
				applyPair(i, i)
			}
			return tracks, len(tracks), false
		}

		lcsPairs := alignTracksByLanguageLCS(mkLangs, bdLangs)
		if len(lcsPairs) > posMatches {
			for _, pair := range lcsPairs {
				applyPair(pair.baseIdx, pair.labelIdx)
			}
			return tracks, len(lcsPairs), true
		}
		if posMatches*2 >= comparable {
			for i := range tracks {
				applyPair(i, i)
			}
			return tracks, len(tracks), true
		}
		for _, pair := range lcsPairs {
			applyPair(pair.baseIdx, pair.labelIdx)
		}
		return tracks, len(lcsPairs), true
	}

	lcsPairs := alignTracksByLanguageLCS(mkLangs, bdLangs)
	for _, pair := range lcsPairs {
		applyPair(pair.baseIdx, pair.labelIdx)
	}
	return tracks, len(lcsPairs), true
}

func alignTracksByLanguageLCS(mkLangs, bdLangs []string) []trackAlignmentPair {
	m := len(mkLangs)
	n := len(bdLangs)
	if m == 0 || n == 0 {
		return nil
	}

	dp := make([][]int, m+1)
	for i := range dp {
		dp[i] = make([]int, n+1)
	}
	for i := m - 1; i >= 0; i-- {
		for j := n - 1; j >= 0; j-- {
			if mkLangs[i] != "" && mkLangs[i] == bdLangs[j] {
				dp[i][j] = 1 + dp[i+1][j+1]
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	pairs := make([]trackAlignmentPair, 0, dp[0][0])
	i, j := 0, 0
	for i < m && j < n {
		if mkLangs[i] != "" && mkLangs[i] == bdLangs[j] && dp[i][j] == 1+dp[i+1][j+1] {
			pairs = append(pairs, trackAlignmentPair{baseIdx: i, labelIdx: j})
			i++
			j++
			continue
		}
		if dp[i+1][j] >= dp[i][j+1] {
			i++
		} else {
			j++
		}
	}
	return pairs
}

func buildResolveMakeMKVCache(inspection MakeMKVInspection, playlistName string) remux.MakeMKVTitleCache {
	cache := inspection.Cache
	cache.PlaylistName = firstNonEmpty(cache.PlaylistName, inspection.PlaylistName, playlistName)
	cache.TitleID = inspection.TitleID
	return cache
}

func canonicalTrackLanguage(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)
	if lower == "und" || lower == "undetermined" || lower == "unknown" {
		return ""
	}
	if lower == "zh" || strings.HasPrefix(lower, "zh-") {
		return "chi"
	}

	tokens := languageTokens(strings.ToUpper(trimmed))
	switch {
	case strings.Contains(trimmed, "中"),
		strings.Contains(trimmed, "国"),
		strings.Contains(trimmed, "粤"),
		strings.Contains(trimmed, "普通话"),
		hasLanguageToken(tokens, "CHI", "ZHO", "ZH", "CHINESE", "MANDARIN", "CANTONESE"):
		return "chi"
	case strings.Contains(trimmed, "英"), hasLanguageToken(tokens, "ENG", "EN", "ENGLISH"):
		return "eng"
	case strings.Contains(trimmed, "日"), hasLanguageToken(tokens, "JPN", "JA", "JAPANESE"):
		return "jpn"
	case strings.Contains(trimmed, "韩"), strings.Contains(trimmed, "韓"), hasLanguageToken(tokens, "KOR", "KO", "KOREAN"):
		return "kor"
	case strings.Contains(trimmed, "法"), hasLanguageToken(tokens, "FRE", "FRA", "FR", "FRENCH", "FRANCAIS", "FRANÇAIS"):
		return "fre"
	case strings.Contains(trimmed, "德"), hasLanguageToken(tokens, "GER", "DEU", "DE", "GERMAN", "DEUTSCH"):
		return "ger"
	case strings.Contains(trimmed, "西"), hasLanguageToken(tokens, "SPA", "ES", "SPANISH", "ESPANOL", "ESPAÑOL"):
		return "spa"
	case strings.Contains(trimmed, "意"), hasLanguageToken(tokens, "ITA", "IT", "ITALIAN", "ITALIANO"):
		return "ita"
	case strings.Contains(trimmed, "葡"), hasLanguageToken(tokens, "POR", "PT", "PORTUGUESE", "PORTUGUES", "PORTUGUESA", "PORTUGUÊS"):
		return "por"
	case strings.Contains(trimmed, "俄"), hasLanguageToken(tokens, "RUS", "RU", "RUSSIAN", "РУССКИЙ"):
		return "rus"
	case hasLanguageToken(tokens, "DUT", "NLD", "NL", "DUTCH", "NEDERLANDS"):
		return "dut"
	case hasLanguageToken(tokens, "POL", "PL", "POLISH"):
		return "pol"
	case hasLanguageToken(tokens, "DAN", "DA", "DANISH"):
		return "dan"
	case hasLanguageToken(tokens, "FIN", "FI", "FINNISH"):
		return "fin"
	case hasLanguageToken(tokens, "NOR", "NO", "NOB", "NB", "NNO", "NN", "NORWEGIAN"):
		return "nor"
	case hasLanguageToken(tokens, "SWE", "SV", "SWEDISH"):
		return "swe"
	case hasLanguageToken(tokens, "CZE", "CES", "CS", "CZECH"):
		return "cze"
	case hasLanguageToken(tokens, "HUN", "HU", "HUNGARIAN"):
		return "hun"
	case hasLanguageToken(tokens, "THA", "TH", "THAI"):
		return "tha"
	case hasLanguageToken(tokens, "TUR", "TR", "TURKISH"):
		return "tur"
	case hasLanguageToken(tokens, "GRE", "ELL", "EL", "GREEK"):
		return "gre"
	case hasLanguageToken(tokens, "ARA", "AR", "ARABIC"):
		return "ara"
	case hasLanguageToken(tokens, "HEB", "HE", "HEBREW"):
		return "heb"
	case hasLanguageToken(tokens, "HIN", "HI", "HINDI"):
		return "hin"
	case hasLanguageToken(tokens, "IND", "ID", "INDONESIAN"):
		return "ind"
	case hasLanguageToken(tokens, "MAY", "MSA", "MS", "MALAY"):
		return "may"
	case hasLanguageToken(tokens, "VIE", "VI", "VIETNAMESE"):
		return "vie"
	case hasLanguageToken(tokens, "UKR", "UK", "UKRAINIAN"):
		return "ukr"
	case hasLanguageToken(tokens, "RUM", "RON", "RO", "ROMANIAN"):
		return "rum"
	case hasLanguageToken(tokens, "BUL", "BG", "BULGARIAN"):
		return "bul"
	case hasLanguageToken(tokens, "HRV", "HR", "CROATIAN"):
		return "hrv"
	case hasLanguageToken(tokens, "SRP", "SR", "SERBIAN"):
		return "srp"
	case hasLanguageToken(tokens, "SLO", "SLK", "SK", "SLOVAK"):
		return "slo"
	case hasLanguageToken(tokens, "SLV", "SL", "SLOVENIAN"):
		return "slv"
	case hasLanguageToken(tokens, "ICE", "ISL", "IS", "ICELANDIC"):
		return "ice"
	case hasLanguageToken(tokens, "CAT", "CA", "CATALAN"):
		return "cat"
	case hasLanguageToken(tokens, "EST", "ET", "ESTONIAN"):
		return "est"
	case hasLanguageToken(tokens, "LAV", "LV", "LATVIAN"):
		return "lav"
	case hasLanguageToken(tokens, "LIT", "LT", "LITHUANIAN"):
		return "lit"
	}

	if isASCIIAlpha3(lower) {
		return lower
	}
	return ""
}

func isASCIIAlpha3(value string) bool {
	if len(value) != 3 {
		return false
	}
	for i := 0; i < 3; i++ {
		if value[i] < 'a' || value[i] > 'z' {
			return false
		}
	}
	return true
}

func languageTokens(value string) map[string]struct{} {
	parts := strings.FieldsFunc(value, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	tokens := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		tokens[part] = struct{}{}
	}
	return tokens
}

func hasLanguageToken(tokens map[string]struct{}, candidates ...string) bool {
	for _, candidate := range candidates {
		if _, ok := tokens[candidate]; ok {
			return true
		}
	}
	return false
}
