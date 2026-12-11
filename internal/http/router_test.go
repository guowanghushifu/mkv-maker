package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/guowanghushifu/mkv-maker/internal/http/apierror"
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

func TestRouterSetsSecurityHeadersAndEnforcesCrossOriginProtection(t *testing.T) {
	router := NewRouter(testDependenciesWithAuthBypass(func(deps *Dependencies) {
		deps.JobsCurrentStop = func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusAccepted)
		}
		deps.SourcesList = func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}
	}))

	t.Run("rejects cross-site and same-site Sec-Fetch-Site POST requests", func(t *testing.T) {
		for _, site := range []string{"cross-site", "same-site"} {
			req := httptest.NewRequest(http.MethodPost, "/api/jobs/current/stop", nil)
			req.Host = "192.168.1.10:38080"
			req.Header.Set("Sec-Fetch-Site", site)
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)

			if res.Code != http.StatusForbidden {
				t.Fatalf("Sec-Fetch-Site=%s: expected 403, got %d", site, res.Code)
			}
			var errResp apierror.Response
			if err := json.NewDecoder(res.Body).Decode(&errResp); err != nil {
				t.Fatalf("decode failed: %v", err)
			}
			if errResp.Error.Code != "cross_origin_forbidden" {
				t.Fatalf("expected cross_origin_forbidden, got %+v", errResp)
			}
			if res.Header().Get("X-Frame-Options") != "DENY" || res.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Fatalf("expected security headers on rejected response, got %v", res.Header())
			}
		}
	})

	t.Run("rejects Origin with mismatched port on same IP", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/jobs/current/stop", nil)
		req.Host = "192.168.1.10:38080"
		req.Header.Set("Origin", "http://192.168.1.10:9090")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)

		if res.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for mismatched port Origin, got %d", res.Code)
		}
	})

	t.Run("allows same-origin POST and safe GET requests", func(t *testing.T) {
		postReq := httptest.NewRequest(http.MethodPost, "/api/jobs/current/stop", nil)
		postReq.Host = "192.168.1.10:38080"
		postReq.Header.Set("Origin", "http://192.168.1.10:38080")
		postReq.Header.Set("Sec-Fetch-Site", "same-origin")
		postRes := httptest.NewRecorder()
		router.ServeHTTP(postRes, postReq)
		if postRes.Code != http.StatusAccepted {
			t.Fatalf("expected 202 for same-origin POST, got %d", postRes.Code)
		}

		getReq := httptest.NewRequest(http.MethodGet, "/api/sources", nil)
		getReq.Header.Set("Sec-Fetch-Site", "cross-site")
		getRes := httptest.NewRecorder()
		router.ServeHTTP(getRes, getReq)
		if getRes.Code != http.StatusOK {
			t.Fatalf("expected 200 for safe GET, got %d", getRes.Code)
		}
	})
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
