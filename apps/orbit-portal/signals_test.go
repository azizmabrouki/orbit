package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakePrometheus answers each of the portal's queries with a result, and any
// other query with an error.
type fakePrometheus struct {
	*httptest.Server
	queries atomic.Int64

	mu      sync.Mutex
	results map[string]string // the "result" array, by query
	handler http.HandlerFunc  // answers instead of results, if set
}

func newFakePrometheus(t *testing.T, results map[string]string) *fakePrometheus {
	t.Helper()
	p := &fakePrometheus{results: results}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.queries.Add(1)
		p.mu.Lock()
		handler, result := p.handler, p.results[r.URL.Query().Get("query")]
		p.mu.Unlock()
		if handler != nil {
			handler(w, r)
			return
		}
		if r.URL.Path != "/api/v1/query" {
			http.Error(w, "wrong path", http.StatusNotFound)
			return
		}
		if result == "" {
			result = "[]"
		}
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":` + result + `}}`))
	}))
	t.Cleanup(p.Close)
	return p
}

func (p *fakePrometheus) answerWith(h http.HandlerFunc) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.handler = h
}

// series writes one series of a result: a value and its labels, as JSON.
func series(value, labels string) string {
	return `{"metric":{` + labels + `},"value":[1798500000.1,"` + value + `"]}`
}

func result(all ...string) string { return "[" + strings.Join(all, ",") + "]" }

func deployment(ns, name string) string {
	return `"namespace":"` + ns + `","deployment":"` + name + `"`
}

func container(ns, name string) string {
	return `"namespace":"` + ns + `","pod":"p","container":"` + name + `"`
}

// signalApps has a routed application, one without a route, and one whose prod
// file switches the route off.
var signalApps = map[string]string{
	"shop/orbit.yaml":    "team: web\nroute:\n  enabled: true\n",
	"shop/env/dev.yaml":  "image:\n  tag: \"2d758b8\"\n",
	"shop/env/prod.yaml": "image:\n  tag: \"4fac383\"\n",
	"jobs/orbit.yaml":    "team: web\n",
	"jobs/env/dev.yaml":  "image:\n  tag: \"1111111\"\n",
}

// signalsServer serves the portal with these applications and Prometheus, on a
// clock that the test moves.
type signalsServer struct {
	http.Handler
	clock time.Time
	logs  bytes.Buffer
}

func newSignalsServer(apps fs.FS, prometheusURL string) *signalsServer {
	s := &signalsServer{clock: time.Date(2026, 12, 29, 1, 2, 3, 456, time.UTC)}
	source := newSignalSource(prometheusURL)
	source.now = func() time.Time { return s.clock }
	s.Handler = newHandler(handlerConfig{
		Apps: apps, Web: files(nil), Signals: source, GrafanaURL: "http://grafana.localhost",
		Logger: slog.New(slog.NewJSONHandler(&s.logs, nil)),
	})
	return s
}

func (s *signalsServer) get(t *testing.T, target string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://localhost"+target, nil))
	return rec.Code, strings.TrimSpace(rec.Body.String())
}

const unavailableAnswer = `{"status":"unavailable","grafana":"http://grafana.localhost"}`

func TestSignals(t *testing.T) {
	up := result(series("1", ""))
	const devRoute, prodRoute = `"route":"shop-dev-shop"`, `"route":"shop-prod-shop"`

	tests := []struct {
		name    string
		results map[string]string
		// The signals of shop in dev.
		want string
	}{
		{"every number", map[string]string{
			readyQuery:     result(series("1", deployment("shop-dev", "shop")), series("9", deployment("shop-dev", "other")), series("8", deployment("shop-prod", "shop"))),
			wantedQuery:    result(series("2", deployment("shop-dev", "shop"))),
			traefikUpQuery: up,
			requestsQuery:  result(series("4", devRoute), series("100", prodRoute)),
			errorsQuery:    result(series("1", devRoute)),
			p95Query:       result(series("0.0025", devRoute)),
			memoryQuery: result(series("50", container("shop-dev", "app")), series("30", container("shop-dev", "git-sync")),
				series("60", container("shop-dev", "app")), series("999", container("shop-dev", "no-limit"))),
			limitQuery: result(series("200", container("shop-dev", "app")), series("40", container("shop-dev", "git-sync"))),
		}, `{"ready":1,"wanted":2,"traffic":"measured","requestsPerSecond":4,"errorShare":0.25,"p95Seconds":0.0025,` +
			`"memory":{"container":"git-sync","usedBytes":30,"limitBytes":40}}`},
		{"zero is a number", map[string]string{
			readyQuery:     result(series("0", deployment("shop-dev", "shop"))),
			wantedQuery:    result(series("1", deployment("shop-dev", "shop"))),
			traefikUpQuery: up,
			requestsQuery:  result(series("0.5", devRoute)),
		}, `{"ready":0,"wanted":1,"traffic":"measured","requestsPerSecond":0.5,"errorShare":0}`},
		{"only errors, in spite of rounding", map[string]string{
			traefikUpQuery: up,
			requestsQuery:  result(series("0.3", devRoute)),
			errorsQuery:    result(series("0.30000000000000004", devRoute)),
		}, `{"traffic":"measured","requestsPerSecond":0.3,"errorShare":1}`},
		{"nothing known", nil, `{"traffic":"unknown"}`},
		{"Traefik is down", map[string]string{traefikUpQuery: result(series("0", ""))}, `{"traffic":"unknown"}`},
		{"never called", map[string]string{traefikUpQuery: up}, `{"traffic":"none"}`},
		{"not called lately", map[string]string{
			traefikUpQuery: up, requestsQuery: result(series("0", devRoute)), p95Query: result(series("NaN", devRoute)),
		}, `{"traffic":"none"}`},
		{"values that are not finite", map[string]string{
			traefikUpQuery: up,
			readyQuery:     result(series("NaN", deployment("shop-dev", "shop"))),
			requestsQuery:  result(series("2", devRoute)),
			p95Query:       result(series("NaN", devRoute)),
			memoryQuery:    result(series("+Inf", container("shop-dev", "app")), series("-Inf", container("shop-dev", "app"))),
			limitQuery:     result(series("200", container("shop-dev", "app"))),
		}, `{"traffic":"measured","requestsPerSecond":2,"errorShare":0}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newFakePrometheus(t, tt.results)
			code, body := newSignalsServer(files(signalApps), p.URL).get(t, "/api/signals")

			var answer struct {
				Status, Grafana, Time string
				Apps                  map[string]map[string]json.RawMessage
			}
			if err := json.Unmarshal([]byte(body), &answer); err != nil {
				t.Fatalf("%v: %s", err, body)
			}
			if code != 200 || answer.Status != "ready" || answer.Grafana != "http://grafana.localhost" || answer.Time != "2026-12-29T01:02:03Z" {
				t.Errorf("%d %s", code, body)
			}
			if got := string(answer.Apps["shop"]["dev"]); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
			if got := string(answer.Apps["jobs"]["dev"]); got != `{"traffic":"no route"}` {
				t.Errorf("an application without a route: %s", got)
			}
		})
	}
}

// Prometheus knows more than Orbit's applications, and it is never asked for
// anything that comes from a request.
func TestSignalsAreLimitedToTheCatalog(t *testing.T) {
	p := newFakePrometheus(t, map[string]string{
		readyQuery: result(series("1", deployment("shop-dev", "shop")), series("1", deployment("stranger-dev", "stranger")), series("1", deployment("shop-staging", "shop"))),
	})
	s := newSignalsServer(files(signalApps), p.URL)
	// The fake answers unknown queries with nothing, so a changed query would
	// lose shop's replica.
	_, body := s.get(t, `/api/signals?query=up&app=stranger&namespace=stranger-dev`)
	if strings.Contains(body, "stranger") || strings.Contains(body, "staging") {
		t.Errorf("an unknown application is in the answer: %s", body)
	}
	if !strings.Contains(body, `"shop":{"dev":{"ready":1,`) {
		t.Errorf("shop is not in the answer: %s", body)
	}
	if n := p.queries.Load(); n != 8 {
		t.Errorf("%d queries, want 8 whatever the number of applications", n)
	}
}

func TestSignalsUnavailable(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		log     string
	}{
		{"an error status", func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "secret detail", 503) }, "503 Service Unavailable"},
		{"a redirect", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "http://127.0.0.1:1/", 302) }, "302 Found"},
		{"not JSON", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) }, "decode"},
		{"an error of Prometheus", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"status":"error"}`)) }, "not a vector"},
		{"a value that is no number", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[` + series("many", "") + `]}}`))
		}, "not a number"},
		{"a series without a value", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[{"metric":{}}]}}`))
		}, "a value is missing"},
		{"an answer that is too large", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(bytes.Repeat([]byte(" "), maxQueryAnswerLen+1))
		}, "larger than"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newFakePrometheus(t, nil)
			p.answerWith(tt.handler)
			s := newSignalsServer(files(signalApps), p.URL)
			if code, body := s.get(t, "/api/signals"); code != 200 || body != unavailableAnswer {
				t.Errorf("%d %s", code, body)
			}
			if !strings.Contains(s.logs.String(), tt.log) {
				t.Errorf("the log does not say %q: %s", tt.log, s.logs.String())
			}
			if strings.Contains(s.logs.String(), "secret detail") {
				t.Error("the log has the body of the answer")
			}
		})
	}
}

// One query that fails is enough: half of the numbers would mislead.
func TestOneFailedQueryFailsAll(t *testing.T) {
	p := newFakePrometheus(t, nil)
	p.answerWith(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("query") == errorsQuery {
			w.WriteHeader(500)
			return
		}
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[]}}`))
	})
	if _, body := newSignalsServer(files(signalApps), p.URL).get(t, "/api/signals"); body != unavailableAnswer {
		t.Errorf("got %s", body)
	}
}

// Asked about different moments, the errors would not match the requests.
func TestSignalsAreOfOneMoment(t *testing.T) {
	p := newFakePrometheus(t, nil)
	var mu sync.Mutex
	times := map[string]int{}
	p.answerWith(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		times[r.URL.Query().Get("time")]++
		mu.Unlock()
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[]}}`))
	})
	newSignalsServer(files(signalApps), p.URL).get(t, "/api/signals")
	if times["2026-12-29T01:02:03.000000456Z"] != 8 {
		t.Errorf("times of the queries: %v", times)
	}
}

func TestSignalsTimeout(t *testing.T) {
	p := newFakePrometheus(t, nil)
	p.answerWith(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	s := newSignalsServer(files(signalApps), p.URL)

	start := time.Now()
	_, body := s.get(t, "/api/signals")
	if took := time.Since(start); took < signalsTimeout || took > signalsTimeout+2*time.Second {
		t.Errorf("took %s, want about %s", took, signalsTimeout)
	}
	if body != unavailableAnswer {
		t.Errorf("got %s", body)
	}
	// The failure is kept, and nothing else waits for Prometheus.
	for _, target := range []string{"/api/signals", "/api/apps", "/healthz", "/readyz"} {
		start = time.Now()
		if code, _ := s.get(t, target); code != 200 || time.Since(start) > time.Second {
			t.Errorf("%s: status %d after %s", target, code, time.Since(start))
		}
	}
}

func TestSignalsWithoutPrometheus(t *testing.T) {
	p := newFakePrometheus(t, nil)
	p.Close() // refuses connections from now on
	s := newSignalsServer(files(signalApps), p.URL)
	if code, body := s.get(t, "/api/signals"); code != 200 || body != unavailableAnswer {
		t.Errorf("%d %s", code, body)
	}
	if n := strings.Count(s.logs.String(), "signals unavailable"); n != 1 {
		t.Errorf("logged %d times: %s", n, s.logs.String())
	}
	if strings.Contains(s.logs.String(), "api/v1") {
		t.Errorf("the log has the whole URL: %s", s.logs.String())
	}
}

func TestSignalsAreShared(t *testing.T) {
	p := newFakePrometheus(t, nil)
	s := newSignalsServer(files(signalApps), p.URL)

	var pages sync.WaitGroup
	for range 20 {
		pages.Go(func() { s.get(t, "/api/signals") })
	}
	pages.Wait()
	if n := p.queries.Load(); n != 8 {
		t.Errorf("20 pages at once: %d queries, want 8", n)
	}

	s.clock = s.clock.Add(signalsTTL - time.Millisecond)
	s.get(t, "/api/signals")
	if n := p.queries.Load(); n != 8 {
		t.Errorf("within the time to live: %d queries, want 8", n)
	}
	s.clock = s.clock.Add(time.Millisecond)
	s.get(t, "/api/signals")
	if n := p.queries.Load(); n != 16 {
		t.Errorf("after it: %d queries, want 16", n)
	}
}

func TestSignalsFailAndComeBack(t *testing.T) {
	p := newFakePrometheus(t, nil)
	p.answerWith(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) })
	s := newSignalsServer(files(signalApps), p.URL)
	for range 3 {
		if _, body := s.get(t, "/api/signals"); body != unavailableAnswer {
			t.Errorf("got %s", body)
		}
	}
	if n := strings.Count(s.logs.String(), "signals unavailable"); n != 1 {
		t.Errorf("one failure was logged %d times", n)
	}

	p.answerWith(nil)
	s.clock = s.clock.Add(signalsTTL)
	if _, body := s.get(t, "/api/signals"); !strings.HasPrefix(body, `{"status":"ready"`) {
		t.Errorf("Prometheus is back: %s", body)
	}
}

// A page that is closed must not make the answer of the others a failure.
func TestSignalsSurviveAClosedPage(t *testing.T) {
	p := newFakePrometheus(t, nil)
	s := newSignalsServer(files(signalApps), p.URL)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "http://localhost/api/signals", nil))
	if _, body := s.get(t, "/api/signals"); !strings.HasPrefix(body, `{"status":"ready"`) {
		t.Errorf("got %s", body)
	}
}

func TestSignalsNotConfigured(t *testing.T) {
	rec := get(t, files(signalApps), "/api/signals")
	if body := strings.TrimSpace(rec.Body.String()); rec.Code != 200 || body != `{"status":"not configured"}` {
		t.Errorf("%d %s", rec.Code, body)
	}
}

func TestSignalsWithoutACatalog(t *testing.T) {
	p := newFakePrometheus(t, nil)
	code, body := newSignalsServer(os.DirFS("does-not-exist"), p.URL).get(t, "/api/signals")
	if code != 500 || body != `{"error":"cannot read the applications"}` {
		t.Errorf("%d %s", code, body)
	}
}
