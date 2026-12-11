package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/guowanghushifu/mkv-maker/internal/http/apierror"
	"github.com/guowanghushifu/mkv-maker/internal/media"
	"github.com/guowanghushifu/mkv-maker/internal/remux"
)

type stubTasksManager struct {
	startReq           remux.StartRequest
	startCalled        bool
	startFn            func(remux.StartRequest) (remux.Task, error)
	currentSnapshotFn  func(logJobID string, logOffset int) (remux.CurrentSnapshot, error)
	gotLogJobID        string
	gotLogOffset       int
	currentSnapCalled  bool
	stopFn             func() error
	stopCalled         bool
}

func (s *stubTasksManager) Start(req remux.StartRequest) (remux.Task, error) {
	s.startCalled = true
	s.startReq = req
	if s.startFn != nil {
		return s.startFn(req)
	}
	return remux.Task{}, nil
}

func (s *stubTasksManager) CurrentSnapshot(logJobID string, logOffset int) (remux.CurrentSnapshot, error) {
	s.currentSnapCalled = true
	s.gotLogJobID = logJobID
	s.gotLogOffset = logOffset
	if s.currentSnapshotFn != nil {
		return s.currentSnapshotFn(logJobID, logOffset)
	}
	return remux.CurrentSnapshot{Job: nil, LogChunk: "", NextLogOffset: 0, LogReset: true}, nil
}

func (s *stubTasksManager) StopCurrent() error {
	s.stopCalled = true
	if s.stopFn != nil {
		return s.stopFn()
	}
	return nil
}

func TestJobsHandlerCreateReturnsAcceptedTaskForBDMV(t *testing.T) {
	inputRoot := t.TempDir()
	sourcePath := filepath.Join(inputRoot, "movies", "Nightcrawler")
	playlistPath := filepath.Join(sourcePath, "BDMV", "PLAYLIST", "00800.MPLS")
	if err := os.MkdirAll(filepath.Dir(playlistPath), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(playlistPath, []byte("playlist"), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}
	outputRoot := t.TempDir()
	scanner := stubSourceScanner{items: []media.SourceEntry{{
		ID:   "movies/Nightcrawler",
		Name: "Nightcrawler Disc",
		Path: sourcePath,
		Type: media.SourceBDMV,
	}}}
	manager := &stubTasksManager{
		startFn: func(req remux.StartRequest) (remux.Task, error) {
			return remux.Task{
				ID:           "task-123",
				SourceName:   req.SourceName,
				OutputName:   req.OutputName,
				OutputPath:   req.OutputPath,
				PlaylistName: req.PlaylistName,
				CreatedAt:    "2026-03-29T12:00:00Z",
				Status:       "running",
			}, nil
		},
	}
	h := NewJobsHandler(manager, inputRoot, outputRoot, scanner)

	reqBody := `{
		"sourceId":"movies/Nightcrawler",
		"playlistName":"00800.MPLS",
		"outputFilename":"Nightcrawler - 2160p.mkv",
		"title":"Nightcrawler",
		"video":{"name":"HEVC / 2160p / DV.HDR (P7 FEL)","codec":"HEVC","resolution":"2160p","hdrType":"DV.HDR","dvProfile":"P7 FEL"},
		"audio":[{"id":"A1","sourceIndex":0,"name":"English Atmos","language":"eng","codecLabel":"TrueHD.7.1","default":true,"selected":true}],
		"subtitles":[{"id":"S1","sourceIndex":1,"name":"Chinese","language":"chi","default":true,"selected":true,"forced":true}]
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Create(w, req)

	if w.Code != http.StatusAccepted {
		t.Fatalf("expected status %d, got %d: %s", http.StatusAccepted, w.Code, w.Body.String())
	}

	var body remux.Task
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if body.SourceName != "Nightcrawler Disc" || body.PlaylistName != "00800.MPLS" || body.OutputName != "Nightcrawler - 2160p.mkv" {
		t.Fatalf("unexpected task response: %+v", body)
	}
	if !manager.startCalled {
		t.Fatal("expected Start to be called")
	}
	if manager.startReq.SourceID != "movies/Nightcrawler" || manager.startReq.SourceType != "bdmv" {
		t.Fatalf("unexpected source metadata: %+v", manager.startReq)
	}
	expectedOutputPath := filepath.Join(outputRoot, "Nightcrawler - 2160p.mkv")
	if manager.startReq.OutputPath != expectedOutputPath {
		t.Fatalf("unexpected output path %q, want %q", manager.startReq.OutputPath, expectedOutputPath)
	}
	if manager.startReq.Draft == nil {
		t.Fatal("expected Draft to be populated")
	}
	if manager.startReq.Draft.SourcePath != playlistPath {
		t.Fatalf("expected Draft.SourcePath %q, got %q", playlistPath, manager.startReq.Draft.SourcePath)
	}
	if manager.startReq.Draft.MakeMKVSourcePath != sourcePath {
		t.Fatalf("expected Draft.MakeMKVSourcePath %q, got %q", sourcePath, manager.startReq.Draft.MakeMKVSourcePath)
	}
	if manager.startReq.Draft.Video.Name != "HEVC / 2160p / DV.HDR (P7 FEL)" || manager.startReq.Draft.Video.DVProfile != "P7 FEL" {
		t.Fatalf("unexpected draft video: %+v", manager.startReq.Draft.Video)
	}
	if len(manager.startReq.Draft.Audio) != 1 || manager.startReq.Draft.Audio[0].SourceIndex != 0 {
		t.Fatalf("unexpected draft audio: %+v", manager.startReq.Draft.Audio)
	}
	if len(manager.startReq.Draft.Subtitles) != 1 || !manager.startReq.Draft.Subtitles[0].Forced {
		t.Fatalf("unexpected draft subtitles: %+v", manager.startReq.Draft.Subtitles)
	}
}

func TestJobsHandlerCreateUsesCanonicalISOPathFromScanner(t *testing.T) {
	inputRoot := t.TempDir()
	isoPath := filepath.Join(inputRoot, "library", "Nightcrawler.iso")
	if err := os.MkdirAll(filepath.Dir(isoPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(isoPath, []byte("iso"), 0o644); err != nil {
		t.Fatal(err)
	}
	outputRoot := t.TempDir()
	scanner := stubSourceScanner{items: []media.SourceEntry{{
		ID:   "library/Nightcrawler.iso",
		Name: "Nightcrawler",
		Path: isoPath,
		Type: media.SourceISO,
	}}}
	manager := &stubTasksManager{
		startFn: func(req remux.StartRequest) (remux.Task, error) {
			return remux.Task{
				ID:           "task-123",
				SourceName:   req.SourceName,
				OutputName:   req.OutputName,
				OutputPath:   req.OutputPath,
				PlaylistName: req.PlaylistName,
				CreatedAt:    "2026-04-01T00:00:00Z",
				Status:       "running",
			}, nil
		},
	}
	h := NewJobsHandler(manager, inputRoot, outputRoot, scanner)
	reqBody := `{
		"sourceId":"library/Nightcrawler.iso",
		"playlistName":"00800.MPLS",
		"outputFilename":"Nightcrawler.mkv",
		"title":"Nightcrawler",
		"video":{"name":"Main Video","codec":"HEVC","resolution":"2160p"},
		"audio":[],
		"subtitles":[]
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Create(w, req)

	if w.Code != http.StatusAccepted {
		t.Fatalf("expected status %d, got %d: %s", http.StatusAccepted, w.Code, w.Body.String())
	}
	if manager.startReq.SourceType != "iso" || manager.startReq.SourceID != "library/Nightcrawler.iso" {
		t.Fatalf("unexpected start request %+v", manager.startReq)
	}
	if manager.startReq.Draft == nil || manager.startReq.Draft.SourcePath != isoPath || manager.startReq.Draft.MakeMKVSourcePath != isoPath {
		t.Fatalf("expected canonical ISO path in draft, got %+v", manager.startReq.Draft)
	}
}

func TestJobsHandlerCreateRejectsUnknownSourceIDWithNotFound(t *testing.T) {
	inputRoot := t.TempDir()
	outputRoot := t.TempDir()
	h := NewJobsHandler(&stubTasksManager{}, inputRoot, outputRoot, stubSourceScanner{items: []media.SourceEntry{}})

	reqBody := `{
		"sourceId":"missing/disc",
		"playlistName":"00800.MPLS",
		"outputFilename":"Disc.mkv",
		"video":{"name":"Main Video","codec":"HEVC","resolution":"2160p"}
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Create(w, req)

	assertHandlerJSONError(t, w, http.StatusNotFound, "source_not_found")
}

func TestJobsHandlerCreateRejectsInvalidOutputFilename(t *testing.T) {
	inputRoot := t.TempDir()
	outputRoot := t.TempDir()
	h := NewJobsHandler(&stubTasksManager{}, inputRoot, outputRoot, stubSourceScanner{})

	for _, badName := range []string{"", "   ", ".", "..", "../evil.mkv", "sub/evil.mkv", `sub\evil.mkv`} {
		reqBody, _ := json.Marshal(map[string]any{
			"sourceId":       "Disc",
			"playlistName":   "00800.MPLS",
			"outputFilename": badName,
			"video":          map[string]any{"name": "Main Video", "codec": "HEVC", "resolution": "2160p"},
		})
		req := httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(string(reqBody)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.Create(w, req)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("badName=%q: expected 400, got %d: %s", badName, w.Code, w.Body.String())
		}
		var errResp apierror.Response
		if err := json.NewDecoder(w.Body).Decode(&errResp); err != nil {
			t.Fatalf("decode error failed: %v", err)
		}
		if errResp.Error.Code != "missing_output_filename" && errResp.Error.Code != "invalid_output_filename" {
			t.Fatalf("unexpected error code %q for %q", errResp.Error.Code, badName)
		}
	}
}

func TestJobsHandlerCreateRejectsPlaylistTraversal(t *testing.T) {
	inputRoot := t.TempDir()
	outputRoot := t.TempDir()
	h := NewJobsHandler(&stubTasksManager{}, inputRoot, outputRoot, stubSourceScanner{})

	for _, badPlaylist := range []string{"../00800.MPLS", `..\00800.MPLS`, "../INDEX.BDMV", "bad.mpls"} {
		reqBody, _ := json.Marshal(map[string]any{
			"sourceId":       "Disc",
			"playlistName":   badPlaylist,
			"outputFilename": "Disc.mkv",
			"video":          map[string]any{"name": "Main Video", "codec": "HEVC", "resolution": "2160p"},
		})
		req := httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(string(reqBody)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.Create(w, req)

		assertHandlerJSONError(t, w, http.StatusBadRequest, "invalid_playlist_name")
	}
}

func TestJobsHandlerCreateRejectsNegativeSelectedTrackIndex(t *testing.T) {
	inputRoot := t.TempDir()
	outputRoot := t.TempDir()
	h := NewJobsHandler(&stubTasksManager{}, inputRoot, outputRoot, stubSourceScanner{})

	reqBody := `{
		"sourceId":"Disc",
		"playlistName":"00800.MPLS",
		"outputFilename":"Disc.mkv",
		"video":{"name":"Main Video","codec":"HEVC","resolution":"2160p"},
		"audio":[{"id":"A1","sourceIndex":-1,"name":"Eng","language":"eng","selected":true}]
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Create(w, req)

	assertHandlerJSONError(t, w, http.StatusBadRequest, "invalid_track_index")
}

func TestJobsHandlerCreateRejectsSymlinkLeafInOutputPath(t *testing.T) {
	inputRoot := t.TempDir()
	sourcePath := filepath.Join(inputRoot, "Disc", "BDMV")
	if err := os.MkdirAll(filepath.Join(sourcePath, "PLAYLIST"), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sourcePath, "PLAYLIST", "00800.MPLS"), []byte("playlist"), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}

	outputRoot := t.TempDir()
	outsideRoot := t.TempDir()
	if err := os.Symlink(filepath.Join(outsideRoot, "escape.mkv"), filepath.Join(outputRoot, "Disc.mkv")); err != nil {
		t.Fatalf("symlink failed: %v", err)
	}

	h := NewJobsHandler(&stubTasksManager{}, inputRoot, outputRoot, stubSourceScanner{items: []media.SourceEntry{{
		ID: "Disc", Name: "Disc", Path: sourcePath, Type: media.SourceBDMV,
	}}})
	reqBody := `{
		"sourceId":"Disc",
		"playlistName":"00800.MPLS",
		"outputFilename":"Disc.mkv",
		"video":{"name":"Main Video","codec":"HEVC","resolution":"2160p"}
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Create(w, req)

	assertHandlerJSONError(t, w, http.StatusBadRequest, "invalid_output_path")
}

func TestJobsHandlerCreateAllowsExistingOutputFile(t *testing.T) {
	inputRoot := t.TempDir()
	sourcePath := filepath.Join(inputRoot, "Disc", "BDMV")
	if err := os.MkdirAll(filepath.Join(sourcePath, "PLAYLIST"), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sourcePath, "PLAYLIST", "00800.MPLS"), []byte("playlist"), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}

	outputRoot := t.TempDir()
	existingOutput := filepath.Join(outputRoot, "Disc.mkv")
	if err := os.WriteFile(existingOutput, []byte("old"), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}

	manager := &stubTasksManager{
		startFn: func(req remux.StartRequest) (remux.Task, error) {
			return remux.Task{
				ID:           "task-123",
				SourceName:   req.SourceName,
				OutputName:   req.OutputName,
				OutputPath:   req.OutputPath,
				PlaylistName: req.PlaylistName,
				Status:       "running",
			}, nil
		},
	}
	h := NewJobsHandler(manager, inputRoot, outputRoot, stubSourceScanner{items: []media.SourceEntry{{
		ID: "Disc", Name: "Disc", Path: sourcePath, Type: media.SourceBDMV,
	}}})
	reqBody := `{
		"sourceId":"Disc",
		"playlistName":"00800.MPLS",
		"outputFilename":"Disc.mkv",
		"video":{"name":"Main Video","codec":"HEVC","resolution":"2160p"}
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Create(w, req)

	if w.Code != http.StatusConflict {
		t.Fatalf("expected status %d without overwrite, got %d: %s", http.StatusConflict, w.Code, w.Body.String())
	}
	var conflictResp apierror.Response
	if err := json.NewDecoder(w.Body).Decode(&conflictResp); err != nil {
		t.Fatalf("decode conflict response failed: %v", err)
	}
	if conflictResp.Error.Code != "output_file_exists" || conflictResp.Error.Path != existingOutput {
		t.Fatalf("unexpected conflict error payload: %+v (want path=%s)", conflictResp, existingOutput)
	}
	if manager.startCalled {
		t.Fatal("expected Start not to be called before overwrite confirmation")
	}

	overwriteBody := `{
		"sourceId":"Disc",
		"playlistName":"00800.MPLS",
		"outputFilename":"Disc.mkv",
		"overwrite":true,
		"video":{"name":"Main Video","codec":"HEVC","resolution":"2160p"}
	}`
	overwriteReq := httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(overwriteBody))
	overwriteReq.Header.Set("Content-Type", "application/json")
	overwriteW := httptest.NewRecorder()
	h.Create(overwriteW, overwriteReq)

	if overwriteW.Code != http.StatusAccepted {
		t.Fatalf("expected status %d with overwrite=true, got %d: %s", http.StatusAccepted, overwriteW.Code, overwriteW.Body.String())
	}
	if !manager.startCalled {
		t.Fatal("expected Start to be called when overwrite=true")
	}
}

func TestJobsHandlerCreateAcceptsLowercasePlaylistFileOnDisk(t *testing.T) {
	inputRoot := t.TempDir()
	sourcePath := filepath.Join(inputRoot, "Disc", "BDMV")
	if err := os.MkdirAll(filepath.Join(sourcePath, "PLAYLIST"), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sourcePath, "PLAYLIST", "00003.mpls"), []byte("playlist"), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}
	outputRoot := t.TempDir()

	manager := &stubTasksManager{
		startFn: func(req remux.StartRequest) (remux.Task, error) {
			return remux.Task{
				ID:           "task-123",
				SourceName:   req.SourceName,
				OutputName:   req.OutputName,
				OutputPath:   req.OutputPath,
				PlaylistName: req.PlaylistName,
				Status:       "running",
			}, nil
		},
	}
	h := NewJobsHandler(manager, inputRoot, outputRoot, stubSourceScanner{items: []media.SourceEntry{{
		ID: "Disc", Name: "Disc", Path: sourcePath, Type: media.SourceBDMV,
	}}})

	reqBody := `{
		"sourceId":"Disc",
		"playlistName":"00003.MPLS",
		"outputFilename":"Disc.mkv",
		"video":{"name":"Main Video","codec":"HEVC","resolution":"2160p"}
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Create(w, req)

	if w.Code != http.StatusAccepted {
		t.Fatalf("expected status %d, got %d: %s", http.StatusAccepted, w.Code, w.Body.String())
	}
	if !manager.startCalled {
		t.Fatal("expected Start to be called")
	}
}

func TestJobsHandlerCreateMapsInvalidDraftToBadRequest(t *testing.T) {
	inputRoot := t.TempDir()
	isoPath := filepath.Join(inputRoot, "Disc.iso")
	if err := os.WriteFile(isoPath, []byte("iso"), 0o644); err != nil {
		t.Fatal(err)
	}
	outputRoot := t.TempDir()
	manager := &stubTasksManager{
		startFn: func(remux.StartRequest) (remux.Task, error) {
			return remux.Task{}, remux.ErrInvalidDraft
		},
	}
	h := NewJobsHandler(manager, inputRoot, outputRoot, stubSourceScanner{items: []media.SourceEntry{{
		ID: "Disc.iso", Name: "Disc", Path: isoPath, Type: media.SourceISO,
	}}})

	reqBody := `{
		"sourceId":"Disc.iso",
		"playlistName":"00800.MPLS",
		"outputFilename":"Disc.mkv",
		"video":{"name":"Main Video","codec":"HEVC","resolution":"2160p"}
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Create(w, req)

	assertHandlerJSONError(t, w, http.StatusBadRequest, "invalid_job_request")
}

func TestJobsHandlerCreateReturnsConflictWhenTaskRunning(t *testing.T) {
	inputRoot := t.TempDir()
	sourcePath := filepath.Join(inputRoot, "Nightcrawler", "BDMV")
	if err := os.MkdirAll(filepath.Join(sourcePath, "PLAYLIST"), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sourcePath, "PLAYLIST", "00800.MPLS"), []byte("playlist"), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}
	outputRoot := t.TempDir()
	manager := &stubTasksManager{
		startFn: func(remux.StartRequest) (remux.Task, error) {
			return remux.Task{}, remux.ErrTaskAlreadyRunning
		},
	}

	h := NewJobsHandler(manager, inputRoot, outputRoot, stubSourceScanner{items: []media.SourceEntry{{
		ID: "Nightcrawler", Name: "Nightcrawler Disc", Path: sourcePath, Type: media.SourceBDMV,
	}}})
	reqBody := `{
		"sourceId":"Nightcrawler",
		"playlistName":"00800.MPLS",
		"outputFilename":"Nightcrawler.mkv",
		"video":{"name":"Main Video","codec":"HEVC","resolution":"2160p"}
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Create(w, req)

	assertHandlerJSONError(t, w, http.StatusConflict, "task_already_running")
}

func TestJobsHandlerCreateReturnsConflictWhenResolveInProgress(t *testing.T) {
	inputRoot := t.TempDir()
	sourcePath := filepath.Join(inputRoot, "Nightcrawler", "BDMV")
	if err := os.MkdirAll(filepath.Join(sourcePath, "PLAYLIST"), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sourcePath, "PLAYLIST", "00800.MPLS"), []byte("playlist"), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}
	outputRoot := t.TempDir()
	manager := &stubTasksManager{
		startFn: func(remux.StartRequest) (remux.Task, error) {
			return remux.Task{}, remux.ErrResolveInProgress
		},
	}

	h := NewJobsHandler(manager, inputRoot, outputRoot, stubSourceScanner{items: []media.SourceEntry{{
		ID: "Nightcrawler", Name: "Nightcrawler Disc", Path: sourcePath, Type: media.SourceBDMV,
	}}})
	reqBody := `{
		"sourceId":"Nightcrawler",
		"playlistName":"00800.MPLS",
		"outputFilename":"Nightcrawler.mkv",
		"video":{"name":"Main Video","codec":"HEVC","resolution":"2160p"}
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Create(w, req)

	assertHandlerJSONError(t, w, http.StatusConflict, "resolve_in_progress")
}

func TestJobsHandlerCreateRejectsEscapingPlaylistAndOpenPathSymlinks(t *testing.T) {
	t.Run("rejects playlist symlink outside input root", func(t *testing.T) {
		inputRoot := t.TempDir()
		outsideRoot := t.TempDir()
		outsidePlaylist := filepath.Join(outsideRoot, "00800.MPLS")
		if err := os.WriteFile(outsidePlaylist, []byte("outside"), 0o644); err != nil {
			t.Fatal(err)
		}

		sourcePath := filepath.Join(inputRoot, "Disc")
		playlistDir := filepath.Join(sourcePath, "BDMV", "PLAYLIST")
		if err := os.MkdirAll(playlistDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outsidePlaylist, filepath.Join(playlistDir, "00800.MPLS")); err != nil {
			t.Fatal(err)
		}

		h := NewJobsHandler(&stubTasksManager{}, inputRoot, t.TempDir(), stubSourceScanner{items: []media.SourceEntry{{
			ID: "Disc", Name: "Disc", Path: sourcePath, Type: media.SourceBDMV,
		}}})
		req := httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(`{
			"sourceId":"Disc",
			"playlistName":"00800.MPLS",
			"outputFilename":"Disc.mkv",
			"video":{"name":"Main Video","codec":"HEVC","resolution":"2160p"}
		}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.Create(w, req)

		assertHandlerJSONError(t, w, http.StatusBadRequest, "invalid_source_path")
	})

	t.Run("rejects index.bdmv symlink outside input root", func(t *testing.T) {
		inputRoot := t.TempDir()
		outsideRoot := t.TempDir()
		outsideIndex := filepath.Join(outsideRoot, "index.bdmv")
		if err := os.WriteFile(outsideIndex, []byte("outside"), 0o644); err != nil {
			t.Fatal(err)
		}

		sourcePath := filepath.Join(inputRoot, "Disc")
		playlistDir := filepath.Join(sourcePath, "BDMV", "PLAYLIST")
		if err := os.MkdirAll(playlistDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(playlistDir, "00800.MPLS"), []byte("mpls"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outsideIndex, filepath.Join(sourcePath, "BDMV", "index.bdmv")); err != nil {
			t.Fatal(err)
		}

		h := NewJobsHandler(&stubTasksManager{}, inputRoot, t.TempDir(), stubSourceScanner{items: []media.SourceEntry{{
			ID: "Disc", Name: "Disc", Path: sourcePath, Type: media.SourceBDMV,
		}}})
		req := httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(`{
			"sourceId":"Disc",
			"playlistName":"00800.MPLS",
			"outputFilename":"Disc.mkv",
			"video":{"name":"Main Video","codec":"HEVC","resolution":"2160p"}
		}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.Create(w, req)

		assertHandlerJSONError(t, w, http.StatusBadRequest, "invalid_source_path")
	})
}

func TestJobsHandlerCurrentReturnsEmptySnapshotWhenIdle(t *testing.T) {
	manager := remux.NewManager()
	defer manager.Close()
	h := NewJobsHandler(manager, "/bd_input", "/remux", stubSourceScanner{})

	req := httptest.NewRequest(http.MethodGet, "/api/jobs/current", nil)
	w := httptest.NewRecorder()
	h.Current(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var body remux.CurrentSnapshot
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if body.Job != nil || body.LogChunk != "" || body.NextLogOffset != 0 || !body.LogReset {
		t.Fatalf("unexpected idle snapshot %+v", body)
	}
}

func TestJobsHandlerCurrentForwardsLogParamsAndReturnsSnapshot(t *testing.T) {
	manager := &stubTasksManager{
		currentSnapshotFn: func(logJobID string, logOffset int) (remux.CurrentSnapshot, error) {
			return remux.CurrentSnapshot{
				Job: &remux.Task{
					ID:           "task-123",
					SourceName:   "Nightcrawler Disc",
					OutputName:   "Nightcrawler.mkv",
					OutputPath:   "/remux/Nightcrawler.mkv",
					PlaylistName: "00800.MPLS",
					CreatedAt:    "2026-03-29T12:00:00Z",
					Status:       "running",
				},
				LogChunk:      "next line\n",
				NextLogOffset: 24,
				LogReset:      false,
			}, nil
		},
	}
	h := NewJobsHandler(manager, "/bd_input", "/remux", stubSourceScanner{})

	req := httptest.NewRequest(http.MethodGet, "/api/jobs/current?logJobId=task-123&logOffset=14", nil)
	w := httptest.NewRecorder()
	h.Current(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if manager.gotLogJobID != "task-123" || manager.gotLogOffset != 14 {
		t.Fatalf("expected forwarded params (task-123, 14), got (%q, %d)", manager.gotLogJobID, manager.gotLogOffset)
	}
	var body remux.CurrentSnapshot
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if body.Job == nil || body.Job.ID != "task-123" || body.LogChunk != "next line\n" || body.NextLogOffset != 24 || body.LogReset {
		t.Fatalf("unexpected snapshot body %+v", body)
	}
}

func TestJobsHandlerCurrentRejectsInvalidLogOffset(t *testing.T) {
	h := NewJobsHandler(&stubTasksManager{}, "/bd_input", "/remux", stubSourceScanner{})

	for _, query := range []string{"?logOffset=-1", "?logOffset=abc"} {
		req := httptest.NewRequest(http.MethodGet, "/api/jobs/current"+query, nil)
		w := httptest.NewRecorder()
		h.Current(w, req)

		assertHandlerJSONError(t, w, http.StatusBadRequest, "invalid_log_offset")
	}
}

func TestJobsHandlerCurrentReturnsInternalServerErrorOnUnexpectedError(t *testing.T) {
	manager := &stubTasksManager{
		currentSnapshotFn: func(string, int) (remux.CurrentSnapshot, error) {
			return remux.CurrentSnapshot{}, errors.New("boom")
		},
	}
	h := NewJobsHandler(manager, "/bd_input", "/remux", stubSourceScanner{})

	req := httptest.NewRequest(http.MethodGet, "/api/jobs/current", nil)
	w := httptest.NewRecorder()
	h.Current(w, req)

	assertHandlerJSONError(t, w, http.StatusInternalServerError, "current_job_failed")
}

func TestJobsHandlerStopCurrentReturnsAccepted(t *testing.T) {
	manager := &stubTasksManager{
		stopFn: func() error { return nil },
	}
	h := NewJobsHandler(manager, "/bd_input", "/remux", stubSourceScanner{})

	req := httptest.NewRequest(http.MethodPost, "/api/jobs/current/stop", nil)
	w := httptest.NewRecorder()
	h.StopCurrent(w, req)

	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", w.Code)
	}
	if !manager.stopCalled {
		t.Fatal("expected StopCurrent to be called")
	}
}

func TestJobsHandlerStopCurrentReturnsNotFoundJSONWithoutRunningTask(t *testing.T) {
	manager := &stubTasksManager{
		stopFn: func() error { return remux.ErrTaskNotFound },
	}
	h := NewJobsHandler(manager, "/bd_input", "/remux", stubSourceScanner{})

	req := httptest.NewRequest(http.MethodPost, "/api/jobs/current/stop", nil)
	w := httptest.NewRecorder()
	h.StopCurrent(w, req)

	assertHandlerJSONError(t, w, http.StatusNotFound, "task_not_found")
}

func TestJobsHandlerStopCurrentReturnsInternalServerErrorOnUnexpectedError(t *testing.T) {
	manager := &stubTasksManager{
		stopFn: func() error { return errors.New("boom") },
	}
	h := NewJobsHandler(manager, "/bd_input", "/remux", stubSourceScanner{})

	req := httptest.NewRequest(http.MethodPost, "/api/jobs/current/stop", nil)
	w := httptest.NewRecorder()
	h.StopCurrent(w, req)

	assertHandlerJSONError(t, w, http.StatusInternalServerError, "stop_job_failed")
}

func assertHandlerJSONError(t *testing.T, w *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if w.Code != wantStatus {
		t.Fatalf("expected status %d, got %d: %s", wantStatus, w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("expected application/json content type, got %q", ct)
	}
	var errResp apierror.Response
	if err := json.NewDecoder(w.Body).Decode(&errResp); err != nil {
		t.Fatalf("failed to decode JSON error response (%s): %v", w.Body.String(), err)
	}
	if errResp.Error.Code != wantCode {
		t.Fatalf("expected error code %q, got %+v", wantCode, errResp)
	}
}

func TestJobsHandlerCreateRejectsInvalidOutputFilenames(t *testing.T) {
	inputRoot := t.TempDir()
	sourcePath := filepath.Join(inputRoot, "Disc", "BDMV")
	if err := os.MkdirAll(filepath.Join(sourcePath, "PLAYLIST"), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sourcePath, "PLAYLIST", "00800.MPLS"), []byte("playlist"), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}

	outputRoot := t.TempDir()
	manager := &stubTasksManager{}
	h := NewJobsHandler(manager, inputRoot, outputRoot, stubSourceScanner{items: []media.SourceEntry{{
		ID: "Disc", Name: "Disc", Path: sourcePath, Type: media.SourceBDMV,
	}}})

	for _, badFilename := range []string{"Movie:Part1.mkv", "Movie*2.mkv", "Movie.mp4", "Movie.", ".mkv"} {
		body, _ := json.Marshal(map[string]any{
			"sourceId":       "Disc",
			"playlistName":   "00800.MPLS",
			"outputFilename": badFilename,
			"video":          map[string]string{"name": "Main Video", "codec": "HEVC", "resolution": "2160p"},
		})
		req := httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.Create(w, req)
		assertHandlerJSONError(t, w, http.StatusBadRequest, "invalid_output_filename")
	}

	if err := validateOutputFilename("Disc "); err == nil {
		t.Fatal("expected trailing space filename to be rejected")
	}
}

func TestJobsHandlerCreateRejectsDuplicateSelectedSourceIndex(t *testing.T) {
	inputRoot := t.TempDir()
	sourcePath := filepath.Join(inputRoot, "Disc", "BDMV")
	if err := os.MkdirAll(filepath.Join(sourcePath, "PLAYLIST"), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sourcePath, "PLAYLIST", "00800.MPLS"), []byte("playlist"), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}

	outputRoot := t.TempDir()
	manager := &stubTasksManager{
		startFn: func(req remux.StartRequest) (remux.Task, error) {
			return remux.Task{ID: "task-1", Status: "running", OutputPath: req.OutputPath}, nil
		},
	}
	h := NewJobsHandler(manager, inputRoot, outputRoot, stubSourceScanner{items: []media.SourceEntry{{
		ID: "Disc", Name: "Disc", Path: sourcePath, Type: media.SourceBDMV,
	}}})

	dupAudioReq := httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(`{
		"sourceId":"Disc",
		"playlistName":"00800.MPLS",
		"outputFilename":"Disc.mkv",
		"video":{"name":"Main Video","codec":"HEVC","resolution":"2160p"},
		"audio":[
			{"id":"A1","sourceIndex":1,"name":"Eng","language":"eng","selected":true,"default":true},
			{"id":"A2","sourceIndex":1,"name":"Eng2","language":"eng","selected":true,"default":false}
		]
	}`))
	dupAudioReq.Header.Set("Content-Type", "application/json")
	dupAudioW := httptest.NewRecorder()
	h.Create(dupAudioW, dupAudioReq)
	assertHandlerJSONError(t, dupAudioW, http.StatusBadRequest, "invalid_track_index")

	dupSubReq := httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(`{
		"sourceId":"Disc",
		"playlistName":"00800.MPLS",
		"outputFilename":"Disc.mkv",
		"video":{"name":"Main Video","codec":"HEVC","resolution":"2160p"},
		"subtitles":[
			{"id":"S1","sourceIndex":0,"name":"Chi","language":"chi","selected":true,"default":true},
			{"id":"S2","sourceIndex":0,"name":"Chi2","language":"chi","selected":true,"default":false}
		]
	}`))
	dupSubReq.Header.Set("Content-Type", "application/json")
	dupSubW := httptest.NewRecorder()
	h.Create(dupSubW, dupSubReq)
	assertHandlerJSONError(t, dupSubW, http.StatusBadRequest, "invalid_track_index")

	unselectedDupReq := httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(`{
		"sourceId":"Disc",
		"playlistName":"00800.MPLS",
		"outputFilename":"Disc.mkv",
		"video":{"name":"Main Video","codec":"HEVC","resolution":"2160p"},
		"audio":[
			{"id":"A1","sourceIndex":1,"name":"Eng","language":"eng","selected":true,"default":true},
			{"id":"A2","sourceIndex":1,"name":"MutedDup","language":"eng","selected":false,"default":false}
		]
	}`))
	unselectedDupReq.Header.Set("Content-Type", "application/json")
	unselectedDupW := httptest.NewRecorder()
	h.Create(unselectedDupW, unselectedDupReq)
	if unselectedDupW.Code != http.StatusAccepted {
		t.Fatalf("expected unselected duplicate sourceIndex to succeed, got %d: %s", unselectedDupW.Code, unselectedDupW.Body.String())
	}
}
