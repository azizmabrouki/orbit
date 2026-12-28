package main

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func get(t *testing.T, apps fs.FS, target string) *httptest.ResponseRecorder {
	t.Helper()
	return getWithStatus(t, apps, nil, slog.New(slog.DiscardHandler), target)
}

func getWithStatus(t *testing.T, apps fs.FS, status statusFunc, logger *slog.Logger, target string) *httptest.ResponseRecorder {
	t.Helper()
	web := files(map[string]string{"index.html": "<title>Orbit</title>"})
	rec := httptest.NewRecorder()
	newHandler(apps, web, status, nil, logger).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

func TestResponses(t *testing.T) {
	oneApp := files(map[string]string{
		"shop/orbit.yaml":   "team: web\n",
		"shop/env/dev.yaml": "image:\n  tag: \"2d758b8\"\n",
	})
	noApps := files(nil)
	missing := os.DirFS("does-not-exist")

	tests := []struct {
		name   string
		apps   fs.FS
		target string
		status int
		body   string
	}{
		{"one application", oneApp, "/api/apps", 200, `{"apps":[{"name":"shop","team":"web","tags":{"dev":"2d758b8"}}]}`},
		{"no applications", noApps, "/api/apps", 200, `{"apps":[]}`},
		{"unreadable directory", missing, "/api/apps", 500, `{"error":"cannot read the applications"}`},
		{"no GitHub App", missing, "/api/self-service", 200, `{"status":"not configured"}`},
		{"alive", missing, "/healthz", 200, `{"status":"ok"}`},
		{"ready", oneApp, "/readyz", 200, `{"status":"ready"}`},
		{"not ready", missing, "/readyz", 503, `{"status":"not ready"}`},
		{"frontend", oneApp, "/", 200, "<title>Orbit</title>"},
		{"unknown path", oneApp, "/nope", 404, "404 page not found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := get(t, tt.apps, tt.target)
			if rec.Code != tt.status {
				t.Errorf("status %d, want %d", rec.Code, tt.status)
			}
			if got := strings.TrimSpace(rec.Body.String()); got != tt.body {
				t.Errorf("body %s, want %s", got, tt.body)
			}
		})
	}
}

func TestLiveStatus(t *testing.T) {
	apps := files(map[string]string{
		"shop/orbit.yaml":    "team: web\n",
		"shop/env/dev.yaml":  "image:\n  tag: \"2d758b8\"\n",
		"shop/env/prod.yaml": "image:\n  tag: \"4fac383\"\n",
		"cart/orbit.yaml":    "team: web\n",
		"cart/env/dev.yaml":  "image:\n  tag: \"1111111\"\n",
	})
	live := func(context.Context) (map[string]envStatus, error) {
		return map[string]envStatus{
			"shop-dev":  {Sync: "Synced", Health: "Healthy", Revision: "d49db66c74cbf4b893f31f4fe9e1f21bc8d33bb8"},
			"shop-prod": {Sync: "OutOfSync", Health: "Progressing"},
			// An Application without a file in Git is not shown.
			"shop-staging": {Sync: "Synced", Health: "Healthy"},
			// Another Argo CD Application, such as a platform component.
			"traefik": {Sync: "Synced", Health: "Healthy"},
		}, nil
	}

	rec := getWithStatus(t, apps, live, slog.New(slog.DiscardHandler), "/api/apps")
	want := `{"apps":[` +
		`{"name":"cart","team":"web","tags":{"dev":"1111111"}},` +
		`{"name":"shop","team":"web","tags":{"dev":"2d758b8","prod":"4fac383"},"status":{` +
		`"dev":{"sync":"Synced","health":"Healthy","revision":"d49db66c74cbf4b893f31f4fe9e1f21bc8d33bb8"},` +
		`"prod":{"sync":"OutOfSync","health":"Progressing"}}}]}`
	if rec.Code != http.StatusOK {
		t.Errorf("status %d, want 200", rec.Code)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Errorf("body\n%s\nwant\n%s", got, want)
	}
}

func TestStatusErrorKeepsTheCatalog(t *testing.T) {
	apps := files(map[string]string{
		"shop/orbit.yaml":   "team: web\n",
		"shop/env/dev.yaml": "image:\n  tag: \"2d758b8\"\n",
	})
	failing := func(context.Context) (map[string]envStatus, error) {
		return nil, errors.New("list Applications: 403 Forbidden")
	}
	var logs bytes.Buffer
	rec := getWithStatus(t, apps, failing, slog.New(slog.NewJSONHandler(&logs, nil)), "/api/apps")

	if rec.Code != http.StatusOK {
		t.Errorf("status %d, want 200", rec.Code)
	}
	want := `{"apps":[{"name":"shop","team":"web","tags":{"dev":"2d758b8"}}]}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Errorf("body %s, want %s", got, want)
	}
	if !strings.Contains(logs.String(), "live status unavailable") {
		t.Errorf("logs %q, want a live status warning", logs.String())
	}
}

func TestCrossOriginRequestsAreRefused(t *testing.T) {
	// The portal has no state-changing route yet, so the guard is tested
	// around one of its own, and its place in newHandler with a path that
	// only takes GET: 405 means the request got past the guard.
	var calls int
	mux := http.NewServeMux()
	mux.HandleFunc("/test-only", func(w http.ResponseWriter, _ *http.Request) { calls++ })
	guarded := rejectCrossOrigin(mux)
	portal := newHandler(files(nil), files(nil), nil, nil, slog.New(slog.DiscardHandler))

	const host = "orbit-portal.dev.localhost"
	tests := []struct {
		name    string
		method  string
		headers map[string]string
		allowed bool
	}{
		{"same origin", "POST", map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "http://" + host}, true},
		{"same origin, older browser", "POST", map[string]string{"Origin": "http://" + host}, true},
		{"not a browser", "POST", nil, true},
		{"cross-site read", "GET", map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://example.com"}, true},
		{"another site", "POST", map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://example.com"}, false},
		{"another Orbit application", "POST", map[string]string{"Sec-Fetch-Site": "same-site", "Origin": "http://orbit-demo.dev.localhost"}, false},
		{"another site, older browser", "POST", map[string]string{"Origin": "https://example.com"}, false},
		{"opaque origin", "POST", map[string]string{"Origin": "null"}, false},
		{"another port", "POST", map[string]string{"Origin": "http://" + host + ":5173"}, false},
		{"PUT", "PUT", map[string]string{"Sec-Fetch-Site": "cross-site"}, false},
		{"PATCH", "PATCH", map[string]string{"Sec-Fetch-Site": "cross-site"}, false},
		{"DELETE", "DELETE", map[string]string{"Sec-Fetch-Site": "cross-site"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			send := func(h http.Handler, path string) *httptest.ResponseRecorder {
				req := httptest.NewRequest(tt.method, "http://"+host+path, nil)
				for k, v := range tt.headers {
					req.Header.Set(k, v)
				}
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				return rec
			}

			calls = 0
			rec := send(guarded, "/test-only")
			wantCode, wantCalls := http.StatusOK, 1
			if !tt.allowed {
				wantCode, wantCalls = http.StatusForbidden, 0
				if got := strings.TrimSpace(rec.Body.String()); got != `{"error":"cross-origin request refused"}` {
					t.Errorf("body %s", got)
				}
			}
			if rec.Code != wantCode || calls != wantCalls {
				t.Errorf("status %d and %d calls, want %d and %d", rec.Code, calls, wantCode, wantCalls)
			}

			wantPortal := http.StatusMethodNotAllowed
			if tt.method == http.MethodGet {
				wantPortal = http.StatusOK
			}
			if !tt.allowed {
				wantPortal = http.StatusForbidden
			}
			if rec := send(portal, "/healthz"); rec.Code != wantPortal {
				t.Errorf("portal: status %d, want %d", rec.Code, wantPortal)
			}
		})
	}
}

func TestMetrics(t *testing.T) {
	rec := httptest.NewRecorder()
	newMetricsHandler("abc1234").ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("status %d, want 200", rec.Code)
	}
	if got := rec.Body.String(); !strings.Contains(got, `orbit_portal_build_info{version="abc1234"} 1`) {
		t.Errorf("body %q, want the build info", got)
	}

	// The application port never serves /metrics.
	if rec := get(t, files(nil), "/metrics"); rec.Code != http.StatusNotFound {
		t.Errorf("application /metrics: status %d, want 404", rec.Code)
	}
}
