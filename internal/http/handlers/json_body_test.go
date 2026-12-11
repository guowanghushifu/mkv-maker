package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/guowanghushifu/mkv-maker/internal/http/apierror"
)

func TestDecodeJSONBodyLimitedRejectsOversizedPayload(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(`{"rawText":"`+strings.Repeat("a", 32)+`"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	var body struct {
		RawText string `json:"rawText"`
	}
	ok := decodeJSONBodyLimited(w, req, 16, &body)
	if ok {
		t.Fatal("expected oversized payload to be rejected")
	}
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("expected application/json content type, got %q", ct)
	}

	var errResp apierror.Response
	if err := json.NewDecoder(w.Body).Decode(&errResp); err != nil {
		t.Fatalf("failed to decode JSON error response: %v", err)
	}
	if errResp.Error.Code != "request_too_large" || errResp.Error.Message != "request too large" {
		t.Fatalf("unexpected error payload %+v", errResp)
	}
}

func TestDecodeJSONBodyLimitedRejectsMalformedJSONWithStructuredError(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(`{bad`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	var body struct {
		RawText string `json:"rawText"`
	}
	ok := decodeJSONBodyLimited(w, req, 1024, &body)
	if ok {
		t.Fatal("expected malformed payload to be rejected")
	}
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("expected application/json content type, got %q", ct)
	}

	var errResp apierror.Response
	if err := json.NewDecoder(w.Body).Decode(&errResp); err != nil {
		t.Fatalf("failed to decode JSON error response: %v", err)
	}
	if errResp.Error.Code != "invalid_request" || errResp.Error.Message != "invalid request" {
		t.Fatalf("unexpected error payload %+v", errResp)
	}
}

func TestDecodeJSONBodyLimitedEnforcesJSONContentType(t *testing.T) {
	for _, ct := range []string{"", "text/plain", "application/x-www-form-urlencoded", "multipart/form-data"} {
		req := httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(`{"rawText":"ok"}`))
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		w := httptest.NewRecorder()
		var body struct {
			RawText string `json:"rawText"`
		}
		if decodeJSONBodyLimited(w, req, 1024, &body) {
			t.Fatalf("expected Content-Type %q to be rejected", ct)
		}
		if w.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("Content-Type %q: expected 415, got %d", ct, w.Code)
		}
		var errResp apierror.Response
		if err := json.NewDecoder(w.Body).Decode(&errResp); err != nil {
			t.Fatalf("decode failed: %v", err)
		}
		if errResp.Error.Code != "unsupported_media_type" {
			t.Fatalf("expected unsupported_media_type, got %+v", errResp)
		}
	}

	req := httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(`{"rawText":"ok"}`))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	w := httptest.NewRecorder()
	var body struct {
		RawText string `json:"rawText"`
	}
	if !decodeJSONBodyLimited(w, req, 1024, &body) || body.RawText != "ok" {
		t.Fatalf("expected application/json; charset=utf-8 to succeed, got code=%d body=%+v", w.Code, body)
	}
}
