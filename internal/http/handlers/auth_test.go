package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	authpkg "github.com/guowanghushifu/mkv-maker/internal/auth"
	"github.com/guowanghushifu/mkv-maker/internal/http/apierror"
	"github.com/guowanghushifu/mkv-maker/internal/http/middleware"
)

type stubTokenManager struct {
	issueToken string
	issueErr   error
	validOK    bool
	validErr   error
}

func (s stubTokenManager) Issue() (string, error) {
	return s.issueToken, s.issueErr
}

func (s stubTokenManager) Valid(string) (bool, error) {
	return s.validOK, s.validErr
}

func TestAuthHandlerLoginSetsSignedCookieAndSessionPayload(t *testing.T) {
	auth := authpkg.NewCookieAuth("secret", time.Hour)
	handler := &AuthHandler{
		AppPassword:   "secret",
		Auth:          auth,
		OutputDir:     "/custom/remux",
		SessionMaxAge: 3600,
	}

	req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"password":"secret"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.Login(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("expected application/json content type, got %q", ct)
	}

	var body sessionResponse
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if !body.Authenticated || body.OutputDir != "/custom/remux" {
		t.Fatalf("unexpected login body %+v", body)
	}

	cookies := w.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Value == "" {
		t.Fatal("expected signed auth cookie")
	}
	if cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("expected SameSiteStrictMode cookie, got %v", cookies[0].SameSite)
	}

	valid, err := auth.Valid(cookies[0].Value)
	if err != nil {
		t.Fatalf("Valid returned error: %v", err)
	}
	if !valid {
		t.Fatal("expected issued cookie token to validate")
	}
}

func TestAuthHandlerLoginSetsSecureCookieWhenConfigured(t *testing.T) {
	auth := authpkg.NewCookieAuth("secret", time.Hour)
	handler := &AuthHandler{
		AppPassword:   "secret",
		Auth:          auth,
		SessionMaxAge: 3600,
		SessionSecure: true,
	}

	req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"password":"secret"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.Login(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure {
		t.Fatalf("expected one secure cookie, got %+v", cookies)
	}
}

func TestAuthHandlerLoginRejectsWrongPasswordWithJSONError(t *testing.T) {
	auth := authpkg.NewCookieAuth("secret", time.Hour)
	handler := &AuthHandler{
		AppPassword: "secret",
		Auth:        auth,
	}

	req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"password":"wrong"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.Login(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("expected application/json content type, got %q", ct)
	}
	var errResp apierror.Response
	if err := json.NewDecoder(w.Body).Decode(&errResp); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if errResp.Error.Code != "unauthorized" || errResp.Error.Message != "unauthorized" {
		t.Fatalf("unexpected error payload %+v", errResp)
	}
}

func TestAuthHandlerSessionWithoutCookieReturnsUnauthenticated(t *testing.T) {
	auth := authpkg.NewCookieAuth("secret", time.Hour)
	handler := &AuthHandler{
		AppPassword: "secret",
		Auth:        auth,
		OutputDir:   "/secret/remux",
	}

	req := httptest.NewRequest(http.MethodGet, "/api/session", nil)
	w := httptest.NewRecorder()
	handler.Session(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("expected Cache-Control no-store, got %q", cc)
	}

	var raw map[string]any
	if err := json.NewDecoder(w.Body).Decode(&raw); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if raw["authenticated"] != false {
		t.Fatalf("expected authenticated false, got %+v", raw)
	}
	if _, exists := raw["outputDir"]; exists {
		t.Fatalf("expected outputDir to be omitted when unauthenticated, got %+v", raw)
	}
}

func TestAuthHandlerSessionWithInvalidCookieReturnsUnauthenticated(t *testing.T) {
	auth := authpkg.NewCookieAuth("secret", time.Hour)
	handler := &AuthHandler{
		AppPassword: "secret",
		Auth:        auth,
		OutputDir:   "/remux",
	}

	req := httptest.NewRequest(http.MethodGet, "/api/session", nil)
	req.AddCookie(&http.Cookie{Name: middleware.SessionCookieName, Value: "invalid-token"})
	w := httptest.NewRecorder()
	handler.Session(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var body sessionResponse
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if body.Authenticated || body.OutputDir != "" {
		t.Fatalf("expected unauthenticated response without outputDir, got %+v", body)
	}
}

func TestAuthHandlerSessionWithValidCookieReturnsAuthenticatedAndOutputDir(t *testing.T) {
	auth := authpkg.NewCookieAuth("secret", time.Hour)
	token, err := auth.Issue()
	if err != nil {
		t.Fatalf("Issue returned error: %v", err)
	}
	handler := &AuthHandler{
		AppPassword: "secret",
		Auth:        auth,
		OutputDir:   "/media/remux",
	}

	req := httptest.NewRequest(http.MethodGet, "/api/session", nil)
	req.AddCookie(&http.Cookie{Name: middleware.SessionCookieName, Value: token})
	w := httptest.NewRecorder()
	handler.Session(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("expected Cache-Control no-store, got %q", cc)
	}

	var body sessionResponse
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if !body.Authenticated || body.OutputDir != "/media/remux" {
		t.Fatalf("unexpected authenticated session payload %+v", body)
	}
}

func TestAuthHandlerSessionReturnsJSONErrorWhenValidationFails(t *testing.T) {
	handler := &AuthHandler{
		AppPassword: "secret",
		Auth:        stubTokenManager{validErr: errors.New("boom")},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/session", nil)
	req.AddCookie(&http.Cookie{Name: middleware.SessionCookieName, Value: "token"})
	w := httptest.NewRecorder()
	handler.Session(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", w.Code)
	}
	var errResp apierror.Response
	if err := json.NewDecoder(w.Body).Decode(&errResp); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if errResp.Error.Code != "internal_error" {
		t.Fatalf("unexpected error payload %+v", errResp)
	}
}

func TestAuthHandlerLoginEnforcesRateLimitAndResetsOnSuccess(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	limiter := NewLoginRateLimiter()
	limiter.now = func() time.Time { return now }

	auth := authpkg.NewCookieAuth("secret", time.Hour)
	handler := &AuthHandler{
		AppPassword: "secret",
		Auth:        auth,
		Limiter:     limiter,
	}

	sendLogin := func(remoteAddr, password string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"password":"`+password+`"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = remoteAddr
		w := httptest.NewRecorder()
		handler.Login(w, req)
		return w
	}

	for i := 0; i < 5; i++ {
		w := sendLogin("192.168.1.50:1234", "wrong")
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i+1, w.Code)
		}
	}

	blocked := sendLogin("192.168.1.50:5678", "secret")
	if blocked.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after 5 failed attempts even with right password, got %d", blocked.Code)
	}
	if blocked.Header().Get("Retry-After") == "" {
		t.Fatal("expected Retry-After header on 429 response")
	}
	var errResp apierror.Response
	if err := json.NewDecoder(blocked.Body).Decode(&errResp); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if errResp.Error.Code != "too_many_requests" {
		t.Fatalf("expected too_many_requests code, got %+v", errResp)
	}

	// Another IP is unaffected.
	otherIP := sendLogin("192.168.1.51:1234", "secret")
	if otherIP.Code != http.StatusOK {
		t.Fatalf("expected different IP to succeed, got %d", otherIP.Code)
	}

	// After cooldown expires, valid login succeeds and resets failure count.
	now = now.Add(61 * time.Second)
	recovered := sendLogin("192.168.1.50:9999", "secret")
	if recovered.Code != http.StatusOK {
		t.Fatalf("expected login to succeed after cooldown, got %d", recovered.Code)
	}
}
