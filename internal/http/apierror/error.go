package apierror

import (
	"encoding/json"
	"net/http"
)

type Detail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Path    string `json:"path,omitempty"`
}

type Response struct {
	Error Detail `json:"error"`
}

func Write(w http.ResponseWriter, status int, code, message string) {
	write(w, status, Detail{
		Code:    code,
		Message: message,
	})
}

func WriteWithPath(w http.ResponseWriter, status int, code, message, path string) {
	write(w, status, Detail{
		Code:    code,
		Message: message,
		Path:    path,
	})
}

func write(w http.ResponseWriter, status int, detail Detail) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(Response{Error: detail})
}
