// Command orbit-portal is Orbit's developer portal: a read-only catalogue of
// the applications described in Git (ADR-0007).
package main

import (
	"cmp"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	// The defaults suit running from apps/orbit-portal in a checkout.
	repoDir := cmp.Or(os.Getenv("ORBIT_REPO_DIR"), "../..")
	webDir := cmp.Or(os.Getenv("WEB_DIR"), "web/dist")
	port := cmp.Or(os.Getenv("PORT"), "8080")

	server := &http.Server{
		// Only this machine can connect: the portal has no sign-in yet.
		Addr: net.JoinHostPort("127.0.0.1", port),
		Handler: newHandler(
			os.DirFS(filepath.Join(repoDir, "gitops", "apps")),
			os.DirFS(webDir),
			logger,
		),
		ReadHeaderTimeout: 5 * time.Second,
	}

	logger.Info("starting orbit-portal", "url", "http://"+server.Addr, "repo_dir", repoDir)
	if err := server.ListenAndServe(); err != nil {
		logger.Error("server stopped", "error", err.Error())
		os.Exit(1)
	}
}
