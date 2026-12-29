// Command orbit-portal is Orbit's developer portal: a catalogue of the
// applications described in Git, with their live Argo CD status when it runs
// in the cluster (ADR-0007, ADR-0020). Given its own GitHub App, it also opens
// the pull requests that add an application and promote one to prod (ADR-0021),
// and given an address for Prometheus, it shows a few numbers for each
// application (ADR-0022).
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

// shutdownTimeout bounds the graceful shutdown, well within the 30 seconds
// the Golden Path gives a pod after SIGTERM.
const shutdownTimeout = 10 * time.Second

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	// Restore default signal handling once shutdown starts, so a second
	// signal kills the process at once.
	context.AfterFunc(ctx, stop)
	code := run(ctx, os.Getenv, os.Stdout)
	stop()
	os.Exit(code)
}

// run starts the application and metrics servers and blocks until ctx is
// cancelled and shutdown completes. It returns the process exit code.
func run(ctx context.Context, getenv func(string) string, stdout io.Writer) int {
	logger := slog.New(slog.NewJSONHandler(stdout, nil))
	cfg, err := loadConfig(getenv)
	if err != nil {
		logger.Error("invalid configuration", "error", err.Error())
		return 1
	}

	status, reason := newInClusterStatus(getenv, serviceAccountDir)
	if status == nil {
		logger.Info("live status disabled", "reason", reason)
	}

	// Nothing is asked here either, so Prometheus being gone never delays or
	// stops the portal.
	var signals *signalSource
	if cfg.PrometheusURL == "" {
		logger.Info("signals disabled", "reason", "PROMETHEUS_URL is not set")
	} else {
		signals = newSignalSource(cfg.PrometheusURL)
	}

	// Only built here: the first token is requested when it is needed, so
	// GitHub being unreachable never delays or stops the portal.
	var github *githubApp
	if cfg.GitHub != nil {
		github = newGitHubApp(*cfg.GitHub)
	}

	ln, err := net.Listen("tcp", net.JoinHostPort(cfg.BindAddress, strconv.Itoa(cfg.Port)))
	if err != nil {
		logger.Error("listen failed", "error", err.Error())
		return 1
	}
	metricsLn, err := net.Listen("tcp", net.JoinHostPort(cfg.BindAddress, strconv.Itoa(cfg.MetricsPort)))
	if err != nil {
		_ = ln.Close()
		logger.Error("listen failed", "error", err.Error())
		return 1
	}

	servers := []*http.Server{
		newServer(newHandler(handlerConfig{
			Apps:       os.DirFS(filepath.Join(cfg.RepoDir, "gitops", "apps")),
			Web:        os.DirFS(cfg.WebDir),
			Status:     status,
			Signals:    signals,
			GrafanaURL: cfg.GrafanaURL,
			GitHub:     github,
			Host:       cfg.Host,
			Logger:     logger,
		}), logger),
		newServer(newMetricsHandler(version), logger),
	}

	logger.Info("starting orbit-portal",
		"version", version,
		"url", "http://"+ln.Addr().String(),
		"metrics_addr", metricsLn.Addr().String(),
		"host", cfg.Host,
		"repo_dir", cfg.RepoDir,
		"live_status", status != nil,
		"signals", signals != nil,
		"self_service", github != nil,
	)

	if err := serve(ctx, servers, []net.Listener{ln, metricsLn}); err != nil {
		logger.Error("server stopped with an error", "error", err.Error())
		return 1
	}
	logger.Info("shutdown complete")
	return 0
}

func newServer(h http.Handler, logger *slog.Logger) *http.Server {
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		// Above the slowest answer: a token, then a pull request.
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
		ErrorLog:     slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}
}

// serve runs each server on its listener until ctx is cancelled or one of
// them fails, then shuts all of them down within shutdownTimeout.
func serve(ctx context.Context, servers []*http.Server, listeners []net.Listener) error {
	errc := make(chan error, len(servers))
	for i, srv := range servers {
		go func() {
			err := srv.Serve(listeners[i])
			if errors.Is(err, http.ErrServerClosed) {
				err = nil
			} else {
				err = fmt.Errorf("serve %s: %w", listeners[i].Addr(), err)
			}
			errc <- err
		}()
	}

	var errs []error
	pending := len(servers)
	select {
	case err := <-errc:
		errs = append(errs, err)
		pending--
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	for _, srv := range servers {
		if err := srv.Shutdown(shutdownCtx); err != nil {
			_ = srv.Close()
			errs = append(errs, fmt.Errorf("shutdown: %w", err))
		}
	}
	for range pending {
		errs = append(errs, <-errc)
	}
	return errors.Join(errs...)
}
