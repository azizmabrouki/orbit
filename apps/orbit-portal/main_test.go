package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// freePort returns a TCP port on 127.0.0.1 that was free a moment ago.
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// syncBuffer is a bytes.Buffer safe for the server's and the test's
// goroutines.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// waitGet polls url until it answers, for up to 5 seconds.
func waitGet(t *testing.T, url string) (int, string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := http.Get(url)
		if err == nil {
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			return resp.StatusCode, string(body)
		}
		if time.Now().After(deadline) {
			t.Fatalf("GET %s: %v", url, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestRunServesBothPortsAndShutsDown(t *testing.T) {
	port, metricsPort := freePort(t), freePort(t)
	vars := map[string]string{
		"PORT":           strconv.Itoa(port),
		"METRICS_PORT":   strconv.Itoa(metricsPort),
		"ORBIT_REPO_DIR": t.TempDir(), // no gitops/apps yet: not ready
		"WEB_DIR":        t.TempDir(),
	}
	ctx, cancel := context.WithCancel(context.Background())
	var logs syncBuffer
	done := make(chan int)
	go func() { done <- run(ctx, env(vars), &logs) }()

	base := "http://127.0.0.1:" + strconv.Itoa(port)
	if code, _ := waitGet(t, base+"/healthz"); code != http.StatusOK {
		t.Errorf("/healthz: %d, want 200", code)
	}
	if code, _ := waitGet(t, base+"/readyz"); code != http.StatusServiceUnavailable {
		t.Errorf("/readyz before the first clone: %d, want 503", code)
	}
	code, body := waitGet(t, "http://127.0.0.1:"+strconv.Itoa(metricsPort)+"/metrics")
	if code != http.StatusOK || !strings.Contains(body, "orbit_portal_build_info") {
		t.Errorf("/metrics: %d %q", code, body)
	}

	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("exit code %d, want 0; logs:\n%s", code, logs.String())
		}
	case <-time.After(drainPeriod + shutdownTimeout + 5*time.Second):
		t.Fatal("run did not return after cancel")
	}
	for _, want := range []string{`"live_status":false`, `"reason":"not running in a Kubernetes cluster"`, "shutdown complete"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("logs lack %s:\n%s", want, logs.String())
		}
	}
}

func TestRunDrainsBeforeClosing(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "gitops", "apps"), 0o750); err != nil {
		t.Fatal(err)
	}
	port, metricsPort := freePort(t), freePort(t)
	vars := map[string]string{
		"PORT":           strconv.Itoa(port),
		"METRICS_PORT":   strconv.Itoa(metricsPort),
		"ORBIT_REPO_DIR": repo,
		"WEB_DIR":        t.TempDir(),
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var logs syncBuffer
	done := make(chan int, 1)
	go func() { done <- run(ctx, env(vars), &logs) }()

	base := "http://127.0.0.1:" + strconv.Itoa(port)
	metrics := "http://127.0.0.1:" + strconv.Itoa(metricsPort) + "/metrics"
	if code, body := waitGet(t, base+"/readyz"); code != http.StatusOK {
		t.Fatalf("/readyz before shutdown: %d %q, want 200", code, body)
	}

	start := time.Now()
	cancel()
	// Wait for the "shutting down" line, then probe during the drain.
	for !strings.Contains(logs.String(), `"msg":"shutting down"`) {
		if time.Since(start) > 3*time.Second {
			t.Fatalf("no shutting down line:\n%s", logs.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
	// A new connection each time, as a client that reaches the pod late.
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 2 * time.Second}
	for url, want := range map[string]int{
		base + "/readyz":   http.StatusServiceUnavailable,
		base + "/healthz":  http.StatusOK,
		base + "/api/apps": http.StatusOK,
		metrics:            http.StatusOK,
	} {
		resp, err := client.Get(url)
		if err != nil {
			t.Errorf("GET %s during the drain: %v", url, err)
			continue
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("GET %s during the drain: %d, want %d", url, resp.StatusCode, want)
		}
	}
	// The application server asks clients to drop the connection.
	resp, err := http.Get(base + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz during the drain: %v", err)
	}
	resp.Body.Close()
	if !resp.Close {
		t.Error("connection kept alive during the drain")
	}

	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("exit code %d, want 0; logs:\n%s", code, logs.String())
		}
	case <-time.After(drainPeriod + shutdownTimeout):
		t.Fatal("run did not return after cancel")
	}
	if took := time.Since(start); took < drainPeriod {
		t.Errorf("stopped after %s, want at least the drain of %s", took, drainPeriod)
	}
	for _, url := range []string{base + "/healthz", metrics} {
		if resp, err := client.Get(url); err == nil {
			resp.Body.Close()
			t.Errorf("GET %s answers after shutdown", url)
		}
	}
}

// A server that fails ends serve at once, whether or not a drain is running.
func TestServeServerFailureSkipsDrain(t *testing.T) {
	for _, during := range []bool{false, true} {
		t.Run("during drain "+strconv.FormatBool(during), func(t *testing.T) {
			listeners := make([]net.Listener, 2)
			for i := range listeners {
				ln, err := net.Listen("tcp", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				defer ln.Close()
				listeners[i] = ln
			}
			logger := slog.New(slog.DiscardHandler)
			servers := []*http.Server{newServer(http.NotFoundHandler(), logger), newServer(http.NotFoundHandler(), logger)}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			draining := make(chan struct{})
			done := make(chan error, 1)
			go func() {
				done <- serve(ctx, servers, listeners, time.Hour, func() { close(draining) })
			}()
			waitGet(t, "http://"+listeners[1].Addr().String())
			if during {
				cancel()
				<-draining
			}
			listeners[0].Close()

			select {
			case err := <-done:
				if err == nil {
					t.Error("serve returned no error")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("serve did not return: still draining")
			}
			if !during {
				select {
				case <-draining:
					t.Error("drain started for a failed server")
				default:
				}
			}
			if resp, err := http.Get("http://" + listeners[1].Addr().String()); err == nil {
				resp.Body.Close()
				t.Error("the other server still answers")
			}
		})
	}
}

func TestRunRejectsInvalidConfiguration(t *testing.T) {
	var logs syncBuffer
	if code := run(context.Background(), env(map[string]string{"PORT": "x"}), &logs); code != 1 {
		t.Errorf("exit code %d, want 1", code)
	}
	if !strings.Contains(logs.String(), "invalid configuration") {
		t.Errorf("logs %q", logs.String())
	}
}
