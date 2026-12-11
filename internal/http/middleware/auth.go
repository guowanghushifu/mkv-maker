package middleware

import (
	"net/http"

	"github.com/guowanghushifu/mkv-maker/internal/http/apierror"
)

const SessionCookieName = "session_token"

type TokenValidator interface {
	Valid(token string) (bool, error)
}

func RequireAuth(auth TokenValidator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if auth == nil {
				apierror.Write(w, http.StatusInternalServerError, "internal_error", "internal server error")
				return
			}

			cookie, err := r.Cookie(SessionCookieName)
			if err != nil {
				apierror.Write(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
				return
			}

			valid, err := auth.Valid(cookie.Value)
			if err != nil {
				apierror.Write(w, http.StatusInternalServerError, "internal_error", "internal server error")
				return
			}
			if !valid {
				apierror.Write(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
