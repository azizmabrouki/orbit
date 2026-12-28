package main

import (
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
)

// newHandler serves the API and the built frontend. apps is the gitops/apps
// directory and web the frontend's build output. The manifests are read on
// every request, so the page always shows the files as they are now.
func newHandler(apps, web fs.FS, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/apps", func(w http.ResponseWriter, _ *http.Request) {
		catalog, err := readCatalog(apps)
		if err != nil {
			logger.Error("cannot read the applications", "error", err.Error())
			writeJSON(w, http.StatusInternalServerError,
				map[string]string{"error": "cannot read the applications"})
			return
		}
		writeJSON(w, http.StatusOK, map[string][]app{"apps": catalog})
	})

	// Liveness: the process answers.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// Readiness: the manifests can be read.
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if _, err := fs.ReadDir(apps, "."); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not ready"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})

	mux.Handle("GET /", http.FileServerFS(web))
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
