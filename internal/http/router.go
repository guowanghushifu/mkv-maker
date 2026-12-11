package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/guowanghushifu/mkv-maker/internal/http/apierror"
	"github.com/guowanghushifu/mkv-maker/internal/http/middleware"
)

type Dependencies struct {
	RequireAuth     func(http.Handler) http.Handler
	Login           http.HandlerFunc
	Session         http.HandlerFunc
	SourcesList     http.HandlerFunc
	SourcesResolve  http.HandlerFunc
	JobsCreate      http.HandlerFunc
	JobsCurrent     http.HandlerFunc
	JobsCurrentStop http.HandlerFunc
}

func NewRouter(deps Dependencies) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.SecurityHeaders)

	cop := http.NewCrossOriginProtection()
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apierror.Write(w, http.StatusForbidden, "cross_origin_forbidden", "cross-origin request rejected")
	}))
	r.Use(cop.Handler)

	r.Post("/api/login", deps.Login)
	r.Get("/api/session", deps.Session)

	r.Group(func(protected chi.Router) {
		protected.Use(deps.RequireAuth)
		protected.Get("/api/sources", deps.SourcesList)
		protected.Post("/api/sources/resolve", deps.SourcesResolve)
		protected.Post("/api/jobs", deps.JobsCreate)
		protected.Get("/api/jobs/current", deps.JobsCurrent)
		protected.Post("/api/jobs/current/stop", deps.JobsCurrentStop)
	})

	return r
}
