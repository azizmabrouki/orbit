package main

import (
	"io/fs"
	"log/slog"
	"net/http"
	"slices"
	"strings"
)

// contentSecurityPolicy lets a page load and call the portal only: no inline
// script or style, no other site, and no other site may show it in a frame.
// The first entry refuses what the others do not name.
const contentSecurityPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; " +
	"connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// The pages below /apps/{app}/{env}/.
var (
	pageEnvs = []string{"dev", "prod"}
	pageTabs = []string{"overview", "metrics", "logs", "deployments", "configuration"}
)

// securityHeaders adds the headers that protect the page to every answer.
func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		h.ServeHTTP(w, r)
	})
}

// addPages registers the addresses of the frontend. index.html answers all of
// them, and the page then shows what the address names. Whether an application
// exists is for the page to say. An address that no page has gets index.html
// too, with status 404, so that the portal shows its own error page.
func addPages(mux *http.ServeMux, web fs.FS, logger *slog.Logger) {
	found := servePage(web, logger, http.StatusOK)
	notFound := servePage(web, logger, http.StatusNotFound)

	mux.HandleFunc("GET /{$}", found)
	mux.HandleFunc("GET /create", found)
	mux.HandleFunc("GET /apps/{app}/promote", found)
	mux.HandleFunc("GET /apps/{app}/rollback", found)
	mux.HandleFunc("GET /apps/{app}/{env}/{tab}", func(w http.ResponseWriter, r *http.Request) {
		if slices.Contains(pageEnvs, r.PathValue("env")) && slices.Contains(pageTabs, r.PathValue("tab")) {
			found(w, r)
			return
		}
		notFound(w, r)
	})
	mux.HandleFunc("GET /", notFound)
	mux.HandleFunc("GET /assets/", serveAsset(web))
	// Without this the mux redirects /assets to /assets/.
	mux.HandleFunc("GET /assets", notFound)
}

// servePage answers with index.html. The browser asks for it again each time,
// because it names the assets of the version that is deployed now.
func servePage(web fs.FS, logger *slog.Logger, status int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		page, err := fs.ReadFile(web, "index.html")
		if err != nil {
			logger.Error("cannot read the page", "error", err.Error())
			http.Error(w, "cannot read the page", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(status)
		_, _ = w.Write(page)
	}
}

// serveAsset answers with a file of the build. Vite puts a hash of the content
// in each name, so a browser may keep a file for good.
func serveAsset(web fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		// A directory is not listed.
		if info, err := fs.Stat(web, name); err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		http.ServeFileFS(w, r, web, name)
	}
}

// unknownAPI answers what no route of api takes, always in JSON: 405 for a
// known address with another method, 404 for the rest.
func unknownAPI(api *http.ServeMux) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var allowed []string
		for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPost} {
			other := r.Clone(r.Context())
			other.Method = method
			if _, pattern := api.Handler(other); pattern != "/" {
				allowed = append(allowed, method)
			}
		}
		if len(allowed) > 0 {
			w.Header().Set("Allow", strings.Join(allowed, ", "))
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
			return
		}
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown address"})
	}
}
