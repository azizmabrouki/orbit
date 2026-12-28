package main

import (
	"strings"
	"testing"
)

func env(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

func TestConfigDefaults(t *testing.T) {
	cfg, err := loadConfig(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	want := config{BindAddress: "127.0.0.1", Port: 8080, MetricsPort: 9090, RepoDir: "../..", WebDir: "web/dist"}
	if cfg != want {
		t.Errorf("got %+v, want %+v", cfg, want)
	}
}

func TestConfigInTheCluster(t *testing.T) {
	cfg, err := loadConfig(env(map[string]string{
		"BIND_ADDRESS":   "0.0.0.0",
		"PORT":           "8081",
		"METRICS_PORT":   "9091",
		"ORBIT_REPO_DIR": "/git/root/repo",
		"WEB_DIR":        "/web",
		"PORTAL_HOST":    "orbit-portal.dev.localhost",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := config{BindAddress: "0.0.0.0", Port: 8081, MetricsPort: 9091, RepoDir: "/git/root/repo", WebDir: "/web", Host: "orbit-portal.dev.localhost"}
	if cfg != want {
		t.Errorf("got %+v, want %+v", cfg, want)
	}
}

func TestConfigErrors(t *testing.T) {
	tests := []struct {
		name string
		vars map[string]string
		want []string
	}{
		{"port not a number", map[string]string{"PORT": "http"}, []string{`PORT "http"`}},
		{"port out of range", map[string]string{"METRICS_PORT": "70000"}, []string{`METRICS_PORT "70000"`}},
		{"both ports wrong", map[string]string{"PORT": "0", "METRICS_PORT": "x"}, []string{`PORT "0"`, `METRICS_PORT "x"`}},
		{"same port", map[string]string{"PORT": "9090"}, []string{"METRICS_PORT 9090: must differ from PORT"}},
		{"host with a scheme", map[string]string{"PORTAL_HOST": "http://orbit-portal.dev.localhost"}, []string{"PORTAL_HOST: must be"}},
		{"host with a port", map[string]string{"PORTAL_HOST": "orbit-portal.dev.localhost:80"}, []string{"PORTAL_HOST: must be"}},
		{"host in capitals", map[string]string{"PORTAL_HOST": "Orbit.localhost"}, []string{"PORTAL_HOST: must be"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := loadConfig(env(tt.vars))
			if err == nil {
				t.Fatal("no error")
			}
			for _, w := range tt.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not name %s", err, w)
				}
			}
		})
	}
}
