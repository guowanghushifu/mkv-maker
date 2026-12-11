package middleware

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/guowanghushifu/mkv-maker/internal/http/apierror"
)

type stubCookieAuth struct {
	validResult bool
	validErr    error
}

func (s stubCookieAuth) Valid(token string) (bool, error) {
	if token == "" {
		return false, nil
	}
	return s.validResult, s.validErr
}

func TestRequireAuthAllowsRequestWithValidToken(t *testing.T) {
	mw := RequireAuth(stubCookieAuth{validResult: true})
	nextCalled := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodGet, "/api/jobs", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "token"})
	w := httptest.NewRecorder()

	mw(next).ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", w.Code)
	}
	if !nextCalled {
		t.Fatal("expected next handler to be called")
	}
}

func assertJSONErrorResponse(t *testing.T, w *httptest.ResponseRecorder, wantStatus int, wantCode, wantMessage string) {
	t.Helper()
	if w.Code != wantStatus {
		t.Fatalf("expected %d, got %d", wantStatus, w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("expected application/json content type, got %q", ct)
	}
	var errResp apierror.Response
	if err := json.NewDecoder(w.Body).Decode(&errResp); err != nil {
		t.Fatalf("failed to decode json error: %v", err)
	}
	if errResp.Error.Code != wantCode || errResp.Error.Message != wantMessage {
		t.Fatalf("unexpected error payload %+v, want code=%q message=%q", errResp, wantCode, wantMessage)
	}
}

func TestRequireAuthRejectsInvalidToken(t *testing.T) {
	mw := RequireAuth(stubCookieAuth{validResult: false})
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("expected next handler not to be called")
	})

	req := httptest.NewRequest(http.MethodGet, "/api/jobs", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "token"})
	w := httptest.NewRecorder()

	mw(next).ServeHTTP(w, req)

	assertJSONErrorResponse(t, w, http.StatusUnauthorized, "unauthorized", "unauthorized")
}

func TestRequireAuthReturnsInternalServerErrorWhenValidationFails(t *testing.T) {
	mw := RequireAuth(stubCookieAuth{validErr: errors.New("boom")})
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("expected next handler not to be called")
	})

	req := httptest.NewRequest(http.MethodGet, "/api/jobs", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "token"})
	w := httptest.NewRecorder()

	mw(next).ServeHTTP(w, req)

	assertJSONErrorResponse(t, w, http.StatusInternalServerError, "internal_error", "internal server error")
}

func TestRequireAuthRejectsMissingCookie(t *testing.T) {
	mw := RequireAuth(stubCookieAuth{validResult: true})
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("expected next handler not to be called")
	})

	req := httptest.NewRequest(http.MethodGet, "/api/jobs", nil)
	w := httptest.NewRecorder()

	mw(next).ServeHTTP(w, req)

	assertJSONErrorResponse(t, w, http.StatusUnauthorized, "unauthorized", "unauthorized")
}

func TestRequireAuthReturnsInternalServerErrorWhenAuthNil(t *testing.T) {
	mw := RequireAuth(nil)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("expected next handler not to be called")
	})

	req := httptest.NewRequest(http.MethodGet, "/api/jobs", nil)
	w := httptest.NewRecorder()

	mw(next).ServeHTTP(w, req)

	assertJSONErrorResponse(t, w, http.StatusInternalServerError, "internal_error", "internal server error")
}
