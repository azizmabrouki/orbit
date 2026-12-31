package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
)

// catalogEntry is one application as GET /api/apps returns it: what Git
// asks for, plus the live status of each environment when it is known.
type catalogEntry struct {
	app
	// Status maps an environment to its live status. An environment whose
	// status is unavailable has no entry.
	Status map[string]envStatus `json:"status,omitempty"`
}

// The states of self-service and of each data source, as the API returns them.
const (
	stateReady         = "ready"
	stateNotConfigured = "not configured"
	stateUnavailable   = "unavailable"
)

// handlerConfig is what newHandler serves from.
type handlerConfig struct {
	// Apps is the gitops/apps directory, read on every request, so the page
	// always shows the files as they are now.
	Apps fs.FS
	// Web is the frontend's build output.
	Web fs.FS
	// Status is nil when the live status cannot be read (outside a cluster).
	Status statusFunc
	// Signals is nil when the portal has no address for Prometheus.
	Signals *signalSource
	// GrafanaURL is where the dashboards are, empty when it is not known.
	GrafanaURL string
	// GitHub is nil when the portal has no GitHub App.
	GitHub *githubApp
	// Host is the host name accepted besides the loopback names, if any.
	Host   string
	Logger *slog.Logger
	// Draining is set once the shutdown has started: /readyz then answers 503.
	// Nil means never.
	Draining *atomic.Bool
}

// newHandler serves the API and the built frontend. The catalog is served
// with or without a Status, Signals and a GitHub App.
func newHandler(cfg handlerConfig) http.Handler {
	apps, github, logger := cfg.Apps, cfg.GitHub, cfg.Logger
	api := http.NewServeMux()

	api.HandleFunc("GET /api/apps", func(w http.ResponseWriter, r *http.Request) {
		catalog, err := readCatalog(apps)
		if err != nil {
			writeCatalogError(w, logger, err)
			return
		}

		live, _ := readLive(r.Context(), cfg)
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

	// Its own endpoint, so that the catalog never waits for Prometheus.
	api.HandleFunc("GET /api/signals", handleSignals(cfg))
	// Its own endpoint for the same reason: it reads all the sources.
	api.HandleFunc("GET /api/status", handleStatus(cfg))

	api.HandleFunc("POST /api/apps", handleCreateApp(github, logger))
	api.HandleFunc("POST /api/apps/{name}/promote", handlePromote(github, cfg.Status, logger))

	// Whether the portal can act on the Orbit repository: always 200, so the
	// page can tell the three states apart. The token never leaves here.
	api.HandleFunc("GET /api/self-service", func(w http.ResponseWriter, r *http.Request) {
		state := stateReady
		if github == nil {
			state = stateNotConfigured
		} else if _, err := github.token(r.Context()); err != nil {
			// The error never holds a secret (github.go).
			logger.Warn("self-service unavailable", "error", err.Error())
			state = stateUnavailable
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": state})
	})

	api.HandleFunc("/", unknownAPI(api))

	mux := http.NewServeMux()

	// Liveness: the process answers.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// Readiness: the manifests can be read. In the cluster, false until
	// git-sync's first clone exists (ADR-0020), and again during the drain.
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if cfg.Draining != nil && cfg.Draining.Load() {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "shutting down"})
			return
		}
		if _, err := fs.ReadDir(apps, "."); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not ready"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})

	addPages(mux, cfg.Web, logger)

	// Two muxes, because the API answers an unknown address in JSON whatever
	// the method, and the pages with index.html.
	routes := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			api.ServeHTTP(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
	return securityHeaders(rejectUnknownHost(cfg.Host, rejectCrossOrigin(routes)))
}

// readLive returns the live status of every Argo CD Application, and one of the
// states above. Without a status source there are none.
func readLive(ctx context.Context, cfg handlerConfig) (map[string]envStatus, string) {
	if cfg.Status == nil {
		return nil, stateNotConfigured
	}
	live, err := cfg.Status(ctx)
	if err != nil {
		// The error never holds the token (status.go).
		cfg.Logger.Warn("live status unavailable", "error", err.Error())
		return nil, stateUnavailable
	}
	return live, stateReady
}

// rejectUnknownHost refuses, with 421, every request whose Host is neither
// host nor a loopback name. It stops DNS rebinding: a page of another site
// whose name is made to resolve to this machine is same-origin for the
// browser, so rejectCrossOrigin lets it through, but its requests still carry
// that site's name in Host. It wraps every route, reads included.
//
// The kubelet probes the pod by its IP address, so /healthz and /readyz
// answer whatever the Host: they reveal and change nothing.
func rejectUnknownHost(host string, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probe := r.URL.Path == "/healthz" || r.URL.Path == "/readyz"
		if !probe && !servedHost(r.Host, host) {
			writeJSON(w, http.StatusMisdirectedRequest, map[string]string{"error": "unknown host"})
			return
		}
		h.ServeHTTP(w, r)
	})
}

// servedHost reports whether hostport, a Host header, names host or this
// machine. The port is not compared: a port-forward or a published container
// port changes it, and an attacker's page cannot use it to change the name.
func servedHost(hostport, host string) bool {
	name := strings.ToLower((&url.URL{Host: hostport}).Hostname())
	switch name {
	case "":
		return false
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return name == host
}

// rejectCrossOrigin refuses, with 403, every state-changing request a browser
// sends from another origin, so a page open in the user's browser cannot act
// through the portal, which has no sign-in (ADR-0021). It wraps every
// route: a new one is covered without asking for it. GET, HEAD and OPTIONS
// pass, so a handler for them must never change anything.
func rejectCrossOrigin(h http.Handler) http.Handler {
	protection := http.NewCrossOriginProtection()
	protection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "cross-origin request refused"})
	}))
	return protection.Handler(h)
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
