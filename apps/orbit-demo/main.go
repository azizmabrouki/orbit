// Command orbit-demo is Orbit's sample workload and the reference
// implementation of the Golden Path workload contract.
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
	"strconv"
	"syscall"
	"time"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	// Restore default signal handling once shutdown starts, so a second
	// signal kills the process at once.
	context.AfterFunc(ctx, stop)
	code := run(ctx, os.Getenv, os.Stdout)
	stop()
	os.Exit(code)
}

// run starts the servers and blocks until ctx is cancelled and shutdown
// completes. It returns the process exit code.
func run(ctx context.Context, getenv func(string) string, stdout io.Writer) int {
	cfg, err := loadConfig(getenv)
	if err != nil {
		logger := slog.New(slog.NewJSONHandler(stdout, nil))
		logger.Error("invalid configuration", "error", err.Error())
		return 1
	}
	logger := slog.New(slog.NewJSONHandler(stdout, &slog.HandlerOptions{Level: cfg.level()}))

	hostname, err := os.Hostname()
	if err != nil {
		hostname = "unknown"
	}

	ln, err := net.Listen("tcp", ":"+strconv.Itoa(cfg.Port))
	if err != nil {
		logger.Error("listen failed", "error", err.Error())
		return 1
	}
	metricsLn, err := net.Listen("tcp", ":"+strconv.Itoa(cfg.MetricsPort))
	if err != nil {
		_ = ln.Close()
		logger.Error("listen failed", "error", err.Error())
		return 1
	}

	a := newApp(cfg, version, hostname, logger)
	logger.Info("starting orbit-demo",
		"version", version,
		"addr", ln.Addr().String(),
		"metrics_addr", metricsLn.Addr().String(),
		slog.Group("config",
			"port", cfg.Port,
			"metrics_port", cfg.MetricsPort,
			"log_level", cfg.LogLevel,
			"message", cfg.Message,
			"secret_configured", cfg.SecretConfigured,
			"shutdown_drain", cfg.ShutdownDrain.String(),
			"shutdown_timeout", cfg.ShutdownTimeout.String(),
		),
	)

	if err := a.serve(ctx, ln, a.routes(), metricsLn, a.metricsRoutes()); err != nil {
		logger.Error("server stopped with an error", "error", err.Error())
		return 1
	}
	return 0
}

// serve runs the application server on ln and the metrics server on
// metricsLn until ctx is cancelled, then shuts down in three steps:
// readiness turns 503, both servers keep serving for the drain period so
// Kubernetes can remove the pod from its endpoints (and a scrape still
// works), and in-flight requests on both get up to the shutdown timeout to
// finish. If either server fails, the other one is shut down too and serve
// returns the error.
func (a *app) serve(ctx context.Context, ln net.Listener, h http.Handler, metricsLn net.Listener, metricsH http.Handler) error {
	servers := []*namedServer{
		{name: "application", Server: a.newServer(h)},
		{name: "metrics", Server: a.newServer(metricsH)},
	}
	appSrv := servers[0]

	errc := make(chan error, len(servers))
	for i, l := range []net.Listener{ln, metricsLn} {
		srv := servers[i]
		go func() {
			err := srv.Serve(l)
			if errors.Is(err, http.ErrServerClosed) {
				err = nil
			} else {
				err = fmt.Errorf("%s server: serve: %w", srv.name, err)
			}
			errc <- err
		}()
	}

	select {
	case err := <-errc:
		return errors.Join(err, a.shutdown(servers, errc, len(servers)-1))
	case <-ctx.Done():
	}

	a.shuttingDown.Store(true)
	// Close application connections after their current request, so clients
	// reconnect and reach a pod that is still ready.
	appSrv.SetKeepAlivesEnabled(false)
	a.logger.Info("shutting down",
		"drain", a.cfg.ShutdownDrain.String(),
		"timeout", a.cfg.ShutdownTimeout.String(),
	)

	select {
	case <-time.After(a.cfg.ShutdownDrain):
	case err := <-errc:
		return errors.Join(err, a.shutdown(servers, errc, len(servers)-1))
	}

	a.logger.Info("drain finished, closing listeners")
	if err := a.shutdown(servers, errc, len(servers)); err != nil {
		return err
	}
	a.logger.Info("shutdown complete")
	return nil
}

// namedServer is an http.Server with a name for its error messages.
type namedServer struct {
	name string
	*http.Server
}

func (a *app) newServer(h http.Handler) *http.Server {
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		ErrorLog:          slog.NewLogLogger(a.logger.Handler(), slog.LevelError),
	}
}

// shutdown stops every server within one shutdown timeout, closing any that
// does not finish in time, then waits for the pending Serve calls to return.
func (a *app) shutdown(servers []*namedServer, errc <-chan error, pending int) error {
	ctx, cancel := context.WithTimeout(context.Background(), a.cfg.ShutdownTimeout)
	defer cancel()
	var errs []error
	for _, srv := range servers {
		if err := srv.Shutdown(ctx); err != nil {
			_ = srv.Close()
			errs = append(errs, fmt.Errorf("%s server: shutdown: %w", srv.name, err))
		}
	}
	for range pending {
		errs = append(errs, <-errc)
	}
	return errors.Join(errs...)
}
