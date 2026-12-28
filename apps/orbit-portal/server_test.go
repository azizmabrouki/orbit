package main

import (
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
	web := files(map[string]string{"index.html": "<title>Orbit</title>"})
	rec := httptest.NewRecorder()
	newHandler(apps, web, slog.New(slog.DiscardHandler)).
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
