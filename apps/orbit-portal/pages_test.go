package main

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testPage = "<title>Orbit</title>"

func newPagesHandler() http.Handler {
	return newHandler(handlerConfig{
		Apps: files(nil),
		Web: files(map[string]string{
			"index.html":               testPage,
			"assets/index-a1b2c3d4.js": "start()",
		}),
		Logger: slog.New(slog.DiscardHandler),
	})
}

func TestAddresses(t *testing.T) {
	const (
		page     = "text/html; charset=utf-8"
		json     = "application/json"
		plain    = "text/plain; charset=utf-8"
		noCache  = "no-cache"
		forever  = "public, max-age=31536000, immutable"
		unknown  = `{"error":"unknown address"}`
		noMethod = `{"error":"method not allowed"}`
	)
	tests := []struct {
		method, target string
		status         int
		contentType    string
		cache          string
		body           string
	}{
		{"GET", "/", 200, page, noCache, testPage},
		{"GET", "/?from=mail", 200, page, noCache, testPage},
		{"GET", "/create", 200, page, noCache, testPage},
		{"GET", "/apps/shop/promote", 200, page, noCache, testPage},
		{"GET", "/apps/shop/rollback", 200, page, noCache, testPage},
		{"GET", "/apps/shop/dev/overview", 200, page, noCache, testPage},
		{"GET", "/apps/shop/prod/overview", 200, page, noCache, testPage},
		{"GET", "/apps/shop/prod/metrics", 200, page, noCache, testPage},
		{"GET", "/apps/shop/prod/logs", 200, page, noCache, testPage},
		{"GET", "/apps/shop/prod/deployments", 200, page, noCache, testPage},
		{"GET", "/apps/shop/prod/configuration", 200, page, noCache, testPage},
		// files(nil) has no application: the page says so, not the server.
		{"GET", "/apps/no-such-app/dev/overview", 200, page, noCache, testPage},

		{"GET", "/nope", 404, page, noCache, testPage},
		{"GET", "/index.html", 404, page, noCache, testPage},
		{"GET", "/create/", 404, page, noCache, testPage},
		{"GET", "/create/more", 404, page, noCache, testPage},
		{"GET", "/apps", 404, page, noCache, testPage},
		{"GET", "/apps/shop", 404, page, noCache, testPage},
		{"GET", "/apps/shop/dev", 404, page, noCache, testPage},
		{"GET", "/apps/shop/dev/", 404, page, noCache, testPage},
		{"GET", "/apps/shop/staging/overview", 404, page, noCache, testPage},
		{"GET", "/apps/shop/dev/secrets", 404, page, noCache, testPage},
		{"GET", "/apps/shop/dev/Overview", 404, page, noCache, testPage},
		{"GET", "/apps/shop/dev/overview/more", 404, page, noCache, testPage},
		{"GET", "/apps/shop/promote/dev", 404, page, noCache, testPage},
		{"GET", "/api", 404, page, noCache, testPage},
		{"GET", "/assets", 404, page, noCache, testPage},
		{"GET", "/metrics", 404, page, noCache, testPage},
		{"POST", "/create", 405, plain, "", "Method Not Allowed"},

		{"GET", "/assets/index-a1b2c3d4.js", 200, "text/javascript; charset=utf-8", forever, "start()"},
		{"GET", "/assets/gone-a1b2c3d4.js", 404, plain, "", "404 page not found"},
		// No list of the files.
		{"GET", "/assets/", 404, plain, "", "404 page not found"},

		{"GET", "/api/", 404, json, "", unknown},
		{"GET", "/api/nope", 404, json, "", unknown},
		{"GET", "/api/apps/shop", 404, json, "", unknown},
		{"GET", "/api%2Fapps", 404, json, "", unknown},
		{"POST", "/api/nope", 404, json, "", unknown},
		{"DELETE", "/api/nope", 404, json, "", unknown},
		{"POST", "/api/status", 405, json, "", noMethod},
		{"DELETE", "/api/apps", 405, json, "", noMethod},
		{"GET", "/api/apps/shop/promote", 405, json, "", noMethod},
	}
	h := newPagesHandler()
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.target, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tt.method, "http://localhost"+tt.target, nil))
			if rec.Code != tt.status {
				t.Errorf("status %d, want %d", rec.Code, tt.status)
			}
			if got := rec.Header().Get("Content-Type"); got != tt.contentType {
				t.Errorf("content type %q, want %q", got, tt.contentType)
			}
			if got := rec.Header().Get("Cache-Control"); got != tt.cache {
				t.Errorf("cache control %q, want %q", got, tt.cache)
			}
			if got := strings.TrimSpace(rec.Body.String()); got != tt.body {
				t.Errorf("body %s, want %s", got, tt.body)
			}
		})
	}
}

func TestAllowedMethodsAreNamed(t *testing.T) {
	for target, want := range map[string]string{
		"/api/apps":              "GET, HEAD, POST",
		"/api/status":            "GET, HEAD",
		"/api/apps/shop/promote": "POST",
	} {
		rec := httptest.NewRecorder()
		newPagesHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "http://localhost"+target, nil))
		if got := rec.Header().Get("Allow"); got != want {
			t.Errorf("%s: allow %q, want %q", target, got, want)
		}
	}
}

func TestMissingPage(t *testing.T) {
	h := newHandler(handlerConfig{Apps: files(nil), Web: files(nil), Logger: slog.New(slog.DiscardHandler)})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://localhost/", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status %d, want 500", rec.Code)
	}
}

// Every answer has the headers, those of the guards included.
func TestSecurityHeaders(t *testing.T) {
	want := map[string]string{
		"Content-Security-Policy": "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; " +
			"connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'",
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "no-referrer",
	}
	tests := []struct {
		name, method, target, origin string
		status                       int
	}{
		{"page", "GET", "http://localhost/", "", 200},
		{"unknown page", "GET", "http://localhost/nope", "", 404},
		{"asset", "GET", "http://localhost/assets/index-a1b2c3d4.js", "", 200},
		{"missing asset", "GET", "http://localhost/assets/nope.js", "", 404},
		{"API", "GET", "http://localhost/api/apps", "", 200},
		{"unknown API address", "GET", "http://localhost/api/nope", "", 404},
		{"wrong method", "POST", "http://localhost/create", "", 405},
		{"probe", "GET", "http://localhost/healthz", "", 200},
		{"redirect to the clean path", "GET", "http://localhost//create", "", 307},
		{"unknown host", "GET", "http://attacker.example/", "", 421},
		{"another origin", "POST", "http://localhost/api/apps", "https://example.com", 403},
	}
	h := newPagesHandler()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.target, nil)
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tt.status {
				t.Errorf("status %d, want %d", rec.Code, tt.status)
			}
			for name, value := range want {
				if got := rec.Header().Values(name); len(got) != 1 || got[0] != value {
					t.Errorf("%s: %q, want %q", name, got, value)
				}
			}
		})
	}
}
