package main

import (
	"cmp"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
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
	// Host is the host name the portal is served at, besides the loopback
	// names, which always work. Empty when it is only used on this machine.
	Host string
	// PrometheusURL is where the signals come from, empty when there are none.
	// GrafanaURL is where the page links to for the dashboards, empty for no
	// links (ADR-0022). Neither ends in a slash.
	PrometheusURL string
	GrafanaURL    string
	// GitHub is the portal's GitHub App, nil when it is not configured: the
	// portal is then read-only (ADR-0021).
	GitHub *githubConfig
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
		Host:    getenv("PORTAL_HOST"),
	}
	var errs []error

	if cfg.Host != "" && !hostPattern.MatchString(cfg.Host) {
		errs = append(errs, errors.New("PORTAL_HOST: must be a lowercase host name, without scheme or port"))
	}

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

	for _, u := range []struct {
		name string
		dst  *string
	}{{"PROMETHEUS_URL", &cfg.PrometheusURL}, {"GRAFANA_URL", &cfg.GrafanaURL}} {
		address, err := parseBaseURL(getenv(u.name))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", u.name, err))
		}
		*u.dst = address
	}

	github, err := loadGitHubConfig(getenv)
	if err != nil {
		errs = append(errs, err)
	}
	cfg.GitHub = github

	return cfg, errors.Join(errs...)
}

// hostPattern matches a lowercase DNS name.
var hostPattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`)

// parseBaseURL checks the address of a server, and returns it without a slash
// at the end. An empty one is allowed. The error does not print the value: it
// may hold a password.
func parseBaseURL(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", errors.New("must be an http or https URL")
	}
	if u.User != nil {
		return "", errors.New("must not contain a user name or a password")
	}
	if u.RawQuery != "" || u.ForceQuery || strings.Contains(value, "#") {
		return "", errors.New("must not have a query or a fragment")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// repositoryPattern matches a GitHub repository's full name, owner/name.
var repositoryPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$`)

// loadGitHubConfig reads the portal's GitHub App, or returns nil when none of
// its variables is set. Setting only some of them is an error. No error
// prints a value, whichever variable it is about: the private key may have
// been put in the wrong one.
func loadGitHubConfig(getenv func(string) string) (*githubConfig, error) {
	const (
		clientIDVar   = "GITHUB_APP_CLIENT_ID"
		privateKeyVar = "GITHUB_APP_PRIVATE_KEY"
		repositoryVar = "GITHUB_REPOSITORY"
	)
	var set, missing []string
	for _, name := range []string{clientIDVar, privateKeyVar, repositoryVar} {
		if getenv(name) == "" {
			missing = append(missing, name)
		} else {
			set = append(set, name)
		}
	}
	if len(set) == 0 {
		return nil, nil
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("%s: must be set when %s is set",
			strings.Join(missing, ", "), strings.Join(set, ", "))
	}

	var errs []error
	key, err := parsePrivateKey(getenv(privateKeyVar))
	if err != nil {
		errs = append(errs, fmt.Errorf("%s: %w", privateKeyVar, err))
	}
	repository := getenv(repositoryVar)
	owner, repo, _ := strings.Cut(repository, "/")
	if !repositoryPattern.MatchString(repository) || repo == "." || repo == ".." {
		errs = append(errs, fmt.Errorf("%s: must be owner/name", repositoryVar))
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return &githubConfig{ClientID: getenv(clientIDVar), PrivateKey: key, Owner: owner, Repo: repo}, nil
}
