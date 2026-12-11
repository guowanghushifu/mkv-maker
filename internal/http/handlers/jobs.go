package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/guowanghushifu/mkv-maker/internal/http/apierror"
	"github.com/guowanghushifu/mkv-maker/internal/media"
	"github.com/guowanghushifu/mkv-maker/internal/media/makemkv/guiserver"
	"github.com/guowanghushifu/mkv-maker/internal/remux"
)

type JobsHandler struct {
	Tasks     tasksManager
	InputDir  string
	OutputDir string
	Scanner   SourceScanner
}

type tasksManager interface {
	Start(req remux.StartRequest) (remux.Task, error)
	CurrentSnapshot(logJobID string, logOffset int) (remux.CurrentSnapshot, error)
	StopCurrent() error
}

type createJobRequest struct {
	SourceID       string          `json:"sourceId"`
	PlaylistName   string          `json:"playlistName"`
	OutputFilename string          `json:"outputFilename"`
	Overwrite      bool            `json:"overwrite,omitempty"`
	Title          string          `json:"title"`
	Video          jobVideoRequest `json:"video"`
	Audio          []jobTrackInput `json:"audio"`
	Subtitles      []jobTrackInput `json:"subtitles"`
}

type jobVideoRequest struct {
	Name       string `json:"name"`
	Resolution string `json:"resolution"`
	Codec      string `json:"codec"`
	HDRType    string `json:"hdrType,omitempty"`
	DVProfile  string `json:"dvProfile,omitempty"`
}

type jobTrackInput struct {
	ID          string `json:"id"`
	SourceIndex int    `json:"sourceIndex"`
	Name        string `json:"name"`
	Language    string `json:"language"`
	CodecLabel  string `json:"codecLabel,omitempty"`
	Default     bool   `json:"default"`
	Selected    bool   `json:"selected"`
	Forced      bool   `json:"forced,omitempty"`
}

const createJobBodyLimit = 2 << 20

func NewJobsHandler(tasks tasksManager, inputDir, outputDir string, scanner SourceScanner) *JobsHandler {
	if scanner == nil {
		scanner = media.NewScanner()
	}
	return &JobsHandler{
		Tasks:     tasks,
		InputDir:  strings.TrimSpace(inputDir),
		OutputDir: strings.TrimSpace(outputDir),
		Scanner:   scanner,
	}
}

func (h *JobsHandler) Create(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	if h.Tasks == nil {
		apierror.Write(w, http.StatusInternalServerError, "jobs_not_configured", "jobs service is not configured")
		return
	}
	if h.Scanner == nil {
		apierror.Write(w, http.StatusInternalServerError, "jobs_scanner_not_configured", "jobs source scanner is not configured")
		return
	}

	var req createJobRequest
	if !decodeJSONBodyLimited(w, r, createJobBodyLimit, &req) {
		return
	}

	sourceID := strings.TrimSpace(req.SourceID)
	if sourceID == "" {
		apierror.Write(w, http.StatusBadRequest, "missing_source_id", "missing source id")
		return
	}

	playlistName := strings.ToUpper(strings.TrimSpace(req.PlaylistName))
	if playlistName == "" {
		apierror.Write(w, http.StatusBadRequest, "missing_playlist_name", "missing playlist name")
		return
	}
	if strings.ContainsAny(playlistName, "/\\") || !playlistNamePattern.MatchString(playlistName) {
		apierror.Write(w, http.StatusBadRequest, "invalid_playlist_name", "invalid playlist name")
		return
	}

	outputFilename := strings.TrimSpace(req.OutputFilename)
	if outputFilename == "" {
		apierror.Write(w, http.StatusBadRequest, "missing_output_filename", "missing output filename")
		return
	}
	if err := validateOutputFilename(outputFilename); err != nil {
		apierror.Write(w, http.StatusBadRequest, "invalid_output_filename", err.Error())
		return
	}
	outputPath := filepath.Join(h.OutputDir, outputFilename)
	if err := validateNewOutputPathWithinRoot(h.OutputDir, outputPath, req.Overwrite); err != nil {
		if errors.Is(err, errOutputFileExists) {
			apierror.WriteWithPath(w, http.StatusConflict, "output_file_exists", "output file already exists", outputPath)
			return
		}
		apierror.Write(w, http.StatusBadRequest, "invalid_output_path", err.Error())
		return
	}

	seenAudio := make(map[int]struct{}, len(req.Audio))
	for _, track := range req.Audio {
		if !track.Selected {
			continue
		}
		if track.SourceIndex < 0 {
			apierror.Write(w, http.StatusBadRequest, "invalid_track_index", "audio sourceIndex must be non-negative")
			return
		}
		if _, dup := seenAudio[track.SourceIndex]; dup {
			apierror.Write(w, http.StatusBadRequest, "invalid_track_index", "duplicate selected audio sourceIndex")
			return
		}
		seenAudio[track.SourceIndex] = struct{}{}
	}
	seenSubtitles := make(map[int]struct{}, len(req.Subtitles))
	for _, track := range req.Subtitles {
		if !track.Selected {
			continue
		}
		if track.SourceIndex < 0 {
			apierror.Write(w, http.StatusBadRequest, "invalid_track_index", "subtitle sourceIndex must be non-negative")
			return
		}
		if _, dup := seenSubtitles[track.SourceIndex]; dup {
			apierror.Write(w, http.StatusBadRequest, "invalid_track_index", "duplicate selected subtitle sourceIndex")
			return
		}
		seenSubtitles[track.SourceIndex] = struct{}{}
	}

	source, ok, err := resolveSourceEntry(h.Scanner, h.InputDir, sourceID)
	if err != nil {
		writeScanError(w, h.InputDir, err)
		return
	}
	if !ok {
		apierror.Write(w, http.StatusNotFound, "source_not_found", "source not found")
		return
	}
	if !isPathWithinRoot(h.InputDir, source.Path) {
		apierror.Write(w, http.StatusBadRequest, "invalid_source_path", "source path is outside input root")
		return
	}
	if source.Type != media.SourceBDMV && source.Type != media.SourceISO {
		apierror.Write(w, http.StatusBadRequest, "unsupported_source_type", "only bdmv and iso sources are supported")
		return
	}
	if _, err := os.Stat(source.Path); err != nil {
		apierror.Write(w, http.StatusBadRequest, "source_not_accessible", "source path does not exist")
		return
	}

	draftSourcePath := source.Path
	makeMKVSourcePath := source.Path
	if source.Type == media.SourceBDMV {
		playlistRoot := source.Path
		if strings.EqualFold(filepath.Base(playlistRoot), "BDMV") {
			playlistRoot = filepath.Dir(playlistRoot)
		}
		playlistPath, err := findPlaylistFilePath(playlistRoot, playlistName)
		if err != nil {
			apierror.Write(w, http.StatusBadRequest, "playlist_not_found", "playlist does not exist in selected source")
			return
		}
		if !isPathWithinRoot(h.InputDir, playlistPath) {
			apierror.Write(w, http.StatusBadRequest, "invalid_source_path", "playlist path is outside input root")
			return
		}
		if openPath, openErr := guiserver.ResolveOpenFilePath(source.Path); openErr == nil && !isPathWithinRoot(h.InputDir, openPath) {
			apierror.Write(w, http.StatusBadRequest, "invalid_source_path", "source open path is outside input root")
			return
		}
		draftSourcePath = playlistPath
	}

	audioTracks := make([]remux.AudioTrack, 0, len(req.Audio))
	for _, track := range req.Audio {
		audioTracks = append(audioTracks, remux.AudioTrack{
			ID:          track.ID,
			SourceIndex: track.SourceIndex,
			Name:        track.Name,
			Language:    track.Language,
			CodecLabel:  track.CodecLabel,
			Default:     track.Default,
			Selected:    track.Selected,
		})
	}
	subtitleTracks := make([]remux.SubtitleTrack, 0, len(req.Subtitles))
	for _, track := range req.Subtitles {
		subtitleTracks = append(subtitleTracks, remux.SubtitleTrack{
			ID:          track.ID,
			SourceIndex: track.SourceIndex,
			Name:        track.Name,
			Language:    track.Language,
			Default:     track.Default,
			Selected:    track.Selected,
			Forced:      track.Forced,
		})
	}

	draft := remux.Draft{
		Title:             strings.TrimSpace(req.Title),
		SourcePath:        draftSourcePath,
		MakeMKVSourcePath: makeMKVSourcePath,
		Playlist:          playlistName,
		OutputPath:        outputPath,
		Video: remux.VideoTrack{
			Name:       req.Video.Name,
			Resolution: req.Video.Resolution,
			Codec:      req.Video.Codec,
			HDRType:    req.Video.HDRType,
			DVProfile:  req.Video.DVProfile,
		},
		Audio:     audioTracks,
		Subtitles: subtitleTracks,
	}

	startRequest := remux.StartRequest{
		SourceID:     source.ID,
		SourceType:   string(source.Type),
		SourceName:   source.Name,
		OutputName:   outputFilename,
		OutputPath:   outputPath,
		PlaylistName: playlistName,
		Draft:        &draft,
	}

	task, err := h.Tasks.Start(startRequest)
	if err != nil {
		switch {
		case errors.Is(err, remux.ErrTaskAlreadyRunning):
			apierror.Write(w, http.StatusConflict, "task_already_running", "task already running")
		case errors.Is(err, remux.ErrResolveInProgress):
			apierror.Write(w, http.StatusConflict, "resolve_in_progress", "source resolve is already in progress")
		case errors.Is(err, remux.ErrInvalidDraft):
			apierror.Write(w, http.StatusBadRequest, "invalid_job_request", err.Error())
		default:
			apierror.Write(w, http.StatusInternalServerError, "job_start_failed", "failed to create job")
		}
		return
	}

	encoded, err := json.Marshal(task)
	if err != nil {
		apierror.Write(w, http.StatusInternalServerError, "encode_failed", "failed to encode response")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_, _ = w.Write(encoded)
}

func validateOutputFilename(name string) error {
	if name == "" || name == "." || name == ".." {
		return errors.New("invalid output filename")
	}
	if strings.ContainsAny(name, "/\\\x00:*?\"<>|") || filepath.Base(name) != name {
		return errors.New("invalid output filename")
	}
	if strings.HasSuffix(name, " ") || strings.HasSuffix(name, ".") {
		return errors.New("invalid output filename")
	}
	ext := filepath.Ext(name)
	if !strings.EqualFold(ext, ".mkv") || len(strings.TrimSuffix(name, ext)) == 0 {
		return errors.New("output filename must end with .mkv")
	}
	return nil
}

func (h *JobsHandler) Current(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if h.Tasks == nil {
		apierror.Write(w, http.StatusInternalServerError, "jobs_not_configured", "jobs service is not configured")
		return
	}

	logOffset := 0
	if rawOffset := strings.TrimSpace(r.URL.Query().Get("logOffset")); rawOffset != "" {
		parsed, err := strconv.Atoi(rawOffset)
		if err != nil || parsed < 0 {
			apierror.Write(w, http.StatusBadRequest, "invalid_log_offset", "invalid log offset")
			return
		}
		logOffset = parsed
	}
	logJobID := strings.TrimSpace(r.URL.Query().Get("logJobId"))

	snapshot, err := h.Tasks.CurrentSnapshot(logJobID, logOffset)
	if err != nil {
		apierror.Write(w, http.StatusInternalServerError, "current_job_failed", "failed to load current task")
		return
	}

	encoded, err := json.Marshal(snapshot)
	if err != nil {
		apierror.Write(w, http.StatusInternalServerError, "encode_failed", "failed to encode response")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(encoded)
}

func (h *JobsHandler) StopCurrent(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if h.Tasks == nil {
		apierror.Write(w, http.StatusInternalServerError, "jobs_not_configured", "jobs service is not configured")
		return
	}

	if err := h.Tasks.StopCurrent(); err != nil {
		if errors.Is(err, remux.ErrTaskNotFound) {
			apierror.Write(w, http.StatusNotFound, "task_not_found", "task not found")
			return
		}
		apierror.Write(w, http.StatusInternalServerError, "stop_job_failed", "failed to stop current task")
		return
	}

	w.WriteHeader(http.StatusAccepted)
}
