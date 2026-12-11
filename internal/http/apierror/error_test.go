package apierror

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWriteEncodesJSONErrorWithoutPath(t *testing.T) {
	w := httptest.NewRecorder()
	Write(w, http.StatusBadRequest, "invalid_request", "invalid request")

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("expected application/json content type, got %q", ct)
	}

	var raw map[string]map[string]any
	if err := json.NewDecoder(w.Body).Decode(&raw); err != nil {
		t.Fatalf("failed to decode json: %v", err)
	}
	errObj := raw["error"]
	if errObj["code"] != "invalid_request" {
		t.Fatalf("expected code invalid_request, got %v", errObj["code"])
	}
	if errObj["message"] != "invalid request" {
		t.Fatalf("expected message invalid request, got %v", errObj["message"])
	}
	if _, hasPath := errObj["path"]; hasPath {
		t.Fatalf("expected path field to be omitted, got %v", errObj["path"])
	}
}

func TestWriteWithPathIncludesPathWhenProvided(t *testing.T) {
	w := httptest.NewRecorder()
	WriteWithPath(w, http.StatusInternalServerError, "input_dir_not_found", "input directory does not exist", "/bd_input")

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected status 500, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("expected application/json content type, got %q", ct)
	}

	var body Response
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("failed to decode json: %v", err)
	}
	if body.Error.Code != "input_dir_not_found" {
		t.Fatalf("expected code input_dir_not_found, got %q", body.Error.Code)
	}
	if body.Error.Message != "input directory does not exist" {
		t.Fatalf("expected message, got %q", body.Error.Message)
	}
	if body.Error.Path != "/bd_input" {
		t.Fatalf("expected path /bd_input, got %q", body.Error.Path)
	}
}
