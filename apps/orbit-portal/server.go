package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
)

// catalogEntry is one application as GET /api/apps returns it: what Git
// asks for, plus the live status of each environment when it is known.
type catalogEntry struct {
	app
	// Status maps an environment to its live status. An environment whose
	// status is unavailable has no entry.
	Status map[string]envStatus `json:"status,omitempty"`
}

// newHandler serves the API and the built frontend. apps is the gitops/apps
// directory and web the frontend's build output. The manifests are read on
// every request, so the page always shows the files as they are now. status
// is nil when the live status cannot be read (outside a cluster); the
// catalog is served either way.
func newHandler(apps, web fs.FS, status statusFunc, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/apps", func(w http.ResponseWriter, r *http.Request) {
		catalog, err := readCatalog(apps)
		if err != nil {
			logger.Error("cannot read the applications", "error", err.Error())
			writeJSON(w, http.StatusInternalServerError,
				map[string]string{"error": "cannot read the applications"})
			return
		}

		var live map[string]envStatus
		if status != nil {
			live, err = status(r.Context())
			if err != nil {
				// The error never holds the token (status.go).
				logger.Warn("live status unavailable", "error", err.Error())
				live = nil
			}
		}

		entries := make([]catalogEntry, 0, len(catalog))
		for _, a := range catalog {
			e := catalogEntry{app: a}
			for env := range a.Tags {
				// The apps ApplicationSet names each Application <app>-<env>.
				if s, ok := live[a.Name+"-"+env]; ok {
					if e.Status == nil {
						e.Status = map[string]envStatus{}
					}
					e.Status[env] = s
				}
			}
			entries = append(entries, e)
		}
		writeJSON(w, http.StatusOK, map[string][]catalogEntry{"apps": entries})
	})

	// Liveness: the process answers.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// Readiness: the manifests can be read. In the cluster, false until
	// git-sync's first clone exists (ADR-0020).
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

// newMetricsHandler serves GET /metrics on the metrics port, never on the
// application port (ADR-0017). The portal exports no metrics of its own
// yet, only its build information, in the Prometheus text format.
func newMetricsHandler(version string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		fmt.Fprintf(w, "# HELP orbit_portal_build_info Build information of orbit-portal.\n"+
			"# TYPE orbit_portal_build_info gauge\n"+
			"orbit_portal_build_info{version=%q} 1\n", version)
	})
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
