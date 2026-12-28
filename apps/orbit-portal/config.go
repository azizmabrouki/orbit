package main

import (
	"cmp"
	"errors"
	"fmt"
	"strconv"
)

// config is the effective configuration, read from environment variables.
type config struct {
	// BindAddress is the address both servers listen on. 127.0.0.1 by
	// default: run locally, the portal has no sign-in, so only this machine
	// may connect. The cluster sets it to 0.0.0.0.
	BindAddress string
	Port        int
	MetricsPort int
	// RepoDir is the repository the applications are read from: a checkout
	// locally, the git-sync copy in the cluster (ADR-0020).
	RepoDir string
	WebDir  string
}

// loadConfig reads the configuration through getenv (os.Getenv in
// production). Unset or empty variables take their default. Every invalid
// value is reported in the returned error.
func loadConfig(getenv func(string) string) (config, error) {
	cfg := config{
		BindAddress: cmp.Or(getenv("BIND_ADDRESS"), "127.0.0.1"),
		Port:        8080,
		MetricsPort: 9090,
		// The defaults suit running from apps/orbit-portal in a checkout.
		RepoDir: cmp.Or(getenv("ORBIT_REPO_DIR"), "../.."),
		WebDir:  cmp.Or(getenv("WEB_DIR"), "web/dist"),
	}
	var errs []error

	portErr := false
	for _, p := range []struct {
		name string
		dst  *int
	}{{"PORT", &cfg.Port}, {"METRICS_PORT", &cfg.MetricsPort}} {
		v := getenv(p.name)
		if v == "" {
			continue
		}
		port, err := strconv.Atoi(v)
		if err != nil || port < 1 || port > 65535 {
			errs = append(errs, fmt.Errorf("%s %q: must be an integer between 1 and 65535", p.name, v))
			portErr = true
		} else {
			*p.dst = port
		}
	}
	// /metrics must never be served on the application port (ADR-0017).
	if !portErr && cfg.MetricsPort == cfg.Port {
		errs = append(errs, fmt.Errorf("METRICS_PORT %d: must differ from PORT", cfg.MetricsPort))
	}

	return cfg, errors.Join(errs...)
}
