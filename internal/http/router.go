package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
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
