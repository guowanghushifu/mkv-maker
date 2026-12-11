package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/guowanghushifu/mkv-maker/internal/config"
	"github.com/guowanghushifu/mkv-maker/internal/http/apierror"
	"github.com/guowanghushifu/mkv-maker/internal/remux"
)

func TestNewListsISOSourcesWithoutMountSetup(t *testing.T) {
	inputRoot := t.TempDir()
	outputRoot := t.TempDir()
	dataRoot := t.TempDir()

	isoPath := filepath.Join(inputRoot, "Nightcrawler.iso")
	if err := os.WriteFile(isoPath, []byte("iso"), 0o644); err != nil {
		t.Fatal(err)
	}

	app, err := New(config.Config{
		AppPassword:   "secret",
		InputDir:      inputRoot,
		OutputDir:     outputRoot,
		DataDir:       dataRoot,
		SessionMaxAge: 3600,
	})
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}
	t.Cleanup(func() {
		_ = app.Close()
	})

	loginReq := httptest.NewRequest(http.MethodPost, "/api/login", nil)
	loginReq.Body = http.NoBody
	loginReq = withPassword(loginReq, `{"password":"secret"}`)
	loginRec := httptest.NewRecorder()
	app.Handler.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("expected login to succeed with 200, got %d: %s", loginRec.Code, loginRec.Body.String())
	}
	var loginBody struct {
		Authenticated bool   `json:"authenticated"`
		OutputDir     string `json:"outputDir"`
	}
	if err := json.NewDecoder(loginRec.Body).Decode(&loginBody); err != nil {
		t.Fatalf("failed to decode login response: %v", err)
	}
	if !loginBody.Authenticated || loginBody.OutputDir != outputRoot {
		t.Fatalf("unexpected login response %+v", loginBody)
	}
	cookies := loginRec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected auth cookie from login")
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/sources", nil)
	for _, cookie := range cookies {
		listReq.AddCookie(cookie)
	}
	listRec := httptest.NewRecorder()
	app.Handler.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("expected source list to succeed, got %d", listRec.Code)
	}

	var sources []struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		Path string `json:"path"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &sources); err != nil {
		t.Fatalf("failed to decode source list: %v", err)
	}
	if len(sources) != 1 {
		t.Fatalf("expected one source, got %+v", sources)
	}
	if sources[0].ID != "Nightcrawler.iso" || sources[0].Type != "iso" || sources[0].Path != isoPath {
		t.Fatalf("unexpected ISO source %+v", sources[0])
	}
}

func TestNewEndToEndSessionSourcesIdleJobAndRemovedRoutes(t *testing.T) {
	inputRoot := t.TempDir()
	outputRoot := t.TempDir()
	dataRoot := t.TempDir()

	bdmvRoot := filepath.Join(inputRoot, "2024", "Disc #1")
	if err := os.MkdirAll(filepath.Join(bdmvRoot, "BDMV", "PLAYLIST"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bdmvRoot, "BDMV", "index.bdmv"), []byte("index"), 0o644); err != nil {
		t.Fatal(err)
	}
	isoPath := filepath.Join(inputRoot, "sub", "Movie #1.iso")
	if err := os.MkdirAll(filepath.Dir(isoPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(isoPath, []byte("iso"), 0o644); err != nil {
		t.Fatal(err)
	}

	application, err := New(config.Config{
		AppPassword:   "secret",
		InputDir:      inputRoot,
		OutputDir:     outputRoot,
		DataDir:       dataRoot,
		SessionMaxAge: 3600,
	})
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}
	t.Cleanup(func() {
		_ = application.Close()
	})

	// 1. Anonymous GET /api/session -> 200 {authenticated: false}
	anonSessionRec := httptest.NewRecorder()
	application.Handler.ServeHTTP(anonSessionRec, httptest.NewRequest(http.MethodGet, "/api/session", nil))
	if anonSessionRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on anonymous /api/session, got %d", anonSessionRec.Code)
	}
	var anonSession map[string]any
	if err := json.NewDecoder(anonSessionRec.Body).Decode(&anonSession); err != nil {
		t.Fatal(err)
	}
	if anonSession["authenticated"] != false {
		t.Fatalf("expected authenticated=false, got %+v", anonSession)
	}
	if _, hasDir := anonSession["outputDir"]; hasDir {
		t.Fatalf("expected outputDir omitted when unauthenticated, got %+v", anonSession)
	}

	// 2. Anonymous GET /api/sources -> 401 JSON error
	anonSourcesRec := httptest.NewRecorder()
	application.Handler.ServeHTTP(anonSourcesRec, httptest.NewRequest(http.MethodGet, "/api/sources", nil))
	if anonSourcesRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on anonymous /api/sources, got %d", anonSourcesRec.Code)
	}
	var unauthErr apierror.Response
	if err := json.NewDecoder(anonSourcesRec.Body).Decode(&unauthErr); err != nil {
		t.Fatal(err)
	}
	if unauthErr.Error.Code != "unauthorized" {
		t.Fatalf("expected unauthorized JSON error code, got %+v", unauthErr)
	}

	// 3. Wrong password POST /api/login -> 401 JSON error
	badLoginReq := withPassword(httptest.NewRequest(http.MethodPost, "/api/login", nil), `{"password":"wrong"}`)
	badLoginRec := httptest.NewRecorder()
	application.Handler.ServeHTTP(badLoginRec, badLoginReq)
	if badLoginRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong password, got %d", badLoginRec.Code)
	}
	var badLoginErr apierror.Response
	if err := json.NewDecoder(badLoginRec.Body).Decode(&badLoginErr); err != nil {
		t.Fatal(err)
	}
	if badLoginErr.Error.Code != "unauthorized" {
		t.Fatalf("expected unauthorized JSON error code, got %+v", badLoginErr)
	}

	// 4. Valid POST /api/login -> 200 + cookie
	loginReq := withPassword(httptest.NewRequest(http.MethodPost, "/api/login", nil), `{"password":"secret"}`)
	loginRec := httptest.NewRecorder()
	application.Handler.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid login, got %d", loginRec.Code)
	}
	cookies := loginRec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected auth cookie")
	}

	withCookies := func(req *http.Request) *http.Request {
		for _, c := range cookies {
			req.AddCookie(c)
		}
		return req
	}

	// 5. Authenticated GET /api/session -> 200 {authenticated: true, outputDir}
	authSessionRec := httptest.NewRecorder()
	application.Handler.ServeHTTP(authSessionRec, withCookies(httptest.NewRequest(http.MethodGet, "/api/session", nil)))
	if authSessionRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on authenticated /api/session, got %d", authSessionRec.Code)
	}
	var authSession struct {
		Authenticated bool   `json:"authenticated"`
		OutputDir     string `json:"outputDir"`
	}
	if err := json.NewDecoder(authSessionRec.Body).Decode(&authSession); err != nil {
		t.Fatal(err)
	}
	if !authSession.Authenticated || authSession.OutputDir != outputRoot {
		t.Fatalf("unexpected authenticated session %+v", authSession)
	}

	// 6. GET /api/sources -> nested BDMV & ISO with relative-path IDs
	sourcesRec := httptest.NewRecorder()
	application.Handler.ServeHTTP(sourcesRec, withCookies(httptest.NewRequest(http.MethodGet, "/api/sources", nil)))
	if sourcesRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/sources, got %d", sourcesRec.Code)
	}
	var sources []struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	}
	if err := json.NewDecoder(sourcesRec.Body).Decode(&sources); err != nil {
		t.Fatal(err)
	}
	gotIDs := map[string]string{}
	for _, s := range sources {
		gotIDs[s.ID] = s.Type
	}
	if gotIDs["2024/Disc #1"] != "bdmv" || gotIDs["sub/Movie #1.iso"] != "iso" {
		t.Fatalf("expected relative-path source IDs, got %+v", gotIDs)
	}

	// 7. GET /api/jobs/current when idle -> 200 {job: null, logChunk: "", nextLogOffset: 0, logReset: true}
	currentRec := httptest.NewRecorder()
	application.Handler.ServeHTTP(currentRec, withCookies(httptest.NewRequest(http.MethodGet, "/api/jobs/current", nil)))
	if currentRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on idle /api/jobs/current, got %d", currentRec.Code)
	}
	var snapshot remux.CurrentSnapshot
	if err := json.NewDecoder(currentRec.Body).Decode(&snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Job != nil || snapshot.LogChunk != "" || snapshot.NextLogOffset != 0 || !snapshot.LogReset {
		t.Fatalf("unexpected idle snapshot %+v", snapshot)
	}

	// 8. Removed legacy endpoints return 404/405
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/logout"},
		{http.MethodGet, "/api/config"},
		{http.MethodPost, "/api/sources/scan"},
		{http.MethodPost, "/api/sources/disc-1/resolve"},
		{http.MethodPost, "/api/drafts/preview-filename"},
		{http.MethodGet, "/api/jobs/current/log"},
	} {
		rec := httptest.NewRecorder()
		application.Handler.ServeHTTP(rec, withCookies(httptest.NewRequest(tc.method, tc.path, nil)))
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("expected removed %s %s to return 404 or 405, got %d", tc.method, tc.path, rec.Code)
		}
	}
}

func withPassword(req *http.Request, body string) *http.Request {
	req.Header.Set("Content-Type", "application/json")
	req.Body = io.NopCloser(strings.NewReader(body))
	return req
}

func TestNewDisablesMakeMKVDateOverrideWhenPaidKeyIsSet(t *testing.T) {
	expireDate := time.Date(2026, 4, 11, 0, 0, 0, 0, time.UTC)
	application, err := New(config.Config{
		AppPassword:       "secret",
		InputDir:          t.TempDir(),
		OutputDir:         t.TempDir(),
		DataDir:           t.TempDir(),
		MakeMKVExpireDate: &expireDate,
		MakeMKVPaidKey:    "M-paid-key",
		SessionMaxAge:     3600,
	})
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}
	t.Cleanup(func() {
		_ = application.Close()
	})

	if application.playlistInspector.ExpireDate != nil {
		t.Fatalf("expected playlist inspector ExpireDate to be nil when paid key is set, got %v", application.playlistInspector.ExpireDate)
	}
	if got := application.remuxManager.MakeMKVExpireDate(); got != nil {
		t.Fatalf("expected remux manager MakeMKVExpireDate to be nil when paid key is set, got %v", got)
	}
}

func TestNewKeepsMakeMKVDateOverrideWhenPaidKeyIsUnset(t *testing.T) {
	expireDate := time.Date(2026, 4, 11, 0, 0, 0, 0, time.UTC)
	application, err := New(config.Config{
		AppPassword:       "secret",
		InputDir:          t.TempDir(),
		OutputDir:         t.TempDir(),
		DataDir:           t.TempDir(),
		MakeMKVExpireDate: &expireDate,
		SessionMaxAge:     3600,
	})
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}
	t.Cleanup(func() {
		_ = application.Close()
	})

	if application.playlistInspector.ExpireDate == nil || !application.playlistInspector.ExpireDate.Equal(expireDate) {
		t.Fatalf("expected playlist inspector ExpireDate %v, got %v", expireDate, application.playlistInspector.ExpireDate)
	}
	if got := application.remuxManager.MakeMKVExpireDate(); got == nil || !got.Equal(expireDate) {
		t.Fatalf("expected remux manager MakeMKVExpireDate %v, got %v", expireDate, got)
	}
}
