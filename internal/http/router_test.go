package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPublicRoutesAllowAnonymousRequests(t *testing.T) {
	loginCalled := false
	sessionCalled := false
	router := NewRouter(testDependencies(func(deps *Dependencies) {
		deps.RequireAuth = func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
			})
		}
		deps.Login = func(w http.ResponseWriter, r *http.Request) {
			loginCalled = true
			w.WriteHeader(http.StatusOK)
		}
		deps.Session = func(w http.ResponseWriter, r *http.Request) {
			sessionCalled = true
			w.WriteHeader(http.StatusOK)
		}
	}))

	loginRes := httptest.NewRecorder()
	router.ServeHTTP(loginRes, httptest.NewRequest(http.MethodPost, "/api/login", nil))
	if loginRes.Code != http.StatusOK || !loginCalled {
		t.Fatalf("expected public POST /api/login to succeed, code=%d called=%v", loginRes.Code, loginCalled)
	}

	sessionRes := httptest.NewRecorder()
	router.ServeHTTP(sessionRes, httptest.NewRequest(http.MethodGet, "/api/session", nil))
	if sessionRes.Code != http.StatusOK || !sessionCalled {
		t.Fatalf("expected public GET /api/session to succeed, code=%d called=%v", sessionRes.Code, sessionCalled)
	}
}

func TestProtectedRoutesRejectAnonymousRequests(t *testing.T) {
	router := NewRouter(testDependencies(nil))

	routes := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/sources"},
		{http.MethodPost, "/api/sources/resolve"},
		{http.MethodPost, "/api/jobs"},
		{http.MethodGet, "/api/jobs/current"},
		{http.MethodPost, "/api/jobs/current/stop"},
	}

	for _, tc := range routes {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s: expected 401, got %d", tc.method, tc.path, res.Code)
		}
	}
}

func TestProtectedRoutesDispatchToConfiguredHandlers(t *testing.T) {
	cases := []struct {
		method string
		path   string
		wire   func(*Dependencies, http.HandlerFunc)
		status int
	}{
		{
			method: http.MethodGet,
			path:   "/api/sources",
			wire:   func(d *Dependencies, h http.HandlerFunc) { d.SourcesList = h },
			status: http.StatusOK,
		},
		{
			method: http.MethodPost,
			path:   "/api/sources/resolve",
			wire:   func(d *Dependencies, h http.HandlerFunc) { d.SourcesResolve = h },
			status: http.StatusOK,
		},
		{
			method: http.MethodPost,
			path:   "/api/jobs",
			wire:   func(d *Dependencies, h http.HandlerFunc) { d.JobsCreate = h },
			status: http.StatusAccepted,
		},
		{
			method: http.MethodGet,
			path:   "/api/jobs/current",
			wire:   func(d *Dependencies, h http.HandlerFunc) { d.JobsCurrent = h },
			status: http.StatusOK,
		},
		{
			method: http.MethodPost,
			path:   "/api/jobs/current/stop",
			wire:   func(d *Dependencies, h http.HandlerFunc) { d.JobsCurrentStop = h },
			status: http.StatusAccepted,
		},
	}

	for _, tc := range cases {
		called := false
		router := NewRouter(testDependenciesWithAuthBypass(func(deps *Dependencies) {
			tc.wire(deps, func(w http.ResponseWriter, r *http.Request) {
				called = true
				w.WriteHeader(tc.status)
			})
		}))

		req := httptest.NewRequest(tc.method, tc.path, nil)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)

		if res.Code != tc.status || !called {
			t.Fatalf("%s %s: expected status %d and called=true, got status=%d called=%v", tc.method, tc.path, tc.status, res.Code, called)
		}
	}
}

func TestProtectedWrongMethodReturnsMethodNotAllowed(t *testing.T) {
	router := NewRouter(testDependenciesWithAuthBypass(nil))

	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/jobs/current/stop"},
		{http.MethodPost, "/api/sources"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)

		if res.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s: expected 405, got %d", tc.method, tc.path, res.Code)
		}
	}
}

func TestRemovedLegacyEndpointsReturnNotFoundOrMethodNotAllowed(t *testing.T) {
	router := NewRouter(testDependenciesWithAuthBypass(nil))

	removed := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/logout"},
		{http.MethodGet, "/api/config"},
		{http.MethodPost, "/api/sources/scan"},
		{http.MethodPost, "/api/sources/disc-1/resolve"},
		{http.MethodPost, "/api/drafts/preview-filename"},
		{http.MethodGet, "/api/jobs/current/log"},
	}

	for _, tc := range removed {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)

		if res.Code != http.StatusNotFound && res.Code != http.StatusMethodNotAllowed {
			t.Fatalf("removed %s %s: expected 404 or 405, got %d", tc.method, tc.path, res.Code)
		}
	}
}

func testDependencies(mutator func(*Dependencies)) Dependencies {
	noop := func(http.ResponseWriter, *http.Request) {}
	deps := Dependencies{
		RequireAuth: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
			})
		},
		Login:           noop,
		Session:         noop,
		SourcesList:     noop,
		SourcesResolve:  noop,
		JobsCreate:      noop,
		JobsCurrent:     noop,
		JobsCurrentStop: noop,
	}
	if mutator != nil {
		mutator(&deps)
	}
	return deps
}

func testDependenciesWithAuthBypass(mutator func(*Dependencies)) Dependencies {
	return testDependencies(func(deps *Dependencies) {
		deps.RequireAuth = func(next http.Handler) http.Handler {
			return next
		}
		if mutator != nil {
			mutator(deps)
		}
	})
}
