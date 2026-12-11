package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/guowanghushifu/mkv-maker/internal/http/apierror"
)

func decodeJSONBodyLimited(w http.ResponseWriter, r *http.Request, limit int64, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)

	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			apierror.Write(w, http.StatusRequestEntityTooLarge, "request_too_large", "request too large")
			return false
		}
		apierror.Write(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return false
	}

	return true
}
