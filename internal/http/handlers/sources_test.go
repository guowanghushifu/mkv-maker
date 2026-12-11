package handlers

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/guowanghushifu/mkv-maker/internal/http/apierror"
	"github.com/guowanghushifu/mkv-maker/internal/media"
	"github.com/guowanghushifu/mkv-maker/internal/media/makemkv/guiserver"
	"github.com/guowanghushifu/mkv-maker/internal/remux"
)

type stubSourceScanner struct {
	items []media.SourceEntry
	err   error
}

func (s stubSourceScanner) Scan(root string) ([]media.SourceEntry, error) {
	return s.items, s.err
}

type stubPlaylistInspector struct {
	result MakeMKVInspection
	err    error
	path   *string
}

func (s stubPlaylistInspector) Inspect(ctx context.Context, sourcePath, playlistPath string) (MakeMKVInspection, error) {
	if s.path != nil {
		*s.path = playlistPath
	}
	return s.result, s.err
}

func TestSourcesHandlerListReturnsStructuredNotFoundError(t *testing.T) {
	h := NewSourcesHandler("/missing/input", "/remux", stubSourceScanner{
		err: &os.PathError{
			Op:   "readdir",
			Path: "/missing/input",
			Err:  os.ErrNotExist,
		},
	}, stubPlaylistInspector{})

	req := httptest.NewRequest(http.MethodGet, "/api/sources", nil)
	w := httptest.NewRecorder()
	h.List(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected status %d, got %d", http.StatusInternalServerError, w.Code)
	}

	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Path    string `json:"path"`
		} `json:"error"`
	}
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("failed to decode error response: %v", err)
	}
	if body.Error.Code != "input_dir_not_found" {
		t.Fatalf("expected error code input_dir_not_found, got %q", body.Error.Code)
	}
	if body.Error.Path != "/missing/input" {
		t.Fatalf("expected error path /missing/input, got %q", body.Error.Path)
	}
}

func TestSourcesHandlerListReturnsStructuredUnreadableError(t *testing.T) {
	h := NewSourcesHandler("/restricted/input", "/remux", stubSourceScanner{
		err: &os.PathError{
			Op:   "readdir",
			Path: "/restricted/input",
			Err:  os.ErrPermission,
		},
	}, stubPlaylistInspector{})

	req := httptest.NewRequest(http.MethodGet, "/api/sources", nil)
	w := httptest.NewRecorder()
	h.List(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected status %d, got %d", http.StatusInternalServerError, w.Code)
	}

	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Path    string `json:"path"`
		} `json:"error"`
	}
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("failed to decode error response: %v", err)
	}
	if body.Error.Code != "input_dir_unreadable" {
		t.Fatalf("expected error code input_dir_unreadable, got %q", body.Error.Code)
	}
	if body.Error.Path != "/restricted/input" {
		t.Fatalf("expected error path /restricted/input, got %q", body.Error.Path)
	}
}

func TestSourcesHandlerListReturnsEmptyJSONArrayWhenNoSourcesFound(t *testing.T) {
	h := NewSourcesHandler("/input", "/remux", stubSourceScanner{
		items: nil,
	}, stubPlaylistInspector{})

	req := httptest.NewRequest(http.MethodGet, "/api/sources", nil)
	w := httptest.NewRecorder()
	h.List(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, w.Code)
	}
	if body := strings.TrimSpace(w.Body.String()); body != "[]" {
		t.Fatalf("expected empty JSON array, got %q", body)
	}
}

func TestSourcesHandlerResolveInspectsISOPathDirectly(t *testing.T) {
	inputRoot := t.TempDir()
	isoPath := filepath.Join(inputRoot, "Nightcrawler.iso")
	if err := os.WriteFile(isoPath, []byte("iso"), 0o644); err != nil {
		t.Fatal(err)
	}
	var inspectedPlaylistRef string

	h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{items: []media.SourceEntry{{
		ID: "movies/Nightcrawler.iso", Name: "Nightcrawler", Path: isoPath, Type: media.SourceISO,
	}}}, stubPlaylistInspector{
		result: MakeMKVInspection{},
		path:   &inspectedPlaylistRef,
	})
	reqBody := `{
		"sourceId":"movies/Nightcrawler.iso",
		"rawText":"Disc Title: Nightcrawler\nPLAYLIST REPORT:\nName: 00800.MPLS"
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Resolve(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d: %s", http.StatusOK, w.Code, w.Body.String())
	}
	if inspectedPlaylistRef != "00800.MPLS" {
		t.Fatalf("expected ISO resolve to inspect playlist name directly, got %q", inspectedPlaylistRef)
	}
}

func TestSourcesHandlerResolveHandlesSpecialCharsInRelativeSourceID(t *testing.T) {
	inputRoot := t.TempDir()
	sourceName := "029.星际穿越 #1? 100%.Interstellar.2014.iso"
	sourceID := filepath.ToSlash(filepath.Join("2024 #1?", sourceName))
	isoPath := filepath.Join(inputRoot, "2024 #1?", sourceName)
	if err := os.MkdirAll(filepath.Dir(isoPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(isoPath, []byte("iso"), 0o644); err != nil {
		t.Fatal(err)
	}
	var inspectedPlaylistRef string

	h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{items: []media.SourceEntry{{
		ID: sourceID, Name: strings.TrimSuffix(sourceName, filepath.Ext(sourceName)), Path: isoPath, Type: media.SourceISO,
	}}}, stubPlaylistInspector{
		result: MakeMKVInspection{},
		path:   &inspectedPlaylistRef,
	})
	reqBody, err := json.Marshal(map[string]string{
		"sourceId": sourceID,
		"rawText":  "Disc Title: Interstellar\nPLAYLIST REPORT:\nName: 00800.MPLS",
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", bytes.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Resolve(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d: %s", http.StatusOK, w.Code, w.Body.String())
	}
	if inspectedPlaylistRef != "00800.MPLS" {
		t.Fatalf("expected ISO resolve to inspect playlist name directly, got %q", inspectedPlaylistRef)
	}
}

func TestSourcesHandlerResolveBuildsFrontendDraftFromParsedBDInfo(t *testing.T) {
	inputRoot := t.TempDir()
	sourceID := "2014/Nightcrawler"
	sourcePath := filepath.Join(inputRoot, "2014", "Nightcrawler")
	playlistPath := filepath.Join(sourcePath, "BDMV", "PLAYLIST", "00800.MPLS")
	if err := os.MkdirAll(filepath.Dir(playlistPath), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(playlistPath, buildTestMPLS([]string{"00005"}), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}
	streamPath := filepath.Join(sourcePath, "BDMV", "STREAM", "00005.m2ts")
	if err := os.MkdirAll(filepath.Dir(streamPath), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(streamPath, []byte("stream"), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}

	var inspectedPath string
	h := NewSourcesHandler(inputRoot, "/custom/remux", stubSourceScanner{
		items: []media.SourceEntry{
			{
				ID:   sourceID,
				Name: "Nightcrawler (2014)",
				Path: sourcePath,
				Type: media.SourceBDMV,
			},
		},
	}, stubPlaylistInspector{
		result: MakeMKVInspection{
			TitleID:      0,
			PlaylistName: "00800.MPLS",
			Audio: []resolveTrack{
				{ID: "A1", Name: "English Atmos", Language: "eng", CodecLabel: "TrueHD.7.1", Selected: true, Default: true, SourceIndex: 0},
				{ID: "A2", Name: "普通话", Language: "chi", Selected: true, Default: false, SourceIndex: 1},
				{ID: "A3", Name: "国配简体特效", Language: "chi", Selected: true, Default: false, SourceIndex: 2},
			},
			Subtitles: []resolveTrack{
				{ID: "S1", Name: "国配简体特效", Language: "chi", Selected: true, Default: true, SourceIndex: 0},
				{ID: "S2", Name: "简英特效", Language: "chi", Selected: true, Default: false, SourceIndex: 1},
			},
		},
		path: &inspectedPath,
	})

	reqBody, err := json.Marshal(map[string]string{
		"sourceId": sourceID,
		"rawText":  "Disc Title: Nightcrawler\nPLAYLIST REPORT:\nName: 00800.MPLS\nLength: 1:57:49.645 (h:m:s.ms)\nVIDEO:\nMPEG-H HEVC Video       57999 kbps          2160p / 23.976 fps / 16:9 / Main 10 / HDR10 / BT.2020\n* MPEG-H HEVC Video     2100 kbps           1080p / 23.976 fps / 16:9 / Main 10 / Dolby Vision Enhancement Layer\nAUDIO:\nDolby TrueHD/Atmos Audio        English         3984 kbps       7.1 / 48 kHz / 3984 kbps / 24-bit\nDolby Digital Audio             Chinese         640 kbps        5.1 / 48 kHz / 640 kbps / 普通话\nDTS-HD Master Audio             Chinese         2123 kbps       5.1 / 48 kHz / 2123 kbps / 国配简体特效\nSUBTITLES:\nChinese                         23.123 kbps     国配简体特效\nEnglish                         18.200 kbps     简英特效",
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", bytes.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	h.Resolve(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d: %s", http.StatusOK, w.Code, w.Body.String())
	}

	var body struct {
		Draft struct {
			SourceID       string `json:"sourceId"`
			PlaylistName   string `json:"playlistName"`
			OutputDir      string `json:"outputDir"`
			Title          string `json:"title"`
			DVMergeEnabled bool   `json:"dvMergeEnabled"`
			Video          struct {
				Name       string `json:"name"`
				Codec      string `json:"codec"`
				Resolution string `json:"resolution"`
				HDRType    string `json:"hdrType"`
				DVProfile  string `json:"dvProfile"`
			} `json:"video"`
			Audio []struct {
				ID          string `json:"id"`
				Name        string `json:"name"`
				Language    string `json:"language"`
				CodecLabel  string `json:"codecLabel"`
				SourceIndex int    `json:"sourceIndex"`
				Selected    bool   `json:"selected"`
				Default     bool   `json:"default"`
			} `json:"audio"`
			Subtitles []struct {
				ID          string `json:"id"`
				Name        string `json:"name"`
				Language    string `json:"language"`
				SourceIndex int    `json:"sourceIndex"`
				Selected    bool   `json:"selected"`
				Default     bool   `json:"default"`
			} `json:"subtitles"`
		} `json:"draft"`
		BDInfo struct {
			PlaylistName string `json:"playlistName"`
			DiscTitle    string `json:"discTitle"`
		} `json:"bdinfo"`
	}
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if body.Draft.SourceID != sourceID {
		t.Fatalf("expected source id %q, got %q", sourceID, body.Draft.SourceID)
	}
	if body.Draft.PlaylistName != "00800.MPLS" || body.BDInfo.PlaylistName != "00800.MPLS" {
		t.Fatalf("expected playlist 00800.MPLS, got draft=%q bdinfo=%q", body.Draft.PlaylistName, body.BDInfo.PlaylistName)
	}
	if inspectedPath != playlistPath {
		t.Fatalf("expected inspector to receive playlist path %q, got %q", playlistPath, inspectedPath)
	}
	if body.Draft.OutputDir != "/custom/remux" {
		t.Fatalf("expected outputDir /custom/remux, got %q", body.Draft.OutputDir)
	}
	if body.Draft.Title != "Nightcrawler" {
		t.Fatalf("expected title Nightcrawler, got %q", body.Draft.Title)
	}
	if !body.Draft.DVMergeEnabled {
		t.Fatal("expected dvMergeEnabled to be true")
	}
	if body.Draft.Video.Codec != "HEVC" || body.Draft.Video.Resolution != "2160p" || body.Draft.Video.HDRType != "DV.HDR" || body.Draft.Video.Name != "HEVC / 2160p / DV.HDR" {
		t.Fatalf("unexpected video %+v", body.Draft.Video)
	}
	if len(body.Draft.Audio) != 3 || len(body.Draft.Subtitles) != 2 {
		t.Fatalf("expected 3 audio and 2 subtitles tracks, got %d and %d", len(body.Draft.Audio), len(body.Draft.Subtitles))
	}
	if !body.Draft.Audio[0].Default || !body.Draft.Audio[0].Selected {
		t.Fatalf("expected first audio to be default+selected: %+v", body.Draft.Audio[0])
	}
	if body.Draft.Audio[0].ID != "A1" || body.Draft.Audio[1].ID != "A2" || body.Draft.Audio[2].ID != "A3" {
		t.Fatalf("expected MakeMKV audio ids, got %+v", body.Draft.Audio)
	}
	if body.Draft.Audio[0].SourceIndex != 0 || body.Draft.Audio[1].SourceIndex != 1 || body.Draft.Audio[2].SourceIndex != 2 {
		t.Fatalf("expected MakeMKV audio source indexes, got %+v", body.Draft.Audio)
	}
	if body.Draft.Audio[0].Name != "English Dolby TrueHD/Atmos Audio" || body.Draft.Audio[1].Name != "普通话" || body.Draft.Audio[2].Name != "国配简体特效" {
		t.Fatalf("expected BDInfo audio labels to override MakeMKV names, got %+v", body.Draft.Audio)
	}
	if body.Draft.Audio[0].CodecLabel != "TrueHD.7.1" || body.Draft.Audio[1].CodecLabel != "" || body.Draft.Audio[2].CodecLabel != "" {
		t.Fatalf("expected raw MakeMKV audio codec labels, got %+v", body.Draft.Audio)
	}
	if !body.Draft.Subtitles[0].Default || !body.Draft.Subtitles[0].Selected {
		t.Fatalf("expected first subtitle to be default+selected: %+v", body.Draft.Subtitles[0])
	}
	if body.Draft.Subtitles[0].ID != "S1" || body.Draft.Subtitles[1].ID != "S2" {
		t.Fatalf("expected MakeMKV subtitle ids, got %+v", body.Draft.Subtitles)
	}
	if body.Draft.Subtitles[0].SourceIndex != 0 || body.Draft.Subtitles[1].SourceIndex != 1 {
		t.Fatalf("expected MakeMKV subtitle source indexes, got %+v", body.Draft.Subtitles)
	}
	if body.Draft.Subtitles[0].Name != "国配简体特效" || body.Draft.Subtitles[1].Name != "简英特效" {
		t.Fatalf("expected BDInfo subtitle labels to override MakeMKV names, got %+v", body.Draft.Subtitles)
	}
}

func TestSourcesHandlerResolveReturnsMakeMKVAudioCodecLabel(t *testing.T) {
	inputRoot := t.TempDir()
	sourceID := "Nightcrawler"
	sourcePath := filepath.Join(inputRoot, sourceID)
	playlistPath := filepath.Join(sourcePath, "BDMV", "PLAYLIST", "00800.MPLS")
	if err := os.MkdirAll(filepath.Dir(playlistPath), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(playlistPath, buildTestMPLS([]string{"00005"}), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}

	h := NewSourcesHandler(inputRoot, "/custom/remux", stubSourceScanner{
		items: []media.SourceEntry{{ID: sourceID, Name: "Nightcrawler (2014)", Path: sourcePath, Type: media.SourceBDMV}},
	}, stubPlaylistInspector{
		result: MakeMKVInspection{Audio: []resolveTrack{{ID: "A1", Name: "English Atmos", Language: "eng", CodecLabel: "TrueHD.7.1.Atmos", Selected: true, Default: true, SourceIndex: 0}}},
	})

	reqBody := `{"sourceId":"Nightcrawler","rawText":"Disc Title: Nightcrawler\nPLAYLIST REPORT:\nName: 00800.MPLS"}`
	req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Resolve(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d: %s", http.StatusOK, w.Code, w.Body.String())
	}

	var body struct {
		Draft struct {
			Audio []struct {
				Name       string `json:"name"`
				CodecLabel string `json:"codecLabel"`
			} `json:"audio"`
		} `json:"draft"`
	}
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if len(body.Draft.Audio) != 1 || body.Draft.Audio[0].Name != "English Atmos" || body.Draft.Audio[0].CodecLabel != "TrueHD.7.1.Atmos" {
		t.Fatalf("expected MakeMKV audio track payload, got %+v", body.Draft.Audio)
	}
}

func TestSourcesHandlerResolvePreservesEmptyMakeMKVAudioCodecLabelsInResponse(t *testing.T) {
	inputRoot := t.TempDir()
	sourceID := "FallbackCodecDisc"
	sourcePath := filepath.Join(inputRoot, sourceID)
	playlistPath := filepath.Join(sourcePath, "BDMV", "PLAYLIST", "00800.MPLS")
	if err := os.MkdirAll(filepath.Dir(playlistPath), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(playlistPath, buildTestMPLS([]string{"00005"}), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}

	h := NewSourcesHandler(inputRoot, "/custom/remux", stubSourceScanner{
		items: []media.SourceEntry{{ID: sourceID, Name: sourceID, Path: sourcePath, Type: media.SourceBDMV}},
	}, stubPlaylistInspector{
		result: MakeMKVInspection{Audio: []resolveTrack{{ID: "A1", Name: "English DD+ Stereo", Language: "eng", Selected: true, Default: true, SourceIndex: 0}}},
	})

	reqBody := `{"sourceId":"FallbackCodecDisc","rawText":"PLAYLIST REPORT:\nName: 00800.MPLS\nAUDIO:\nCodec                           Language        Bitrate         Description\n-----                           --------        -------         -----------\nDolby Digital Plus Audio        English         768 kbps        stereo / 48 kHz / 768 kbps"}`
	req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Resolve(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d: %s", http.StatusOK, w.Code, w.Body.String())
	}

	var body struct {
		Draft struct {
			Audio []struct {
				Name       string `json:"name"`
				CodecLabel string `json:"codecLabel"`
			} `json:"audio"`
		} `json:"draft"`
	}
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if len(body.Draft.Audio) != 1 || body.Draft.Audio[0].Name != "English Dolby Digital Plus Audio" || body.Draft.Audio[0].CodecLabel != "" {
		t.Fatalf("expected draft audio to preserve empty MakeMKV codec label, got %+v", body.Draft.Audio)
	}
}

func TestSourcesHandlerResolveReturnsMakeMKVSubtitleLanguages(t *testing.T) {
	inputRoot := t.TempDir()
	sourceID := "Zootopia2"
	sourcePath := filepath.Join(inputRoot, sourceID)
	playlistPath := filepath.Join(sourcePath, "BDMV", "PLAYLIST", "00800.MPLS")
	if err := os.MkdirAll(filepath.Dir(playlistPath), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(playlistPath, buildTestMPLS([]string{"00005"}), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}

	h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{items: []media.SourceEntry{{ID: sourceID, Name: sourceID, Path: sourcePath, Type: media.SourceBDMV}}}, stubPlaylistInspector{
		result: MakeMKVInspection{Subtitles: []resolveTrack{{ID: "S1", Name: "English", Language: "eng", Selected: true, Default: true, SourceIndex: 0}, {ID: "S2", Name: "简体中文特效", Language: "chi", Selected: true, Default: false, SourceIndex: 1}}},
	})

	req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", strings.NewReader(`{"sourceId":"Zootopia2","rawText":"PLAYLIST REPORT:\nName: 00800.MPLS"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Resolve(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d: %s", http.StatusOK, w.Code, w.Body.String())
	}

	var body struct {
		Draft struct {
			Subtitles []struct {
				Language string `json:"language"`
				Name     string `json:"name"`
			} `json:"subtitles"`
		} `json:"draft"`
	}
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if len(body.Draft.Subtitles) != 2 || body.Draft.Subtitles[0].Language != "eng" || body.Draft.Subtitles[1].Language != "chi" {
		t.Fatalf("expected MakeMKV subtitle languages, got %+v", body.Draft.Subtitles)
	}
}

func TestSourcesHandlerResolveSerializesEmptyTracksAsJSONArraysAndOmitsLegacyCache(t *testing.T) {
	inputRoot := t.TempDir()
	sourceID := "BrokenDisc"
	sourcePath := filepath.Join(inputRoot, sourceID)
	playlistPath := filepath.Join(sourcePath, "BDMV", "PLAYLIST", "00800.MPLS")
	if err := os.MkdirAll(filepath.Dir(playlistPath), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(playlistPath, buildTestMPLS([]string{"00005"}), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}

	h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{items: []media.SourceEntry{{ID: sourceID, Name: sourceID, Path: sourcePath, Type: media.SourceBDMV}}}, stubPlaylistInspector{result: MakeMKVInspection{}})
	req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", strings.NewReader(`{"sourceId":"BrokenDisc","rawText":"PLAYLIST REPORT:\nName: 00800.MPLS"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Resolve(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d: %s", http.StatusOK, w.Code, w.Body.String())
	}

	var body map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if _, hasTopLevelAudio := body["audio"]; hasTopLevelAudio {
		t.Fatalf("expected response to nest draft rather than flatten audio at top level: %s", w.Body.String())
	}
	var draftMap map[string]json.RawMessage
	if err := json.Unmarshal(body["draft"], &draftMap); err != nil {
		t.Fatalf("decode draft failed: %v", err)
	}
	if string(draftMap["audio"]) != "[]" {
		t.Fatalf("expected draft audio to serialize as [], got %s", string(draftMap["audio"]))
	}
	if string(draftMap["subtitles"]) != "[]" {
		t.Fatalf("expected draft subtitles to serialize as [], got %s", string(draftMap["subtitles"]))
	}
	if _, hasMakeMKV := draftMap["makemkv"]; hasMakeMKV {
		t.Fatalf("expected draft.makemkv to be removed, got %s", string(draftMap["makemkv"]))
	}
}

func TestSourcesHandlerResolvePreservesTrackAlignmentAndForcedSubtitles(t *testing.T) {
	inputRoot := t.TempDir()
	sourceID := "AlignedDisc"
	sourcePath := filepath.Join(inputRoot, sourceID)
	playlistPath := filepath.Join(sourcePath, "BDMV", "PLAYLIST", "00800.MPLS")
	if err := os.MkdirAll(filepath.Dir(playlistPath), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(playlistPath, buildTestMPLS([]string{"00005"}), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}

	h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{items: []media.SourceEntry{{ID: sourceID, Name: sourceID, Path: sourcePath, Type: media.SourceBDMV}}}, stubPlaylistInspector{
		result: MakeMKVInspection{
			Audio: []resolveTrack{
				{ID: "A1", Name: "Track 1", Language: "eng", Selected: true, Default: true, SourceIndex: 0},
				{ID: "A2", Name: "Track 2", Language: "jpn", Selected: true, Default: false, SourceIndex: 1},
				{ID: "A3", Name: "Track 3", Language: "eng", Selected: true, Default: false, SourceIndex: 2},
			},
			Subtitles: []resolveTrack{
				{ID: "S1", Name: "Subtitle 1", Language: "chi", Selected: true, Default: true, SourceIndex: 0, Forced: true},
				{ID: "S2", Name: "Subtitle 2", Language: "spa", Selected: true, Default: false, SourceIndex: 1, Forced: false},
				{ID: "S3", Name: "Subtitle 3", Language: "eng", Selected: true, Default: false, SourceIndex: 2, Forced: false},
			},
		},
	})
	reqBody, err := json.Marshal(map[string]string{
		"sourceId": sourceID,
		"rawText":  "PLAYLIST REPORT:\nName: 00800.MPLS\nAUDIO:\nDolby TrueHD Audio    English    3984 kbps    7.1 / 48 kHz\nDTS-HD Master Audio   Japanese   2100 kbps    5.1 / 48 kHz\nDolby Digital Audio   English    640 kbps     2.0 / 48 kHz / Commentary\nSUBTITLES:\nChinese               23.123 kbps    国配简体特效\nSpanish               18.000 kbps\nEnglish               12.000 kbps    SDH",
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", bytes.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Resolve(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d: %s", http.StatusOK, w.Code, w.Body.String())
	}

	var body struct {
		Draft struct {
			Audio []struct {
				Name string `json:"name"`
			} `json:"audio"`
			Subtitles []struct {
				Name   string `json:"name"`
				Forced bool   `json:"forced"`
			} `json:"subtitles"`
		} `json:"draft"`
	}
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if got := []string{body.Draft.Audio[0].Name, body.Draft.Audio[1].Name, body.Draft.Audio[2].Name}; !equalStringSlices(got, []string{"English Dolby TrueHD Audio", "Japanese DTS-HD Master Audio", "Commentary"}) {
		t.Fatalf("expected aligned audio labels, got %+v", got)
	}
	if got := []string{body.Draft.Subtitles[0].Name, body.Draft.Subtitles[1].Name, body.Draft.Subtitles[2].Name}; !equalStringSlices(got, []string{"国配简体特效", "Spanish", "SDH"}) {
		t.Fatalf("expected aligned subtitle labels, got %+v", got)
	}
	if !body.Draft.Subtitles[0].Forced {
		t.Fatalf("expected forced subtitle to stay forced in resolve response, got %+v", body.Draft.Subtitles[0])
	}
}

func TestSourcesHandlerResolveReturnsMakeMKVTrackLanguages(t *testing.T) {
	inputRoot := t.TempDir()
	sourceID := "FallbackDisc"
	sourcePath := filepath.Join(inputRoot, sourceID)
	playlistPath := filepath.Join(sourcePath, "BDMV", "PLAYLIST", "00800.MPLS")
	if err := os.MkdirAll(filepath.Dir(playlistPath), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(playlistPath, buildTestMPLS([]string{"00005"}), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}

	h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{items: []media.SourceEntry{{ID: sourceID, Name: sourceID, Path: sourcePath, Type: media.SourceBDMV}}}, stubPlaylistInspector{
		result: MakeMKVInspection{Audio: []resolveTrack{{ID: "A1", Language: "eng", Name: "Atmos", Selected: true, Default: true, SourceIndex: 0}, {ID: "A2", Language: "fre", Name: "DD+", Selected: true, Default: false, SourceIndex: 1}}, Subtitles: []resolveTrack{{ID: "S1", Name: "Signs & Songs", Language: "spa", Selected: true, Default: true, SourceIndex: 0}, {ID: "S2", Name: "简体中文特效", Language: "chi", Selected: true, Default: false, SourceIndex: 1}}},
	})

	req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", strings.NewReader(`{"sourceId":"FallbackDisc","rawText":"PLAYLIST REPORT:\nName: 00800.MPLS"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Resolve(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d: %s", http.StatusOK, w.Code, w.Body.String())
	}

	var body struct {
		Draft struct {
			Audio []struct {
				Language string `json:"language"`
			} `json:"audio"`
			Subtitles []struct {
				Name     string `json:"name"`
				Language string `json:"language"`
			} `json:"subtitles"`
		} `json:"draft"`
	}
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if len(body.Draft.Audio) != 2 || body.Draft.Audio[0].Language != "eng" || body.Draft.Audio[1].Language != "fre" {
		t.Fatalf("expected MakeMKV audio languages, got %+v", body.Draft.Audio)
	}
	if len(body.Draft.Subtitles) != 2 || body.Draft.Subtitles[0].Language != "spa" || body.Draft.Subtitles[1].Language != "chi" {
		t.Fatalf("expected MakeMKV subtitle languages, got %+v", body.Draft.Subtitles)
	}
}

func TestSourcesHandlerResolveReturnsMakeMKVAdditionalLanguages(t *testing.T) {
	inputRoot := t.TempDir()
	sourceID := "EuropeanDisc"
	sourcePath := filepath.Join(inputRoot, sourceID)
	playlistPath := filepath.Join(sourcePath, "BDMV", "PLAYLIST", "00800.MPLS")
	if err := os.MkdirAll(filepath.Dir(playlistPath), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(playlistPath, buildTestMPLS([]string{"00005"}), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}

	h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{items: []media.SourceEntry{{ID: sourceID, Name: sourceID, Path: sourcePath, Type: media.SourceBDMV}}}, stubPlaylistInspector{
		result: MakeMKVInspection{Audio: []resolveTrack{{ID: "A1", Language: "ger", Name: "German", Selected: true, Default: true, SourceIndex: 0}, {ID: "A2", Language: "ita", Name: "Italian", Selected: true, Default: false, SourceIndex: 1}, {ID: "A3", Language: "kor", Name: "Korean", Selected: true, Default: false, SourceIndex: 2}}, Subtitles: []resolveTrack{{ID: "S1", Language: "ger", Name: "German", Selected: true, Default: true, SourceIndex: 0}, {ID: "S2", Language: "ita", Name: "Italian", Selected: true, Default: false, SourceIndex: 1}, {ID: "S3", Language: "dut", Name: "Dutch", Selected: true, Default: false, SourceIndex: 2}, {ID: "S4", Language: "kor", Name: "Korean", Selected: true, Default: false, SourceIndex: 3}}},
	})

	req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", strings.NewReader(`{"sourceId":"EuropeanDisc","rawText":"PLAYLIST REPORT:\nName: 00800.MPLS"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Resolve(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d: %s", http.StatusOK, w.Code, w.Body.String())
	}
}

func TestSourcesHandlerResolveReturnsMakeMKVPortugueseAndRussian(t *testing.T) {
	inputRoot := t.TempDir()
	sourceID := "LanguageDisc"
	sourcePath := filepath.Join(inputRoot, sourceID)
	playlistPath := filepath.Join(sourcePath, "BDMV", "PLAYLIST", "00800.MPLS")
	if err := os.MkdirAll(filepath.Dir(playlistPath), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(playlistPath, buildTestMPLS([]string{"00005"}), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}

	h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{items: []media.SourceEntry{{ID: sourceID, Name: sourceID, Path: sourcePath, Type: media.SourceBDMV}}}, stubPlaylistInspector{
		result: MakeMKVInspection{Audio: []resolveTrack{{ID: "A1", Language: "por", Name: "Portuguese", Selected: true, Default: true, SourceIndex: 0}, {ID: "A2", Language: "rus", Name: "Russian", Selected: true, Default: false, SourceIndex: 1}}, Subtitles: []resolveTrack{{ID: "S1", Language: "por", Name: "Portuguese", Selected: true, Default: true, SourceIndex: 0}, {ID: "S2", Language: "rus", Name: "Russian", Selected: true, Default: false, SourceIndex: 1}}},
	})

	req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", strings.NewReader(`{"sourceId":"LanguageDisc","rawText":"PLAYLIST REPORT:\nName: 00800.MPLS"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Resolve(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d: %s", http.StatusOK, w.Code, w.Body.String())
	}
}

func TestSourcesHandlerResolveRejectsMissingPlaylist(t *testing.T) {
	inputRoot := t.TempDir()
	sourceID := "NoPlaylistDisc"
	sourcePath := filepath.Join(inputRoot, sourceID)
	if err := os.MkdirAll(filepath.Join(sourcePath, "BDMV", "PLAYLIST"), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}

	h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{
		items: []media.SourceEntry{
			{
				ID:   sourceID,
				Name: sourceID,
				Path: sourcePath,
				Type: media.SourceBDMV,
			},
		},
	}, stubPlaylistInspector{})

	reqBody := `{"sourceId":"NoPlaylistDisc","rawText":"PLAYLIST REPORT:\nName: 00800.MPLS"}`
	req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Resolve(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d: %s", http.StatusBadRequest, w.Code, w.Body.String())
	}
	var errResp apierror.Response
	if err := json.NewDecoder(w.Body).Decode(&errResp); err != nil {
		t.Fatalf("decode json error failed: %v", err)
	}
	if errResp.Error.Code != "playlist_not_found" {
		t.Fatalf("expected playlist_not_found code, got %+v", errResp)
	}
}

func TestSourcesHandlerResolveFindsPlaylistCaseInsensitively(t *testing.T) {
	inputRoot := t.TempDir()
	sourceID := "CaseDisc"
	sourcePath := filepath.Join(inputRoot, sourceID)
	playlistPath := filepath.Join(sourcePath, "BDMV", "PLAYLIST", "00003.mpls")
	if err := os.MkdirAll(filepath.Dir(playlistPath), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(playlistPath, []byte("playlist"), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}

	h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{
		items: []media.SourceEntry{{
			ID:   sourceID,
			Name: sourceID,
			Path: sourcePath,
			Type: media.SourceBDMV,
		}},
	}, stubPlaylistInspector{
		result: MakeMKVInspection{},
	})

	reqBody := `{"sourceId":"CaseDisc","rawText":"PLAYLIST REPORT:\nName: 00003.MPLS"}`
	req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Resolve(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d: %s", http.StatusOK, w.Code, w.Body.String())
	}
}

func TestSourcesHandlerResolveRejectsMissingSourceID(t *testing.T) {
	h := NewSourcesHandler(t.TempDir(), "/remux", stubSourceScanner{}, stubPlaylistInspector{})

	req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", strings.NewReader(`{"sourceId":"   ","rawText":"PLAYLIST REPORT:\nName: 00800.MPLS"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Resolve(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d: %s", http.StatusBadRequest, w.Code, w.Body.String())
	}
	var errResp apierror.Response
	if err := json.NewDecoder(w.Body).Decode(&errResp); err != nil {
		t.Fatalf("decode json error failed: %v", err)
	}
	if errResp.Error.Code != "missing_source_id" {
		t.Fatalf("expected missing_source_id code, got %+v", errResp)
	}
}

func TestSourcesHandlerResolveRejectsUnknownSource(t *testing.T) {
	h := NewSourcesHandler(t.TempDir(), "/remux", stubSourceScanner{
		items: []media.SourceEntry{
			{
				ID:   "Known",
				Name: "Known",
				Path: "/input/Known",
				Type: media.SourceBDMV,
			},
		},
	}, stubPlaylistInspector{})

	reqBody := `{"sourceId":"Missing","rawText":"PLAYLIST REPORT:\nName: 00800.MPLS"}`
	req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Resolve(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d: %s", http.StatusNotFound, w.Code, w.Body.String())
	}
	var errResp apierror.Response
	if err := json.NewDecoder(w.Body).Decode(&errResp); err != nil {
		t.Fatalf("decode json error failed: %v", err)
	}
	if errResp.Error.Code != "source_not_found" {
		t.Fatalf("expected source_not_found code, got %+v", errResp)
	}
}

func TestSourcesHandlerResolveReturnsDetailedBDInfoErrorAndLogsCause(t *testing.T) {
	inputRoot := t.TempDir()
	sourceID := "BrokenDisc"
	sourcePath := filepath.Join(inputRoot, sourceID)
	if err := os.MkdirAll(filepath.Join(sourcePath, "BDMV", "PLAYLIST"), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}

	var logBuffer bytes.Buffer
	restoreLogs := captureStandardLogger(&logBuffer)
	defer restoreLogs()

	h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{
		items: []media.SourceEntry{
			{
				ID:   sourceID,
				Name: sourceID,
				Path: sourcePath,
				Type: media.SourceBDMV,
			},
		},
	}, stubPlaylistInspector{})

	reqBody := `{"sourceId":"BrokenDisc","rawText":"not bdinfo"}`
	req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Resolve(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d: %s", http.StatusBadRequest, w.Code, w.Body.String())
	}
	var errResp apierror.Response
	if err := json.NewDecoder(w.Body).Decode(&errResp); err != nil {
		t.Fatalf("decode json error failed: %v", err)
	}
	if errResp.Error.Code != "invalid_bdinfo" || !strings.Contains(errResp.Error.Message, "no recognized bdinfo fields") {
		t.Fatalf("unexpected error payload %+v", errResp)
	}
	if logs := logBuffer.String(); !strings.Contains(logs, "no recognized bdinfo fields") || !strings.Contains(logs, "BrokenDisc") {
		t.Fatalf("expected logs to include source id and parse detail, got %q", logs)
	}
}

func buildTestMPLS(clipNames []string) []byte {
	size := 32 + len(clipNames)*11
	data := make([]byte, size)
	copy(data[:4], []byte("MPLS"))
	copy(data[4:8], []byte("0300"))
	binary.BigEndian.PutUint32(data[8:12], 20)

	playlistStart := 20
	binary.BigEndian.PutUint16(data[playlistStart+6:playlistStart+8], uint16(len(clipNames)))
	cursor := playlistStart + 10
	for _, clip := range clipNames {
		binary.BigEndian.PutUint16(data[cursor:cursor+2], 9)
		copy(data[cursor+2:cursor+7], []byte(clip))
		copy(data[cursor+7:cursor+11], []byte("M2TS"))
		cursor += 11
	}
	return data
}

func equalStringSlices(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func captureStandardLogger(buf *bytes.Buffer) func() {
	previousWriter := log.Writer()
	previousFlags := log.Flags()
	previousPrefix := log.Prefix()
	log.SetOutput(buf)
	log.SetFlags(0)
	log.SetPrefix("")
	return func() {
		log.SetOutput(previousWriter)
		log.SetFlags(previousFlags)
		log.SetPrefix(previousPrefix)
	}
}

func TestSourcesHandlerResolveSupportsTopLevelRawTextAndReturnsParsedBDInfo(t *testing.T) {
	inputRoot := t.TempDir()
	sourceID := "RawTextDisc"
	sourcePath := filepath.Join(inputRoot, sourceID)
	playlistPath := filepath.Join(sourcePath, "BDMV", "PLAYLIST", "00800.MPLS")
	if err := os.MkdirAll(filepath.Dir(playlistPath), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(playlistPath, buildTestMPLS([]string{"00005"}), 0o644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}

	h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{
		items: []media.SourceEntry{{ID: sourceID, Name: sourceID, Path: sourcePath, Type: media.SourceBDMV}},
	}, stubPlaylistInspector{
		result: MakeMKVInspection{
			TitleID:      0,
			PlaylistName: "00800.MPLS",
			Audio: []resolveTrack{
				{ID: "A1", Name: "English Atmos", Language: "eng", CodecLabel: "TrueHD.7.1", Selected: true, Default: true, SourceIndex: 0},
				{ID: "A2", Name: "Chinese DD", Language: "chi", Selected: true, Default: false, SourceIndex: 1},
			},
			Subtitles: []resolveTrack{
				{ID: "S1", Name: "Chinese PGS", Language: "chi", Selected: true, Default: false, SourceIndex: 0},
			},
		},
	})

	rawBDInfo := "Disc Title: Nightcrawler\nPLAYLIST REPORT:\nName: 00800.MPLS\nLength: 1:57:49.645 (h:m:s.ms)\nVIDEO:\nMPEG-H HEVC Video       57999 kbps          2160p / 23.976 fps / 16:9 / Main 10 / HDR10 / BT.2020\nAUDIO:\nDolby TrueHD/Atmos Audio        English         3984 kbps       7.1 / 48 kHz / 3984 kbps / 24-bit\nDolby Digital Audio             Chinese         640 kbps        5.1 / 48 kHz / 640 kbps / 普通话\nSUBTITLES:\nChinese                         23.123 kbps     国配简体特效"
	reqPayload, err := json.Marshal(map[string]string{
		"sourceId": sourceID,
		"rawText":  rawBDInfo,
	})
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", bytes.NewReader(reqPayload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Resolve(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d: %s", http.StatusOK, w.Code, w.Body.String())
	}

	var body struct {
		Draft struct {
			Title string `json:"title"`
			Audio []struct {
				Name string `json:"name"`
			} `json:"audio"`
			Subtitles []struct {
				Name string `json:"name"`
			} `json:"subtitles"`
		} `json:"draft"`
		BDInfo struct {
			PlaylistName   string   `json:"playlistName"`
			DiscTitle      string   `json:"discTitle"`
			Duration       string   `json:"duration"`
			AudioLabels    []string `json:"audioLabels"`
			SubtitleLabels []string `json:"subtitleLabels"`
			RawText        string   `json:"rawText"`
		} `json:"bdinfo"`
	}
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if body.Draft.Title != "Nightcrawler" {
		t.Fatalf("expected title Nightcrawler, got %q", body.Draft.Title)
	}
	if len(body.Draft.Audio) != 2 || body.Draft.Audio[1].Name != "普通话" {
		t.Fatalf("expected BDInfo audio label overlay, got %+v", body.Draft.Audio)
	}
	if len(body.Draft.Subtitles) != 1 || body.Draft.Subtitles[0].Name != "国配简体特效" {
		t.Fatalf("expected BDInfo subtitle label overlay, got %+v", body.Draft.Subtitles)
	}
	if body.BDInfo.PlaylistName != "00800.MPLS" || body.BDInfo.DiscTitle != "Nightcrawler" || body.BDInfo.Duration == "" {
		t.Fatalf("expected parsed bdinfo metadata in response, got %+v", body.BDInfo)
	}
	if !equalStringSlices(body.BDInfo.AudioLabels, []string{"English Dolby TrueHD/Atmos Audio", "普通话"}) {
		t.Fatalf("unexpected bdinfo audio labels: %+v", body.BDInfo.AudioLabels)
	}
	if !equalStringSlices(body.BDInfo.SubtitleLabels, []string{"国配简体特效"}) {
		t.Fatalf("unexpected bdinfo subtitle labels: %+v", body.BDInfo.SubtitleLabels)
	}
	if body.BDInfo.RawText != rawBDInfo {
		t.Fatalf("expected rawText to be preserved, got %q", body.BDInfo.RawText)
	}
}

func TestSourcesHandlerResolveReturnsMissingPlaylistDetailFromRawText(t *testing.T) {
	inputRoot := t.TempDir()
	sourceID := "MissingPlaylistDisc"
	sourcePath := filepath.Join(inputRoot, sourceID)
	if err := os.MkdirAll(filepath.Join(sourcePath, "BDMV", "PLAYLIST"), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}

	h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{
		items: []media.SourceEntry{{ID: sourceID, Name: sourceID, Path: sourcePath, Type: media.SourceBDMV}},
	}, stubPlaylistInspector{})

	req := httptest.NewRequest(
		http.MethodPost,
		"/api/sources/resolve",
		strings.NewReader(`{"sourceId":"MissingPlaylistDisc","rawText":"Disc Title: Test"}`),
	)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Resolve(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d: %s", http.StatusBadRequest, w.Code, w.Body.String())
	}
	var errResp apierror.Response
	if err := json.NewDecoder(w.Body).Decode(&errResp); err != nil {
		t.Fatalf("decode json error failed: %v", err)
	}
	if errResp.Error.Code != "invalid_bdinfo" || !strings.Contains(errResp.Error.Message, "missing playlist name") {
		t.Fatalf("expected invalid_bdinfo missing playlist message, got %+v", errResp)
	}
}

func TestSourcesHandlerResolveRejectsOversizedPayload(t *testing.T) {
	inputRoot := t.TempDir()
	sourceID := "OversizedDisc"
	sourcePath := filepath.Join(inputRoot, sourceID)
	if err := os.MkdirAll(filepath.Join(sourcePath, "BDMV", "PLAYLIST"), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}

	h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{
		items: []media.SourceEntry{{ID: sourceID, Name: sourceID, Path: sourcePath, Type: media.SourceBDMV}},
	}, stubPlaylistInspector{})

	oversized := `{"sourceId":"OversizedDisc","rawText":"` + strings.Repeat("A", 3<<20) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", strings.NewReader(oversized))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Resolve(w, req)

	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d: %s", w.Code, w.Body.String())
	}
	var errResp apierror.Response
	if err := json.NewDecoder(w.Body).Decode(&errResp); err != nil {
		t.Fatalf("decode json error failed: %v", err)
	}
	if errResp.Error.Code != "request_too_large" {
		t.Fatalf("expected request_too_large code, got %+v", errResp)
	}
}

func TestOverlayResolveTrackNamesHardenedAlignment(t *testing.T) {
	t.Run("realigns with LCS when MakeMKV has extra discrete track in middle", func(t *testing.T) {
		base := []resolveTrack{
			{ID: "A1", Name: "MKV Eng", Language: "eng"},
			{ID: "A2", Name: "MKV Fre 7.1", Language: "fre"},
			{ID: "A3", Name: "MKV Fre 5.1", Language: "fre"},
			{ID: "A4", Name: "MKV Spa", Language: "spa"},
			{ID: "A5", Name: "MKV Ger", Language: "ger"},
			{ID: "A6", Name: "MKV Chi", Language: "chi"},
		}
		labels := []string{"Eng Atmos", "French DDP", "Spanish DTS", "German DDP", "公映国语"}
		bdLangs := []string{"English", "French", "Spanish", "German", "Chinese"}

		got, matched, mismatch := overlayResolveTrackNames(base, labels, bdLangs)
		if !mismatch || matched != 5 {
			t.Fatalf("expected mismatch=true matched=5, got mismatch=%v matched=%d", mismatch, matched)
		}
		wantNames := []string{"Eng Atmos", "French DDP", "MKV Fre 5.1", "Spanish DTS", "German DDP", "公映国语"}
		gotNames := []string{got[0].Name, got[1].Name, got[2].Name, got[3].Name, got[4].Name, got[5].Name}
		if !equalStringSlices(gotNames, wantNames) {
			t.Fatalf("expected aligned names %+v, got %+v", wantNames, gotNames)
		}
	})

	t.Run("realigns with LCS when BDInfo has an extra track", func(t *testing.T) {
		base := []resolveTrack{
			{ID: "S1", Name: "MKV Eng", Language: "eng"},
			{ID: "S2", Name: "MKV Chi", Language: "chi"},
		}
		labels := []string{"English PGS", "French PGS", "简体特效"}
		bdLangs := []string{"English", "French", "Chinese"}

		got, matched, mismatch := overlayResolveTrackNames(base, labels, bdLangs)
		if !mismatch || matched != 2 {
			t.Fatalf("expected mismatch=true matched=2, got mismatch=%v matched=%d", mismatch, matched)
		}
		if got[0].Name != "English PGS" || got[1].Name != "简体特效" {
			t.Fatalf("unexpected aligned subtitle names: %+v", got)
		}
	})

	t.Run("refuses blind overwrite on equal count with completely mismatched languages and logs warning", func(t *testing.T) {
		inputRoot := t.TempDir()
		sourceID := "WrongBDInfoDisc"
		sourcePath := filepath.Join(inputRoot, sourceID)
		playlistPath := filepath.Join(sourcePath, "BDMV", "PLAYLIST", "00800.MPLS")
		if err := os.MkdirAll(filepath.Dir(playlistPath), 0o755); err != nil {
			t.Fatalf("mkdir failed: %v", err)
		}
		if err := os.WriteFile(playlistPath, buildTestMPLS([]string{"00005"}), 0o644); err != nil {
			t.Fatalf("write file failed: %v", err)
		}

		var logBuf bytes.Buffer
		restoreLogs := captureStandardLogger(&logBuf)
		defer restoreLogs()

		h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{
			items: []media.SourceEntry{{ID: sourceID, Name: sourceID, Path: sourcePath, Type: media.SourceBDMV}},
		}, stubPlaylistInspector{
			result: MakeMKVInspection{
				PlaylistName: "00800.MPLS",
				Audio: []resolveTrack{
					{ID: "A1", Name: "MKV English", Language: "eng", SourceIndex: 0},
					{ID: "A2", Name: "MKV French", Language: "fre", SourceIndex: 1},
					{ID: "A3", Name: "MKV German", Language: "ger", SourceIndex: 2},
				},
			},
		})

		raw := "PLAYLIST REPORT:\nName: 00800.MPLS\nAUDIO:\nDTS-HD Master Audio  Japanese  2000 kbps  5.1\nDolby Digital Audio  Korean  640 kbps  5.1\nDolby TrueHD Audio  Chinese  3000 kbps  7.1 / 国语"
		reqBody, _ := json.Marshal(map[string]string{"sourceId": sourceID, "rawText": raw})
		req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", bytes.NewReader(reqBody))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.Resolve(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected status %d, got %d: %s", http.StatusOK, w.Code, w.Body.String())
		}
		var body struct {
			Draft struct {
				Audio []struct {
					Name string `json:"name"`
				} `json:"audio"`
			} `json:"draft"`
		}
		if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
			t.Fatalf("decode failed: %v", err)
		}
		gotNames := []string{body.Draft.Audio[0].Name, body.Draft.Audio[1].Name, body.Draft.Audio[2].Name}
		if !equalStringSlices(gotNames, []string{"MKV English", "MKV French", "MKV German"}) {
			t.Fatalf("expected MakeMKV names preserved when languages completely mismatch, got %+v", gotNames)
		}
		if !strings.Contains(logBuf.String(), "audio track alignment mismatch") {
			t.Fatalf("expected alignment mismatch log warning, got %q", logBuf.String())
		}
	})

	t.Run("preserves base track name when bdinfo label at matched index is empty", func(t *testing.T) {
		base := []resolveTrack{
			{ID: "A1", Name: "Track 1", Language: "eng"},
			{ID: "A2", Name: "Track 2", Language: "jpn"},
			{ID: "A3", Name: "Track 3", Language: "eng"},
		}
		labels := []string{"English Main", "", "Commentary"}
		bdLangs := []string{"English", "Japanese", "English"}

		got, matched, mismatch := overlayResolveTrackNames(base, labels, bdLangs)
		if mismatch || matched != 3 {
			t.Fatalf("expected mismatch=false matched=3, got mismatch=%v matched=%d", mismatch, matched)
		}
		wantNames := []string{"English Main", "Track 2", "Commentary"}
		gotNames := []string{got[0].Name, got[1].Name, got[2].Name}
		if !equalStringSlices(gotNames, wantNames) {
			t.Fatalf("expected preserved empty label alignment %+v, got %+v", wantNames, gotNames)
		}
	})

	t.Run("realigns equal count with 1-dropped and 1-inserted shift via LCS", func(t *testing.T) {
		base := []resolveTrack{
			{ID: "A1", Name: "MKV Eng", Language: "eng"},
			{ID: "A2", Name: "MKV Fre", Language: "fre"},
			{ID: "A3", Name: "MKV Chi", Language: "chi"},
		}
		labels := []string{"Eng Atmos", "国语配音", "Jpn LPCM"}
		bdLangs := []string{"English", "Chinese", "Japanese"}

		got, matched, mismatch := overlayResolveTrackNames(base, labels, bdLangs)
		if !mismatch || matched != 2 {
			t.Fatalf("expected mismatch=true matched=2, got mismatch=%v matched=%d", mismatch, matched)
		}
		wantNames := []string{"Eng Atmos", "MKV Fre", "国语配音"}
		gotNames := []string{got[0].Name, got[1].Name, got[2].Name}
		if !equalStringSlices(gotNames, wantNames) {
			t.Fatalf("expected shifted LCS alignment %+v, got %+v", wantNames, gotNames)
		}
	})
}

type lookupOnlySourceScanner struct {
	entry media.SourceEntry
}

func (lookupOnlySourceScanner) Scan(string) ([]media.SourceEntry, error) {
	return nil, os.ErrPermission
}

func (s lookupOnlySourceScanner) Lookup(_ string, id string) (media.SourceEntry, bool, error) {
	if id == s.entry.ID {
		return s.entry, true, nil
	}
	return media.SourceEntry{}, false, nil
}

func TestSourcesHandlerResolveWarningsAndDVUpgrade(t *testing.T) {
	t.Run("emits multi-angle, codec, resolution, dv upgrade, and audio alignment warnings", func(t *testing.T) {
		inputRoot := t.TempDir()
		sourceID := "2024/Disc"
		sourcePath := filepath.Join(inputRoot, sourceID)
		if err := os.MkdirAll(filepath.Join(sourcePath, "BDMV", "PLAYLIST"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sourcePath, "BDMV", "PLAYLIST", "00800.MPLS"), []byte("mpls"), 0o644); err != nil {
			t.Fatal(err)
		}

		h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{
			items: []media.SourceEntry{{ID: sourceID, Name: "Disc", Path: sourcePath, Type: media.SourceBDMV}},
		}, stubPlaylistInspector{
			result: MakeMKVInspection{
				PlaylistName: "00800.MPLS",
				TitleID:      3,
				AngleCount:   2,
				Video: guiserver.VisibleVideo{
					Codec:       "MPEG-4 AVC",
					Resolution:  "1920x1080",
					DolbyVision: true,
				},
				Audio: []resolveTrack{
					{ID: "A1", Name: "MKV TrueHD", Language: "eng", CodecLabel: "TrueHD.7.1", SourceIndex: 0},
					{ID: "A2", Name: "MKV DD 2.0", Language: "eng", CodecLabel: "DD.2.0", SourceIndex: 1},
				},
			},
		})

		raw := strings.Join([]string{
			"PLAYLIST REPORT:",
			"Name: 00800.MPLS",
			"VIDEO:",
			"MPEG-H HEVC Video  60000 kbps  2160p / 23.976 fps / 16:9 / HDR10+",
			"AUDIO:",
			"Dolby TrueHD Audio  English  3000 kbps  7.1 / English Main",
			"Dolby Digital Audio  English  640 kbps  5.1 / English 5.1",
			"Dolby Digital Audio  English  192 kbps  2.0 / English Commentary",
		}, "\n")
		body, _ := json.Marshal(map[string]string{"sourceId": sourceID, "rawText": raw})
		req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.Resolve(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
		}
		var resp struct {
			Draft struct {
				DVMergeEnabled bool `json:"dvMergeEnabled"`
				Video          struct {
					HDRType string `json:"hdrType"`
				} `json:"video"`
				Audio []struct {
					Name string `json:"name"`
				} `json:"audio"`
			} `json:"draft"`
			Warnings []ResolveWarning `json:"warnings"`
		}
		if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
			t.Fatal(err)
		}
		if !resp.Draft.DVMergeEnabled {
			t.Fatal("expected MakeMKV Dolby Vision detection to enable dvMergeEnabled")
		}
		if resp.Draft.Video.HDRType != "DV.HDR10+" {
			t.Fatalf("expected HDRType=DV.HDR10+, got %q", resp.Draft.Video.HDRType)
		}
		if got := []string{resp.Draft.Audio[0].Name, resp.Draft.Audio[1].Name}; !equalStringSlices(got, []string{"English Dolby TrueHD Audio", "English Commentary"}) {
			t.Fatalf("expected weighted audio alignment to pick 2.0 commentary over 5.1, got %+v", got)
		}
		codes := make(map[string]bool, len(resp.Warnings))
		for _, warn := range resp.Warnings {
			codes[warn.Code] = true
		}
		for _, want := range []string{"multi_angle_playlist", "video_codec_mismatch", "video_resolution_mismatch", "video_dv_mismatch", "audio_alignment_mismatch"} {
			if !codes[want] {
				t.Fatalf("expected warning %q, got %+v", want, resp.Warnings)
			}
		}
	})

	t.Run("treats 1080i bdinfo and 1920x1080 makemkv as matching resolution and upgrades empty hdr to DV.HDR", func(t *testing.T) {
		inputRoot := t.TempDir()
		sourceID := "Interlaced"
		sourcePath := filepath.Join(inputRoot, sourceID)
		if err := os.MkdirAll(filepath.Join(sourcePath, "BDMV", "PLAYLIST"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sourcePath, "BDMV", "PLAYLIST", "00001.MPLS"), []byte("mpls"), 0o644); err != nil {
			t.Fatal(err)
		}

		h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{
			items: []media.SourceEntry{{ID: sourceID, Name: "Disc", Path: sourcePath, Type: media.SourceBDMV}},
		}, stubPlaylistInspector{
			result: MakeMKVInspection{
				PlaylistName: "00001.MPLS",
				Video: guiserver.VisibleVideo{
					Codec:       "HEVC",
					Resolution:  "1920x1080",
					DolbyVision: true,
				},
				Audio: []resolveTrack{{ID: "A1", Name: "English", Language: "eng", SourceIndex: 0}},
			},
		})

		raw := "PLAYLIST REPORT:\nName: 00001.MPLS\nVIDEO:\nMPEG-H HEVC Video  30000 kbps  1080i / 29.970 fps\nAUDIO:\nLPCM Audio  English  2.0"
		body, _ := json.Marshal(map[string]string{"sourceId": sourceID, "rawText": raw})
		req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.Resolve(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
		}
		var resp resolveSourceResponse
		if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
			t.Fatal(err)
		}
		if resp.Draft.Video.HDRType != "DV.HDR" {
			t.Fatalf("expected empty HDR upgraded to DV.HDR, got %q", resp.Draft.Video.HDRType)
		}
		for _, warn := range resp.Warnings {
			if warn.Code == "video_resolution_mismatch" {
				t.Fatalf("did not expect video_resolution_mismatch for 1080i vs 1920x1080, got %+v", resp.Warnings)
			}
			if warn.Code == "video_dv_mismatch" && warn.Params["source"] != "makemkv" {
				t.Fatalf("expected video_dv_mismatch params source=makemkv, got %+v", warn)
			}
		}
	})

	t.Run("warns when BDInfo claims Dolby Vision but MakeMKV does not detect it", func(t *testing.T) {
		inputRoot := t.TempDir()
		sourceID := "NoDV"
		sourcePath := filepath.Join(inputRoot, sourceID)
		if err := os.MkdirAll(filepath.Join(sourcePath, "BDMV", "PLAYLIST"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sourcePath, "BDMV", "PLAYLIST", "00002.MPLS"), []byte("mpls"), 0o644); err != nil {
			t.Fatal(err)
		}

		h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{
			items: []media.SourceEntry{{ID: sourceID, Name: "Disc", Path: sourcePath, Type: media.SourceBDMV}},
		}, stubPlaylistInspector{
			result: MakeMKVInspection{
				PlaylistName: "00002.MPLS",
				Video:        guiserver.VisibleVideo{Codec: "HEVC", Resolution: "3840x2160", DolbyVision: false},
				Audio:        []resolveTrack{{ID: "A1", Name: "English", Language: "eng", SourceIndex: 0}},
			},
		})

		raw := "PLAYLIST REPORT:\nName: 00002.MPLS\nVIDEO:\nMPEG-H HEVC Video  60000 kbps  2160p / 23.976 fps / Dolby Vision\nAUDIO:\nDolby TrueHD Audio  English  7.1"
		body, _ := json.Marshal(map[string]string{"sourceId": sourceID, "rawText": raw})
		req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.Resolve(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
		}
		var resp resolveSourceResponse
		if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, warn := range resp.Warnings {
			if warn.Code == "video_dv_mismatch" {
				found = true
				if warn.Params["source"] != "bdinfo" {
					t.Fatalf("expected video_dv_mismatch params source=bdinfo, got %+v", warn)
				}
			}
		}
		if !found {
			t.Fatalf("expected video_dv_mismatch warning, got %+v", resp.Warnings)
		}
	})
}

func TestOverlayAudioTrackNamesNeverOverwritesConflictingLanguage(t *testing.T) {
	base := []resolveTrack{
		{ID: "A1", Name: "MKV Eng", Language: "eng", CodecLabel: "TrueHD.7.1"},
		{ID: "A2", Name: "MKV Chi", Language: "chi", CodecLabel: "DTS-HD.MA.5.1"},
		{ID: "A3", Name: "MKV Jpn", Language: "jpn", CodecLabel: "LPCM.2.0"},
	}
	labels := []string{"English Main", "国语配音", "Deutsch"}
	bdLangs := []string{"English", "Chinese", "German"}

	got, matched, mismatch := overlayAudioTrackNames(base, labels, bdLangs, nil, nil)
	if !mismatch || matched != 2 {
		t.Fatalf("expected mismatch=true matched=2, got mismatch=%v matched=%d", mismatch, matched)
	}
	wantNames := []string{"English Main", "国语配音", "MKV Jpn"}
	gotNames := []string{got[0].Name, got[1].Name, got[2].Name}
	if !equalStringSlices(gotNames, wantNames) {
		t.Fatalf("expected conflicting language NOT overwritten, got %+v want %+v", gotNames, wantNames)
	}
}

func TestOverlayAudioTrackNamesUsesCodecAndChannelsWhenAvailable(t *testing.T) {
	base := []resolveTrack{
		{ID: "A1", Name: "MKV TrueHD", Language: "eng", CodecLabel: "TrueHD.7.1"},
		{ID: "A2", Name: "MKV DD 2.0", Language: "eng", CodecLabel: "DD.2.0"},
	}
	labels := []string{"Eng TrueHD 7.1", "Eng DD 5.1", "Eng DD 2.0"}
	bdLangs := []string{"English", "English", "English"}
	bdCodecs := []string{"TrueHD", "DD", "DD"}
	bdChannels := []string{"7.1", "5.1", "2.0"}

	got, matched, mismatch := overlayAudioTrackNames(base, labels, bdLangs, bdCodecs, bdChannels)
	if !mismatch || matched != 2 {
		t.Fatalf("expected mismatch=true matched=2, got mismatch=%v matched=%d", mismatch, matched)
	}
	wantNames := []string{"Eng TrueHD 7.1", "Eng DD 2.0"}
	gotNames := []string{got[0].Name, got[1].Name}
	if !equalStringSlices(gotNames, wantNames) {
		t.Fatalf("expected codec/channel tie-breaker to pick 2.0 over 5.1, got %+v want %+v", gotNames, wantNames)
	}
}

func TestSourcesHandlerResolveUsesSourceLookupFastPath(t *testing.T) {
	inputRoot := t.TempDir()
	sourcePath := filepath.Join(inputRoot, "Movie", "bdmv")
	if err := os.MkdirAll(filepath.Join(sourcePath, "playlist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourcePath, "playlist", "00800.mpls"), []byte("mpls"), 0o644); err != nil {
		t.Fatal(err)
	}

	h := NewSourcesHandler(inputRoot, "/remux", lookupOnlySourceScanner{
		entry: media.SourceEntry{ID: "Movie", Name: "Movie", Path: sourcePath, Type: media.SourceBDMV},
	}, stubPlaylistInspector{
		result: MakeMKVInspection{
			PlaylistName: "00800.MPLS",
			Audio:        []resolveTrack{{ID: "A1", Name: "English", Language: "eng", SourceIndex: 0}},
		},
	})

	raw := "PLAYLIST REPORT:\nName: 00800.MPLS\nAUDIO:\nDolby TrueHD Audio  English  7.1 / English Main"
	body, _ := json.Marshal(map[string]string{"sourceId": "Movie", "rawText": raw})
	req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Resolve(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected SourceLookup fast path + case-insensitive playlist to succeed, got %d: %s", w.Code, w.Body.String())
	}
}

func TestSourcesHandlerResolveVideoDefaultNameAndDVProfile(t *testing.T) {
	setupDisc := func(t *testing.T, sourceID string) string {
		t.Helper()
		inputRoot := t.TempDir()
		sourcePath := filepath.Join(inputRoot, sourceID)
		if err := os.MkdirAll(filepath.Join(sourcePath, "BDMV", "PLAYLIST"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sourcePath, "BDMV", "PLAYLIST", "00800.MPLS"), []byte("mpls"), 0o644); err != nil {
			t.Fatal(err)
		}
		return inputRoot
	}

	cases := []struct {
		name        string
		rawBDInfo   string
		video       guiserver.VisibleVideo
		wantName    string
		wantProfile string
		wantHDRType string
		wantCodec   string
		wantRes     string
	}{
		{
			name: "MakeMKV P7 FEL with BDInfo generic DV",
			rawBDInfo: strings.Join([]string{
				"PLAYLIST REPORT:",
				"Name: 00800.MPLS",
				"VIDEO:",
				"MPEG-H HEVC Video  44336 kbps  2160p / 23.976 fps / HDR10 / BT.2020",
				"* MPEG-H HEVC Video  4970 kbps  1080p / 23.976 fps / Dolby Vision Enhancement Layer",
			}, "\n"),
			video: guiserver.VisibleVideo{
				Codec:       "HEVC",
				Resolution:  "2160p",
				DolbyVision: true,
				DVProfile:   "P7 FEL",
			},
			wantName:    "HEVC / 2160p / DV.HDR (P7 FEL)",
			wantProfile: "P7 FEL",
			wantHDRType: "DV.HDR",
			wantCodec:   "HEVC",
			wantRes:     "2160p",
		},
		{
			name: "MakeMKV P7 MEL overrides BDInfo FEL",
			rawBDInfo: strings.Join([]string{
				"PLAYLIST REPORT:",
				"Name: 00800.MPLS",
				"VIDEO:",
				"MPEG-H HEVC Video  44336 kbps  2160p / 23.976 fps / HDR10 / BT.2020",
				"* MPEG-H HEVC Video  1200 kbps  1080p / 23.976 fps / Dolby Vision FEL",
			}, "\n"),
			video: guiserver.VisibleVideo{
				Codec:       "HEVC",
				Resolution:  "2160p",
				DolbyVision: true,
				DVProfile:   "P7 MEL",
			},
			wantName:    "HEVC / 2160p / DV.HDR (P7 MEL)",
			wantProfile: "P7 MEL",
			wantHDRType: "DV.HDR",
			wantCodec:   "HEVC",
			wantRes:     "2160p",
		},
		{
			name: "MakeMKV DV upgrade from HDR10 BDInfo sets DV.HDR and P7 FEL",
			rawBDInfo: strings.Join([]string{
				"PLAYLIST REPORT:",
				"Name: 00800.MPLS",
				"VIDEO:",
				"MPEG-H HEVC Video  44336 kbps  2160p / 23.976 fps / HDR10 / BT.2020",
			}, "\n"),
			video: guiserver.VisibleVideo{
				Codec:       "HEVC",
				Resolution:  "2160p",
				DolbyVision: true,
				DVProfile:   "P7 FEL",
			},
			wantName:    "HEVC / 2160p / DV.HDR (P7 FEL)",
			wantProfile: "P7 FEL",
			wantHDRType: "DV.HDR",
			wantCodec:   "HEVC",
			wantRes:     "2160p",
		},
		{
			name: "MakeMKV DolbyVision false suppresses stale BDInfo FEL",
			rawBDInfo: strings.Join([]string{
				"PLAYLIST REPORT:",
				"Name: 00800.MPLS",
				"VIDEO:",
				"MPEG-H HEVC Video  44336 kbps  2160p / 23.976 fps / HDR10 / BT.2020",
				"* MPEG-H HEVC Video  4970 kbps  1080p / 23.976 fps / Dolby Vision FEL",
			}, "\n"),
			video: guiserver.VisibleVideo{
				Codec:       "HEVC",
				Resolution:  "2160p",
				DolbyVision: false,
				DVProfile:   "",
			},
			wantName:    "HEVC / 2160p / DV.HDR",
			wantProfile: "",
			wantHDRType: "DV.HDR",
			wantCodec:   "HEVC",
			wantRes:     "2160p",
		},
		{
			name: "Generic DV without profile",
			rawBDInfo: strings.Join([]string{
				"PLAYLIST REPORT:",
				"Name: 00800.MPLS",
				"VIDEO:",
				"MPEG-H HEVC Video  44336 kbps  2160p / 23.976 fps / HDR10 / BT.2020",
				"* MPEG-H HEVC Video  4970 kbps  1080p / 23.976 fps / Dolby Vision Enhancement Layer",
			}, "\n"),
			video: guiserver.VisibleVideo{
				Codec:       "HEVC",
				Resolution:  "2160p",
				DolbyVision: true,
			},
			wantName:    "HEVC / 2160p / DV.HDR",
			wantProfile: "",
			wantHDRType: "DV.HDR",
			wantCodec:   "HEVC",
			wantRes:     "2160p",
		},
		{
			name: "HDR10 only",
			rawBDInfo: strings.Join([]string{
				"PLAYLIST REPORT:",
				"Name: 00800.MPLS",
				"VIDEO:",
				"MPEG-H HEVC Video  44336 kbps  2160p / 23.976 fps / HDR10 / BT.2020",
			}, "\n"),
			video: guiserver.VisibleVideo{
				Codec:      "HEVC",
				Resolution: "2160p",
			},
			wantName:    "HEVC / 2160p / HDR",
			wantProfile: "",
			wantHDRType: "HDR",
			wantCodec:   "HEVC",
			wantRes:     "2160p",
		},
		{
			name: "SDR fallback to MakeMKV AVC and 1080p when BDInfo omits VIDEO",
			rawBDInfo: strings.Join([]string{
				"PLAYLIST REPORT:",
				"Name: 00800.MPLS",
				"AUDIO:",
				"LPCM Audio  English  2.0",
			}, "\n"),
			video: guiserver.VisibleVideo{
				Codec:      "MPEG-4 AVC",
				Resolution: "1920x1080",
			},
			wantName:    "AVC / 1080p",
			wantProfile: "",
			wantHDRType: "",
			wantCodec:   "AVC",
			wantRes:     "1080p",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sourceID := "Disc"
			inputRoot := setupDisc(t, sourceID)
			sourcePath := filepath.Join(inputRoot, sourceID)

			h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{
				items: []media.SourceEntry{{ID: sourceID, Name: sourceID, Path: sourcePath, Type: media.SourceBDMV}},
			}, stubPlaylistInspector{
				result: MakeMKVInspection{
					PlaylistName: "00800.MPLS",
					Video:        tc.video,
					Audio:        []resolveTrack{{ID: "A1", Name: "English", Language: "eng", SourceIndex: 0}},
				},
			})

			body, _ := json.Marshal(map[string]string{"sourceId": sourceID, "rawText": tc.rawBDInfo})
			req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			h.Resolve(w, req)

			if w.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
			}

			var resp resolveSourceResponse
			if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
				t.Fatal(err)
			}
			if resp.Draft.Video.Name != tc.wantName {
				t.Fatalf("Draft.Video.Name = %q, want %q", resp.Draft.Video.Name, tc.wantName)
			}
			if resp.Draft.Video.DVProfile != tc.wantProfile {
				t.Fatalf("Draft.Video.DVProfile = %q, want %q", resp.Draft.Video.DVProfile, tc.wantProfile)
			}
			if resp.Draft.Video.HDRType != tc.wantHDRType {
				t.Fatalf("Draft.Video.HDRType = %q, want %q", resp.Draft.Video.HDRType, tc.wantHDRType)
			}
			if resp.Draft.Video.Codec != tc.wantCodec || resp.Draft.Video.Resolution != tc.wantRes {
				t.Fatalf("Codec/Resolution = (%q, %q), want (%q, %q)",
					resp.Draft.Video.Codec, resp.Draft.Video.Resolution, tc.wantCodec, tc.wantRes)
			}
		})
	}
}

func TestSourcesHandlerResolveExtractsMovieTitleUpToYear(t *testing.T) {
	const releaseName = "Spider-Man.Brand.New.Day.2026.UHD.BluRay.2160p.HEVC.Atmos.TrueHD7.1-nn@CHDBits"
	const wantTitle = "Spider-Man.Brand.New.Day.2026"

	cases := []struct {
		name          string
		sourceName    string
		rawBDInfo     string
		wantDiscTitle string
		wantDraft     string
	}{
		{
			name:       "release-style Disc Title",
			sourceName: "SpiderManDisc",
			rawBDInfo: strings.Join([]string{
				"DISC INFO:",
				"Disc Title:     " + releaseName,
				"PLAYLIST REPORT:",
				"Name: 00800.MPLS",
			}, "\n"),
			wantDiscTitle: wantTitle,
			wantDraft:     wantTitle,
		},
		{
			name:       "fallback to release-style source name when Disc Title is omitted",
			sourceName: releaseName,
			rawBDInfo: strings.Join([]string{
				"PLAYLIST REPORT:",
				"Name: 00800.MPLS",
			}, "\n"),
			wantDiscTitle: "",
			wantDraft:     wantTitle,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sourceID := "Disc"
			inputRoot := t.TempDir()
			sourcePath := filepath.Join(inputRoot, sourceID)
			if err := os.MkdirAll(filepath.Join(sourcePath, "BDMV", "PLAYLIST"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(sourcePath, "BDMV", "PLAYLIST", "00800.MPLS"), []byte("mpls"), 0o644); err != nil {
				t.Fatal(err)
			}

			h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{
				items: []media.SourceEntry{{ID: sourceID, Name: tc.sourceName, Path: sourcePath, Type: media.SourceBDMV}},
			}, stubPlaylistInspector{
				result: MakeMKVInspection{
					PlaylistName: "00800.MPLS",
					Audio:        []resolveTrack{{ID: "A1", Name: "English", Language: "eng", SourceIndex: 0}},
				},
			})

			body, _ := json.Marshal(map[string]string{"sourceId": sourceID, "rawText": tc.rawBDInfo})
			req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			h.Resolve(w, req)

			if w.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
			}

			var resp resolveSourceResponse
			if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
				t.Fatal(err)
			}
			if resp.BDInfo.DiscTitle != tc.wantDiscTitle {
				t.Fatalf("BDInfo.DiscTitle = %q, want %q", resp.BDInfo.DiscTitle, tc.wantDiscTitle)
			}
			if resp.Draft.Title != tc.wantDraft {
				t.Fatalf("Draft.Title = %q, want %q", resp.Draft.Title, tc.wantDraft)
			}
		})
	}
}

type blockingPlaylistInspector struct {
	started chan struct{}
	release chan struct{}
	called  int
}

func (b *blockingPlaylistInspector) Inspect(ctx context.Context, _, _ string) (MakeMKVInspection, error) {
	b.called++
	if b.started != nil {
		select {
		case <-b.started:
		default:
			close(b.started)
		}
	}
	if b.release != nil {
		select {
		case <-b.release:
		case <-ctx.Done():
			return MakeMKVInspection{}, ctx.Err()
		}
	}
	return MakeMKVInspection{
		PlaylistName: "00800.MPLS",
		Audio:        []resolveTrack{{ID: "A1", Name: "English", Language: "eng", SourceIndex: 0}},
	}, nil
}

type stubResolveGate struct {
	err error
}

func (g stubResolveGate) BeginResolve() (func(), error) {
	if g.err != nil {
		return nil, g.err
	}
	return func() {}, nil
}

func TestSourcesHandlerResolveRejectsWhenTaskAlreadyRunningWithoutInspecting(t *testing.T) {
	inputRoot := t.TempDir()
	isoPath := filepath.Join(inputRoot, "Movie.iso")
	if err := os.WriteFile(isoPath, []byte("iso"), 0o644); err != nil {
		t.Fatal(err)
	}

	inspector := &blockingPlaylistInspector{}
	h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{
		items: []media.SourceEntry{{ID: "Movie.iso", Name: "Movie", Path: isoPath, Type: media.SourceISO}},
	}, inspector)
	h.ResolveGate = stubResolveGate{err: remux.ErrTaskAlreadyRunning}

	req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", strings.NewReader(`{"sourceId":"Movie.iso","rawText":"PLAYLIST REPORT:\nName: 00800.MPLS"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Resolve(w, req)

	assertHandlerJSONError(t, w, http.StatusConflict, "task_already_running")
	if inspector.called != 0 {
		t.Fatalf("expected Inspector.Inspect not to be called when task is running, got %d calls", inspector.called)
	}
}

func TestSourcesHandlerResolveRejectsConcurrentResolveAndReleasesAfterFinish(t *testing.T) {
	inputRoot := t.TempDir()
	isoPath := filepath.Join(inputRoot, "Movie.iso")
	if err := os.WriteFile(isoPath, []byte("iso"), 0o644); err != nil {
		t.Fatal(err)
	}

	inspector := &blockingPlaylistInspector{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{
		items: []media.SourceEntry{{ID: "Movie.iso", Name: "Movie", Path: isoPath, Type: media.SourceISO}},
	}, inspector)

	firstDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", strings.NewReader(`{"sourceId":"Movie.iso","rawText":"PLAYLIST REPORT:\nName: 00800.MPLS"}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.Resolve(w, req)
		firstDone <- w
	}()

	<-inspector.started

	secondReq := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", strings.NewReader(`{"sourceId":"Movie.iso","rawText":"PLAYLIST REPORT:\nName: 00800.MPLS"}`))
	secondReq.Header.Set("Content-Type", "application/json")
	secondW := httptest.NewRecorder()
	h.Resolve(secondW, secondReq)
	assertHandlerJSONError(t, secondW, http.StatusConflict, "resolve_in_progress")

	close(inspector.release)
	firstW := <-firstDone
	if firstW.Code != http.StatusOK {
		t.Fatalf("expected first resolve to succeed, got %d: %s", firstW.Code, firstW.Body.String())
	}

	thirdReq := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", strings.NewReader(`{"sourceId":"Movie.iso","rawText":"PLAYLIST REPORT:\nName: 00800.MPLS"}`))
	thirdReq.Header.Set("Content-Type", "application/json")
	thirdW := httptest.NewRecorder()
	h.Resolve(thirdW, thirdReq)
	if thirdW.Code != http.StatusOK {
		t.Fatalf("expected resolve after completion to succeed, got %d: %s", thirdW.Code, thirdW.Body.String())
	}
}

func TestSourcesHandlerResolveRejectsEscapingPlaylistAndOpenPathSymlinks(t *testing.T) {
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

		inspector := &blockingPlaylistInspector{}
		h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{
			items: []media.SourceEntry{{ID: "Disc", Name: "Disc", Path: sourcePath, Type: media.SourceBDMV}},
		}, inspector)

		req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", strings.NewReader(`{"sourceId":"Disc","rawText":"PLAYLIST REPORT:\nName: 00800.MPLS"}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.Resolve(w, req)

		assertHandlerJSONError(t, w, http.StatusBadRequest, "invalid_source_path")
		if inspector.called != 0 {
			t.Fatalf("expected Inspector not to be called for escaping playlist symlink")
		}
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

		inspector := &blockingPlaylistInspector{}
		h := NewSourcesHandler(inputRoot, "/remux", stubSourceScanner{
			items: []media.SourceEntry{{ID: "Disc", Name: "Disc", Path: sourcePath, Type: media.SourceBDMV}},
		}, inspector)

		req := httptest.NewRequest(http.MethodPost, "/api/sources/resolve", strings.NewReader(`{"sourceId":"Disc","rawText":"PLAYLIST REPORT:\nName: 00800.MPLS"}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.Resolve(w, req)

		assertHandlerJSONError(t, w, http.StatusBadRequest, "invalid_source_path")
		if inspector.called != 0 {
			t.Fatalf("expected Inspector not to be called for escaping index.bdmv symlink")
		}
	})
}
