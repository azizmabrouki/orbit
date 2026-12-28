package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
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
	case <-time.After(shutdownTimeout + 5*time.Second):
		t.Fatal("run did not return after cancel")
	}
	for _, want := range []string{`"live_status":false`, `"reason":"not running in a Kubernetes cluster"`, "shutdown complete"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("logs lack %s:\n%s", want, logs.String())
		}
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
