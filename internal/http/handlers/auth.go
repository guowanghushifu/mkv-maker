package handlers

import (
	"crypto/subtle"
	"encoding/json"
	"math"
	"net/http"
	"strconv"

	"github.com/guowanghushifu/mkv-maker/internal/http/apierror"
	"github.com/guowanghushifu/mkv-maker/internal/http/middleware"
)

type TokenManager interface {
	Issue() (string, error)
	Valid(token string) (bool, error)
}

type AuthHandler struct {
	AppPassword   string
	Auth          TokenManager
	Limiter       *LoginRateLimiter
	OutputDir     string
	SessionMaxAge int
	SessionSecure bool
}

type loginRequest struct {
	Password string `json:"password"`
}

type sessionResponse struct {
	Authenticated bool   `json:"authenticated"`
	OutputDir     string `json:"outputDir,omitempty"`
}

const loginBodyLimit = 4 << 10

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	var clientIP string
	if h.Limiter != nil {
		clientIP = h.Limiter.ClientIP(r)
		if allowed, retryAfter := h.Limiter.Allow(clientIP); !allowed {
			seconds := max(1, int(math.Ceil(retryAfter.Seconds())))
			w.Header().Set("Retry-After", strconv.Itoa(seconds))
			apierror.Write(w, http.StatusTooManyRequests, "too_many_requests", "too many failed login attempts, please try again later")
			return
		}
	}

	var req loginRequest
	if !decodeJSONBodyLimited(w, r, loginBodyLimit, &req) {
		return
	}

	if subtle.ConstantTimeCompare([]byte(req.Password), []byte(h.AppPassword)) != 1 {
		if h.Limiter != nil {
			h.Limiter.RecordFailure(clientIP)
		}
		apierror.Write(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return
	}
	if h.Limiter != nil {
		h.Limiter.RecordSuccess(clientIP)
	}

	if h.Auth == nil {
		apierror.Write(w, http.StatusInternalServerError, "session_create_failed", "failed to create session")
		return
	}

	token, err := h.Auth.Issue()
	if err != nil {
		apierror.Write(w, http.StatusInternalServerError, "session_create_failed", "failed to create session")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     middleware.SessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   h.SessionSecure,
		MaxAge:   h.SessionMaxAge,
		SameSite: http.SameSiteStrictMode,
	})
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(sessionResponse{
		Authenticated: true,
		OutputDir:     fallbackString(h.OutputDir, "/remux"),
	}); err != nil {
		apierror.Write(w, http.StatusInternalServerError, "encode_failed", "failed to encode response")
	}
}

func (h *AuthHandler) Session(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	w.Header().Set("Cache-Control", "no-store")

	cookie, err := r.Cookie(middleware.SessionCookieName)
	if err != nil {
		writeSessionJSON(w, sessionResponse{Authenticated: false})
		return
	}

	if h.Auth == nil {
		apierror.Write(w, http.StatusInternalServerError, "internal_error", "internal server error")
		return
	}

	valid, err := h.Auth.Valid(cookie.Value)
	if err != nil {
		apierror.Write(w, http.StatusInternalServerError, "internal_error", "internal server error")
		return
	}
	if !valid {
		writeSessionJSON(w, sessionResponse{Authenticated: false})
		return
	}

	writeSessionJSON(w, sessionResponse{
		Authenticated: true,
		OutputDir:     fallbackString(h.OutputDir, "/remux"),
	})
}

func writeSessionJSON(w http.ResponseWriter, resp sessionResponse) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		apierror.Write(w, http.StatusInternalServerError, "encode_failed", "failed to encode response")
	}
}
