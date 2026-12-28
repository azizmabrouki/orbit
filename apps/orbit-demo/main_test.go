package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRunInvalidConfig(t *testing.T) {
	out := &syncBuffer{}
	code := run(context.Background(), env(map[string]string{"PORT": "eighty"}), out)
	if code != 1 {
		t.Errorf("exit code %d, want 1", code)
	}
	lines := out.lines(t)
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1:\n%s", len(lines), out)
	}
	if lines[0]["level"] != "ERROR" || !strings.Contains(lines[0]["error"].(string), "PORT") {
		t.Errorf("unexpected line %v", lines[0])
	}
}

func TestRunMetricsPortEqualToPort(t *testing.T) {
	out := &syncBuffer{}
	code := run(context.Background(), env(map[string]string{"PORT": "8080", "METRICS_PORT": "8080"}), out)
	if code != 1 {
		t.Errorf("exit code %d, want 1", code)
	}
	lines := out.lines(t)
	if len(lines) != 1 || lines[0]["msg"] != "invalid configuration" ||
		!strings.Contains(lines[0]["error"].(string), "METRICS_PORT") {
		t.Errorf("unexpected output:\n%s", out)
	}
}

func TestRunMetricsListenFails(t *testing.T) {
	busy, _ := listen(t)
	defer busy.Close()
	_, port, _ := net.SplitHostPort(busy.Addr().String())
	out := &syncBuffer{}
	code := run(context.Background(), env(map[string]string{"PORT": freePort(t), "METRICS_PORT": port}), out)
	if code != 1 {
		t.Errorf("exit code %d, want 1", code)
	}
	if !strings.Contains(out.String(), `"msg":"listen failed"`) {
		t.Errorf("no listen failed line:\n%s", out)
	}
}

func listen(t *testing.T) (net.Listener, string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return ln, "http://" + ln.Addr().String()
}

func TestServeGracefulShutdown(t *testing.T) {
	a, logs := newTestApp(t, slog.LevelInfo)
	a.cfg.ShutdownDrain = 2 * time.Second
	a.cfg.ShutdownTimeout = time.Second
	ln, base := listen(t)
	metricsLn, metricsBase := listen(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.serve(ctx, ln, a.routes(), metricsLn, a.metricsRoutes()) }()

	get := func(url string) int {
		t.Helper()
		resp, err := http.Get(url)
		if err != nil {
			t.Fatalf("GET %s: %v", url, err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	if s := get(base + "/readyz"); s != 200 {
		t.Fatalf("/readyz before shutdown: %d, want 200", s)
	}
	if s := get(metricsBase + "/metrics"); s != 200 {
		t.Fatalf("/metrics before shutdown: %d, want 200", s)
	}

	cancel()
	// Wait for the "shutting down" line, then probe during the drain.
	deadline := time.Now().Add(time.Second)
	for !strings.Contains(logs.String(), `"msg":"shutting down"`) {
		if time.Now().After(deadline) {
			t.Fatal("no shutting down log line")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if s := get(base + "/readyz"); s != 503 {
		t.Errorf("/readyz during drain: %d, want 503", s)
	}
	if s := get(base + "/healthz"); s != 200 {
		t.Errorf("/healthz during drain: %d, want 200", s)
	}
	if s := get(base + "/"); s != 200 {
		t.Errorf("/ during drain: %d, want 200", s)
	}
	if s := get(metricsBase + "/metrics"); s != 200 {
		t.Errorf("/metrics during drain: %d, want 200", s)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("serve did not return")
	}
	if !strings.Contains(logs.String(), `"msg":"shutdown complete"`) {
		t.Errorf("no shutdown complete line:\n%s", logs)
	}
	if _, err := http.Get(base + "/healthz"); err == nil {
		t.Error("application listener still accepting after shutdown")
	}
	if _, err := http.Get(metricsBase + "/metrics"); err == nil {
		t.Error("metrics listener still accepting after shutdown")
	}
}

// TestServeServerFailure checks that when one server fails, serve shuts the
// other one down and returns the error.
func TestServeServerFailure(t *testing.T) {
	a, _ := newTestApp(t, slog.LevelInfo)
	ln, base := listen(t)
	metricsLn, _ := listen(t)
	metricsLn.Close() // Serve fails at once on a closed listener.

	done := make(chan error, 1)
	go func() { done <- a.serve(context.Background(), ln, a.routes(), metricsLn, a.metricsRoutes()) }()

	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "metrics server: serve") {
			t.Fatalf("serve returned %v, want a metrics server error", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("serve did not return")
	}
	if _, err := http.Get(base + "/healthz"); err == nil {
		t.Error("application listener still accepting after the metrics server failed")
	}
}

func TestServeShutdownTimeout(t *testing.T) {
	a, _ := newTestApp(t, slog.LevelInfo)
	a.cfg.ShutdownDrain = 0
	a.cfg.ShutdownTimeout = 100 * time.Millisecond
	ln, base := listen(t)
	metricsLn, _ := listen(t)

	started := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	slow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.serve(ctx, ln, slow, metricsLn, a.metricsRoutes()) }()
	go func() {
		if resp, err := http.Get(base + "/"); err == nil {
			resp.Body.Close()
		}
	}()
	<-started
	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("serve returned %v, want a deadline error", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("serve did not return")
	}
}

// TestRunLifecycle runs the whole program with a context that is already
// cancelled: it starts, logs its configuration, shuts down and exits 0.
func TestRunLifecycle(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out := &syncBuffer{}
	ports := freePorts(t, 2)
	metricsPort := ports[1]
	code := run(ctx, env(map[string]string{
		"PORT": ports[0], "METRICS_PORT": metricsPort, "SHUTDOWN_DRAIN": "0s", "MESSAGE": "hi",
		"DEMO_TOKEN": "run-token-must-not-leak",
	}), out)
	if code != 0 {
		t.Fatalf("exit code %d:\n%s", code, out)
	}

	lines := out.lines(t)
	var msgs []string
	for _, l := range lines {
		msgs = append(msgs, l["msg"].(string))
	}
	want := []string{"starting orbit-demo", "shutting down", "drain finished, closing listeners", "shutdown complete"}
	if strings.Join(msgs, "|") != strings.Join(want, "|") {
		t.Fatalf("log messages %q, want %q", msgs, want)
	}
	cfg, _ := lines[0]["config"].(map[string]any)
	if lines[0]["version"] != version || cfg["message"] != "hi" ||
		cfg["shutdown_drain"] != "0s" || cfg["log_level"] != "info" ||
		cfg["metrics_port"] != float64(mustAtoi(t, metricsPort)) ||
		!strings.HasSuffix(lines[0]["metrics_addr"].(string), ":"+metricsPort) ||
		cfg["secret_configured"] != true {
		t.Errorf("startup line %v", lines[0])
	}
	if strings.Contains(out.String(), "run-token-must-not-leak") {
		t.Error("the DEMO_TOKEN value appears in the log")
	}
}

// TestRunServesBothPorts runs the whole program: the application port and
// the metrics port both answer, and cancelling stops both.
func TestRunServesBothPorts(t *testing.T) {
	ports := freePorts(t, 2)
	port, metricsPort := ports[0], ports[1]
	ctx, cancel := context.WithCancel(context.Background())
	out := &syncBuffer{}
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, env(map[string]string{
			"PORT": port, "METRICS_PORT": metricsPort, "SHUTDOWN_DRAIN": "0s",
		}), out)
	}()

	get := func(port, path string) (int, error) {
		resp, err := http.Get("http://127.0.0.1:" + port + path)
		if err != nil {
			return 0, err
		}
		resp.Body.Close()
		return resp.StatusCode, nil
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err := get(port, "/healthz"); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("application port never answered:\n%s", out)
		}
		time.Sleep(10 * time.Millisecond)
	}
	for _, c := range []struct {
		port, path string
		want       int
	}{
		{port, "/healthz", 200},
		{port, "/readyz", 200},
		{port, "/metrics", 404},
		{metricsPort, "/metrics", 200},
		{metricsPort, "/", 404},
	} {
		if s, err := get(c.port, c.path); err != nil || s != c.want {
			t.Errorf("GET :%s%s = %d, %v; want %d", c.port, c.path, s, err, c.want)
		}
	}

	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("exit code %d:\n%s", code, out)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("run did not return")
	}
	for _, p := range []string{port, metricsPort} {
		if _, err := get(p, "/"); err == nil {
			t.Errorf("port %s still accepting after shutdown", p)
		}
	}
}

func mustAtoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func freePort(t *testing.T) string {
	t.Helper()
	return freePorts(t, 1)[0]
}

// freePorts returns n distinct free ports: every listener stays open until
// all ports are chosen.
func freePorts(t *testing.T, n int) []string {
	t.Helper()
	var ports []string
	for range n {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		_, port, _ := net.SplitHostPort(ln.Addr().String())
		ports = append(ports, port)
	}
	return ports
}
