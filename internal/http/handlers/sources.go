package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/guowanghushifu/mkv-maker/internal/http/apierror"
	"github.com/guowanghushifu/mkv-maker/internal/media"
	mediabdinfo "github.com/guowanghushifu/mkv-maker/internal/media/bdinfo"
	makemkv "github.com/guowanghushifu/mkv-maker/internal/media/makemkv"
	"github.com/guowanghushifu/mkv-maker/internal/media/makemkv/guiserver"
	"github.com/guowanghushifu/mkv-maker/internal/remux"
)

type SourceScanner interface {
	Scan(root string) ([]media.SourceEntry, error)
}

type SourceLookup interface {
	Lookup(root, id string) (media.SourceEntry, bool, error)
}

type ResolveGate interface {
	BeginResolve() (func(), error)
}

type SourcesHandler struct {
	InputDir    string
	OutputDir   string
	Scanner     SourceScanner
	Inspector   PlaylistInspector
	ResolveGate ResolveGate
	resolveMu   sync.Mutex
	resolving   bool
}

type resolveSourceRequest struct {
	SourceID string `json:"sourceId"`
	RawText  string `json:"rawText"`
}

type resolveDraft struct {
	SourceID       string         `json:"sourceId"`
	PlaylistName   string         `json:"playlistName"`
	OutputDir      string         `json:"outputDir"`
	Title          string         `json:"title"`
	DVMergeEnabled bool           `json:"dvMergeEnabled"`
	Video          resolveVideo   `json:"video"`
	Audio          []resolveTrack `json:"audio"`
	Subtitles      []resolveTrack `json:"subtitles"`
}

type ResolveWarning struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Params  map[string]string `json:"params,omitempty"`
}

type resolveSourceResponse struct {
	Draft    resolveDraft       `json:"draft"`
	BDInfo   mediabdinfo.Parsed `json:"bdinfo"`
	Warnings []ResolveWarning   `json:"warnings,omitempty"`
}

type resolveVideo struct {
	Name       string `json:"name"`
	Codec      string `json:"codec"`
	Resolution string `json:"resolution"`
	HDRType    string `json:"hdrType,omitempty"`
	DVProfile  string `json:"dvProfile,omitempty"`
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
	AngleCount   int
	Video        guiserver.VisibleVideo
	Audio        []resolveTrack
	Subtitles    []resolveTrack
}

var playlistNamePattern = regexp.MustCompile(`(?i)^\d{5}\.MPLS$`)

const (
	resolveSourceBodyLimit    = 2 << 20
	resolveSourceWriteTimeout = 5 * time.Minute
)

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
	// Extend the per-request write deadline because MakeMKV inspection of large ISOs can exceed 60s.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(resolveSourceWriteTimeout))

	var req resolveSourceRequest
	if !decodeJSONBodyLimited(w, r, resolveSourceBodyLimit, &req) {
		return
	}

	releaseResolve, err := h.beginResolve()
	if err != nil {
		switch {
		case errors.Is(err, remux.ErrTaskAlreadyRunning):
			logResolveFailure(req.SourceID, "", "rejected: remux task already running")
			apierror.Write(w, http.StatusConflict, "task_already_running", "task already running")
		case errors.Is(err, remux.ErrResolveInProgress):
			logResolveFailure(req.SourceID, "", "rejected: another source resolve is already in progress")
			apierror.Write(w, http.StatusConflict, "resolve_in_progress", "source resolve is already in progress")
		default:
			logResolveFailure(req.SourceID, "", "failed to acquire resolve gate: %v", err)
			apierror.Write(w, http.StatusInternalServerError, "resolve_unavailable", "failed to start source resolve")
		}
		return
	}
	defer releaseResolve()

	sourceID := strings.TrimSpace(req.SourceID)
	if sourceID == "" {
		log.Printf("resolve: missing source id in body")
		apierror.Write(w, http.StatusBadRequest, "missing_source_id", "missing source id")
		return
	}

	source, ok, err := resolveSourceEntry(h.Scanner, h.InputDir, sourceID)
	if err != nil {
		logResolveFailure(sourceID, "", "scan failed: %v", err)
		writeScanError(w, h.InputDir, err)
		return
	}
	if !ok {
		logResolveFailure(sourceID, "", "source not found")
		apierror.Write(w, http.StatusNotFound, "source_not_found", "source not found")
		return
	}
	if !isPathWithinRoot(h.InputDir, source.Path) {
		logResolveFailure(sourceID, "", "source path is outside input root path=%s inputRoot=%s", source.Path, h.InputDir)
		apierror.Write(w, http.StatusBadRequest, "invalid_source_path", "source path is outside input root")
		return
	}
	sourcePath := source.Path
	switch source.Type {
	case media.SourceISO:
		// ISO sources are inspected directly through MakeMKV.
	case media.SourceBDMV:
		// already rooted at the BDMV source directory
	default:
		logResolveFailure(sourceID, "", "unsupported source type=%s", source.Type)
		apierror.Write(w, http.StatusBadRequest, "unsupported_source_type", "only bdmv and iso sources are supported")
		return
	}

	parsed, err := mediabdinfo.Parse(req.RawText)
	if err != nil {
		logResolveFailure(sourceID, "", "bdinfo parse failed: %v", err)
		apierror.Write(w, http.StatusBadRequest, "invalid_bdinfo", bdinfoParseErrorMessage(err))
		return
	}

	playlistName := strings.ToUpper(strings.TrimSpace(parsed.PlaylistName))
	if strings.ContainsAny(playlistName, "/\\") || !playlistNamePattern.MatchString(playlistName) {
		logResolveFailure(sourceID, playlistName, "invalid playlist name")
		apierror.Write(w, http.StatusBadRequest, "invalid_playlist_name", "invalid playlist name")
		return
	}
	playlistRef := playlistName
	if source.Type == media.SourceBDMV {
		playlistPath, err := findPlaylistFilePath(sourcePath, playlistName)
		if err != nil {
			log.Printf("resolve source=%s playlist=%s: playlist lookup failed: %v", sourcePath, playlistName, err)
			if errors.Is(err, os.ErrNotExist) {
				apierror.Write(w, http.StatusBadRequest, "playlist_not_found", "playlist does not exist in selected source")
				return
			}
			apierror.Write(w, http.StatusInternalServerError, "playlist_validation_failed", "failed to validate playlist")
			return
		}
		if !isPathWithinRoot(h.InputDir, playlistPath) {
			logResolveFailure(sourceID, playlistName, "playlist path is outside input root path=%s inputRoot=%s", playlistPath, h.InputDir)
			apierror.Write(w, http.StatusBadRequest, "invalid_source_path", "playlist path is outside input root")
			return
		}
		if openPath, openErr := guiserver.ResolveOpenFilePath(sourcePath); openErr == nil && !isPathWithinRoot(h.InputDir, openPath) {
			logResolveFailure(sourceID, playlistName, "source open path is outside input root path=%s inputRoot=%s", openPath, h.InputDir)
			apierror.Write(w, http.StatusBadRequest, "invalid_source_path", "source open path is outside input root")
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
		apierror.Write(w, http.StatusInternalServerError, "playlist_inspect_failed", fmt.Sprintf("failed to inspect playlist tracks: %v", err))
		return
	}

	video := resolveVideo{
		Codec:      firstNonEmpty(parsed.Video.Codec, canonicalVideoCodec(inspection.Video.Codec), inspection.Video.Codec, "HEVC"),
		Resolution: firstNonEmpty(parsed.Video.Resolution, normalizeInspectedResolution(inspection.Video.Resolution), "2160p"),
		HDRType:    parsed.Video.HDRType,
	}
	title := firstNonEmpty(parsed.DiscTitle, mediabdinfo.ExtractMovieTitle(source.Name))
	bdHasDV := parsed.DVMergeEnabled || strings.Contains(strings.ToUpper(parsed.Video.HDRType), "DV")
	dvMergeEnabled := bdHasDV

	var warnings []ResolveWarning
	if inspection.AngleCount > 1 {
		warnings = append(warnings, ResolveWarning{
			Code:    "multi_angle_playlist",
			Message: fmt.Sprintf("playlist %s matched %d angle titles in MakeMKV; using title %d", playlistName, inspection.AngleCount, inspection.TitleID),
			Params: map[string]string{
				"playlist": playlistName,
				"count":    strconv.Itoa(inspection.AngleCount),
				"titleId":  strconv.Itoa(inspection.TitleID),
			},
		})
	}
	if mkCodec := canonicalVideoCodec(inspection.Video.Codec); mkCodec != "" && parsed.Video.Codec != "" {
		if bdCodec := canonicalVideoCodec(parsed.Video.Codec); bdCodec != "" && mkCodec != bdCodec {
			warnings = append(warnings, ResolveWarning{
				Code:    "video_codec_mismatch",
				Message: fmt.Sprintf("video codec differs between BDInfo (%s) and MakeMKV (%s)", parsed.Video.Codec, inspection.Video.Codec),
				Params: map[string]string{
					"bdinfo":  parsed.Video.Codec,
					"makemkv": inspection.Video.Codec,
				},
			})
		}
	}
	if mkHeight := extractResolutionHeight(inspection.Video.Resolution); mkHeight > 0 && parsed.Video.Resolution != "" {
		if bdHeight := extractResolutionHeight(parsed.Video.Resolution); bdHeight > 0 && mkHeight != bdHeight {
			warnings = append(warnings, ResolveWarning{
				Code:    "video_resolution_mismatch",
				Message: fmt.Sprintf("video resolution differs between BDInfo (%s) and MakeMKV (%s)", parsed.Video.Resolution, inspection.Video.Resolution),
				Params: map[string]string{
					"bdinfo":  parsed.Video.Resolution,
					"makemkv": inspection.Video.Resolution,
				},
			})
		}
	}
	mkHasDV := inspection.Video.DolbyVision || strings.TrimSpace(inspection.Video.DVProfile) != ""
	hasInspectedVideo := inspection.Video.Codec != "" || inspection.Video.Resolution != "" || mkHasDV
	if hasInspectedVideo && mkHasDV != bdHasDV {
		if mkHasDV && !bdHasDV {
			dvMergeEnabled = true
			if strings.TrimSpace(video.HDRType) == "" {
				video.HDRType = "DV.HDR"
			} else if !strings.Contains(strings.ToUpper(video.HDRType), "DV") {
				video.HDRType = "DV." + strings.TrimSpace(video.HDRType)
			}
			warnings = append(warnings, ResolveWarning{
				Code:    "video_dv_mismatch",
				Message: "MakeMKV detected Dolby Vision stream even though BDInfo text did not report Dolby Vision; enabled Dolby Vision merge",
				Params:  map[string]string{"source": "makemkv"},
			})
		} else {
			warnings = append(warnings, ResolveWarning{
				Code:    "video_dv_mismatch",
				Message: "BDInfo reported Dolby Vision, but MakeMKV did not detect a Dolby Vision stream in this playlist",
				Params:  map[string]string{"source": "bdinfo"},
			})
		}
	}
	if mkProfile := strings.TrimSpace(inspection.Video.DVProfile); mkProfile != "" {
		video.DVProfile = mkProfile
	} else if !hasInspectedVideo || mkHasDV {
		video.DVProfile = strings.TrimSpace(parsed.Video.DVProfile)
	}
	video.Name = fallbackString(
		media.FormatVideoSourceAttributes(video.Codec, video.Resolution, video.HDRType, video.DVProfile),
		"Main Video",
	)

	audio, audioMatched, audioMismatch := overlayAudioTrackNames(inspection.Audio, parsed.AudioLabels, parsed.AudioLanguages, parsed.AudioCodecs, parsed.AudioChannels)
	if audioMismatch {
		log.Printf(
			"resolve sourceID=%s playlist=%s: audio track alignment mismatch makemkv=%d bdinfo=%d matched=%d",
			sourceID,
			playlistName,
			len(inspection.Audio),
			len(parsed.AudioLabels),
			audioMatched,
		)
		warnings = append(warnings, ResolveWarning{
			Code:    "audio_alignment_mismatch",
			Message: fmt.Sprintf("audio track count/language mismatch between MakeMKV (%d) and BDInfo (%d); matched %d tracks", len(inspection.Audio), len(parsed.AudioLabels), audioMatched),
			Params: map[string]string{
				"makemkv": strconv.Itoa(len(inspection.Audio)),
				"bdinfo":  strconv.Itoa(len(parsed.AudioLabels)),
				"matched": strconv.Itoa(audioMatched),
			},
		})
	}
	subtitles, subMatched, subMismatch := overlayResolveTrackNames(inspection.Subtitles, parsed.SubtitleLabels, parsed.SubtitleLanguages)
	if subMismatch {
		log.Printf(
			"resolve sourceID=%s playlist=%s: subtitle track alignment mismatch makemkv=%d bdinfo=%d matched=%d",
			sourceID,
			playlistName,
			len(inspection.Subtitles),
			len(parsed.SubtitleLabels),
			subMatched,
		)
		warnings = append(warnings, ResolveWarning{
			Code:    "subtitle_alignment_mismatch",
			Message: fmt.Sprintf("subtitle track count/language mismatch between MakeMKV (%d) and BDInfo (%d); matched %d tracks", len(inspection.Subtitles), len(parsed.SubtitleLabels), subMatched),
			Params: map[string]string{
				"makemkv": strconv.Itoa(len(inspection.Subtitles)),
				"bdinfo":  strconv.Itoa(len(parsed.SubtitleLabels)),
				"matched": strconv.Itoa(subMatched),
			},
		})
	}

	resolvedBDInfo := parsed
	resolvedBDInfo.PlaylistName = playlistName
	resolvedBDInfo.DVMergeEnabled = dvMergeEnabled
	resolvedBDInfo.Video.HDRType = video.HDRType
	resolvedBDInfo.Video.DVProfile = video.DVProfile
	resolvedBDInfo.Video.Name = video.Name

	response := resolveSourceResponse{
		Draft: resolveDraft{
			SourceID:       source.ID,
			PlaylistName:   playlistName,
			OutputDir:      fallbackString(h.OutputDir, "/remux"),
			Title:          title,
			DVMergeEnabled: dvMergeEnabled,
			Video:          video,
			Audio:          audio,
			Subtitles:      subtitles,
		},
		BDInfo:   resolvedBDInfo,
		Warnings: warnings,
	}

	encoded, err := json.Marshal(response)
	if err != nil {
		logResolveFailure(sourceID, playlistName, "failed to encode response: %v", err)
		apierror.Write(w, http.StatusInternalServerError, "encode_failed", "failed to encode response")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(encoded)
}

func (h *SourcesHandler) beginResolve() (func(), error) {
	if h.ResolveGate != nil {
		return h.ResolveGate.BeginResolve()
	}

	h.resolveMu.Lock()
	defer h.resolveMu.Unlock()
	if h.resolving {
		return nil, remux.ErrResolveInProgress
	}
	h.resolving = true

	var once sync.Once
	return func() {
		once.Do(func() {
			h.resolveMu.Lock()
			h.resolving = false
			h.resolveMu.Unlock()
		})
	}, nil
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
		writeScanError(w, h.InputDir, err)
		return
	}
	if items == nil {
		items = []media.SourceEntry{}
	}

	encoded, err := json.Marshal(items)
	if err != nil {
		apierror.Write(w, http.StatusInternalServerError, "encode_failed", "failed to encode response")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(encoded)
}

func writeScanError(w http.ResponseWriter, inputDir string, err error) {
	code := "scan_failed"
	message := "failed to scan sources"
	path := ""

	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		path = pathErr.Path
	}

	switch {
	case errors.Is(err, os.ErrNotExist):
		code = "input_dir_not_found"
		message = "input directory does not exist"
		if path == "" {
			path = inputDir
		}
	case errors.Is(err, os.ErrPermission):
		code = "input_dir_unreadable"
		message = "input directory is not readable"
		if path == "" {
			path = inputDir
		}
	}

	apierror.WriteWithPath(w, http.StatusInternalServerError, code, message, path)
}

func resolveSourceEntry(scanner SourceScanner, inputDir, sourceID string) (media.SourceEntry, bool, error) {
	if lookup, ok := scanner.(SourceLookup); ok {
		return lookup.Lookup(inputDir, sourceID)
	}
	sources, err := scanner.Scan(inputDir)
	if err != nil {
		return media.SourceEntry{}, false, err
	}
	source, ok := findSourceByID(sources, sourceID)
	return source, ok, nil
}

func findSourceByID(sources []media.SourceEntry, id string) (media.SourceEntry, bool) {
	targetID := strings.TrimSpace(id)
	for _, source := range sources {
		if strings.TrimSpace(source.ID) == targetID {
			return source, true
		}
	}
	return media.SourceEntry{}, false
}

func findPlaylistFilePath(sourcePath, playlistName string) (string, error) {
	bdmvDir := sourcePath
	if !strings.EqualFold(filepath.Base(sourcePath), "BDMV") {
		resolvedBDMV, err := findChildDirCaseInsensitive(sourcePath, "BDMV")
		if err != nil {
			return "", err
		}
		bdmvDir = resolvedBDMV
	}

	playlistDir, err := findChildDirCaseInsensitive(bdmvDir, "PLAYLIST")
	if err != nil {
		return "", err
	}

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

func findChildDirCaseInsensitive(parent, target string) (string, error) {
	exact := filepath.Join(parent, target)
	if info, err := os.Stat(exact); err == nil && info.IsDir() {
		return exact, nil
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	entries, err := os.ReadDir(parent)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.IsDir() && strings.EqualFold(entry.Name(), target) {
			return filepath.Join(parent, entry.Name()), nil
		}
	}
	return "", os.ErrNotExist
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
	InputDir     string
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

	var (
		openPath string
		err      error
	)
	if strings.TrimSpace(i.InputDir) != "" {
		openPath, err = guiserver.ResolveOpenFilePathWithinRoot(i.InputDir, sourcePath)
	} else {
		openPath, err = guiserver.ResolveOpenFilePath(sourcePath)
	}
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
	if err := client.SetSettingInt(ctx, guiserver.SettingDvdMinimumTitleLength, 0); err != nil {
		return MakeMKVInspection{}, fmt.Errorf("set makemkv minimum title length: %w", err)
	}

	if err := client.OpenFile(ctx, openPath, 0); err != nil {
		return MakeMKVInspection{}, fmt.Errorf("open makemkv source %q: %w", openPath, err)
	}
	if err := selectInspectionProfile(ctx, client); err != nil {
		return MakeMKVInspection{}, err
	}

	_, title, matchCount, err := guiserver.HydrateCollectionForPlaylistDetailed(ctx, client, playlistTarget)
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
		AngleCount:   matchCount,
		Video:        guiserver.CollectVisibleVideo(title),
		Audio:        makeResolveTracks(audio, true, false),
		Subtitles:    makeResolveTracks(subtitles, false, true),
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
	return overlayTrackNamesWithMeta(base, labels, bdLanguages, nil, nil)
}

func overlayAudioTrackNames(base []resolveTrack, labels, bdLanguages, bdCodecs, bdChannels []string) ([]resolveTrack, int, bool) {
	return overlayTrackNamesWithMeta(base, labels, bdLanguages, bdCodecs, bdChannels)
}

func overlayTrackNamesWithMeta(base []resolveTrack, labels, bdLanguages, bdCodecs, bdChannels []string) ([]resolveTrack, int, bool) {
	tracks := make([]resolveTrack, len(base))
	copy(tracks, base)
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

		pairs := alignTracksWeighted(tracks, mkLangs, bdLangs, bdCodecs, bdChannels)
		for _, pair := range pairs {
			applyPair(pair.baseIdx, pair.labelIdx)
		}
		return tracks, len(pairs), true
	}

	pairs := alignTracksWeighted(tracks, mkLangs, bdLangs, bdCodecs, bdChannels)
	for _, pair := range pairs {
		applyPair(pair.baseIdx, pair.labelIdx)
	}
	return tracks, len(pairs), true
}

func alignTracksWeighted(tracks []resolveTrack, mkLangs, bdLangs, bdCodecs, bdChannels []string) []trackAlignmentPair {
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
			best := dp[i+1][j]
			if dp[i][j+1] > best {
				best = dp[i][j+1]
			}
			if score, ok := pairAlignmentScore(tracks[i], mkLangs[i], bdLangs[j], sliceAt(bdCodecs, j), sliceAt(bdChannels, j)); ok {
				candidate := score + dp[i+1][j+1]
				if candidate > best {
					best = candidate
				}
			}
			dp[i][j] = best
		}
	}

	pairs := make([]trackAlignmentPair, 0, min(m, n))
	i, j := 0, 0
	for i < m && j < n {
		if score, ok := pairAlignmentScore(tracks[i], mkLangs[i], bdLangs[j], sliceAt(bdCodecs, j), sliceAt(bdChannels, j)); ok {
			if dp[i][j] == score+dp[i+1][j+1] {
				pairs = append(pairs, trackAlignmentPair{baseIdx: i, labelIdx: j})
				i++
				j++
				continue
			}
		}
		if dp[i+1][j] >= dp[i][j+1] {
			i++
		} else {
			j++
		}
	}
	return pairs
}

func pairAlignmentScore(track resolveTrack, mkLang, bdLang, bdCodec, bdChannel string) (int, bool) {
	if mkLang == "" || bdLang == "" || mkLang != bdLang {
		return 0, false
	}
	score := 100
	mkCodec, mkCh := splitMakeMKVCodecLabel(track.CodecLabel)
	canonMKCodec := canonicalAudioCodecForAlign(mkCodec)
	canonBDCodec := canonicalAudioCodecForAlign(bdCodec)
	if canonMKCodec != "" && canonBDCodec != "" {
		if canonMKCodec == canonBDCodec {
			score += 20
		} else {
			score -= 5
		}
	}
	if mkCh != "" && bdChannel != "" {
		if mkCh == bdChannel {
			score += 10
		} else {
			score -= 2
		}
	}
	return score, true
}

func splitMakeMKVCodecLabel(label string) (string, string) {
	trimmed := strings.TrimSpace(label)
	if trimmed == "" {
		return "", ""
	}
	for _, ch := range []string{"7.1", "6.1", "5.1", "2.1", "2.0", "1.0"} {
		suffix := "." + ch
		if strings.HasSuffix(trimmed, suffix) {
			return strings.TrimSuffix(trimmed, suffix), ch
		}
	}
	return trimmed, ""
}

func canonicalAudioCodecForAlign(value string) string {
	upper := strings.ToUpper(strings.TrimSpace(value))
	upper = strings.TrimSuffix(upper, ".ATMOS")
	switch {
	case upper == "":
		return ""
	case strings.Contains(upper, "TRUEHD"):
		return "TRUEHD"
	case strings.Contains(upper, "DDP"), strings.Contains(upper, "E-AC3"), strings.Contains(upper, "EAC3"), strings.Contains(upper, "DD+"):
		return "DDP"
	case upper == "DD" || strings.Contains(upper, "AC3") || strings.Contains(upper, "AC-3"):
		return "DD"
	case strings.Contains(upper, "DTS-HD.MA"), strings.Contains(upper, "DTS-HD MA"), strings.Contains(upper, "DTS-X"), strings.Contains(upper, "DTS:X"):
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
		return upper
	}
}

func sliceAt(items []string, idx int) string {
	if idx < 0 || idx >= len(items) {
		return ""
	}
	return items[idx]
}

var (
	resolutionWxHPattern      = regexp.MustCompile(`(?i)\d+\s*[x×]\s*(\d+)`)
	resolutionHeightPattern   = regexp.MustCompile(`(?i)(\d{3,4})\s*[pi]?`)
	exactResolutionTagPattern = regexp.MustCompile(`(?i)^\d{3,4}[pi]$`)
)

func normalizeInspectedResolution(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	if exactResolutionTagPattern.MatchString(trimmed) {
		return strings.ToLower(trimmed)
	}
	if height := extractResolutionHeight(trimmed); height > 0 {
		return strconv.Itoa(height) + "p"
	}
	return ""
}

func extractResolutionHeight(value string) int {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return 0
	}
	if match := resolutionWxHPattern.FindStringSubmatch(trimmed); len(match) == 2 {
		if h, err := strconv.Atoi(match[1]); err == nil {
			return h
		}
	}
	lower := strings.ToLower(trimmed)
	if lower == "4k" || strings.Contains(lower, "uhd") {
		return 2160
	}
	if match := resolutionHeightPattern.FindStringSubmatch(trimmed); len(match) == 2 {
		if h, err := strconv.Atoi(match[1]); err == nil {
			return h
		}
	}
	return 0
}

func canonicalVideoCodec(value string) string {
	upper := strings.ToUpper(strings.TrimSpace(value))
	switch {
	case upper == "":
		return ""
	case strings.Contains(upper, "HEVC"), strings.Contains(upper, "H.265"), strings.Contains(upper, "H265"), strings.Contains(upper, "MPEGH"), strings.Contains(upper, "MPEG-H"):
		return "HEVC"
	case strings.Contains(upper, "AVC"), strings.Contains(upper, "H.264"), strings.Contains(upper, "H264"), strings.Contains(upper, "MPEG-4"), strings.Contains(upper, "MPEG4"):
		return "AVC"
	case strings.Contains(upper, "VC-1"), strings.Contains(upper, "VC1"), strings.Contains(upper, "WVC1"):
		return "VC-1"
	case strings.Contains(upper, "MPEG-2"), strings.Contains(upper, "MPEG2"):
		return "MPEG-2"
	default:
		return upper
	}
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
