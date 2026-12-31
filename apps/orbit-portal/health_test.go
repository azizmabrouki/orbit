package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestJudge(t *testing.T) {
	number := func(v float64) *float64 { return &v }
	// Signals with nothing to report, changed by each case.
	signals := func(change func(*envSignals)) *envSignals {
		s := &envSignals{
			Ready: number(2), Wanted: number(2),
			Traffic: trafficMeasured, RequestsPerSecond: number(5), ErrorShare: number(0), P95Seconds: number(0.02),
			Memory: &memorySignal{Container: "app", UsedBytes: 50, LimitBytes: 100},
		}
		if change != nil {
			change(s)
		}
		return s
	}
	replicas := func(ready, wanted float64) func(*envSignals) {
		return func(s *envSignals) { s.Ready, s.Wanted = &ready, &wanted }
	}
	errorShare := func(share float64) func(*envSignals) {
		return func(s *envSignals) { s.ErrorShare = &share }
	}
	memory := func(used float64) func(*envSignals) {
		return func(s *envSignals) { s.Memory.UsedBytes = used }
	}
	everything := func(s *envSignals) {
		replicas(1, 2)(s)
		errorShare(0.5)(s)
		memory(95)(s)
	}
	const (
		needsReplicas = `{"code":"replicas","ready":1,"wanted":2}`
		needsErrors   = `{"code":"errors","errorShare":0.5}`
		needsMemory   = `{"code":"memory","memory":{"container":"app","usedBytes":95,"limitBytes":100}}`
		allUnchecked  = `"unchecked":["replicas","errors","memory"]`
	)

	tests := []struct {
		name    string
		live    *envStatus
		signals *envSignals
		want    string
	}{
		{"healthy", &envStatus{Sync: "Synced", Health: "Healthy"}, signals(nil), `{"status":"healthy"}`},

		// Each rule alone.
		{"no Application", nil, signals(nil), `{"status":"unknown","reasons":[{"code":"no application"}]}`},
		{"degraded", &envStatus{Sync: "Synced", Health: "Degraded"}, signals(nil), `{"status":"problem","reasons":[{"code":"degraded"}]}`},
		{"missing", &envStatus{Sync: "Synced", Health: "Missing"}, signals(nil), `{"status":"problem","reasons":[{"code":"missing"}]}`},
		{"too few replicas", &envStatus{Sync: "Synced", Health: "Healthy"}, signals(replicas(1, 2)), `{"status":"problem","reasons":[` + needsReplicas + `]}`},
		{"no replica", &envStatus{Sync: "Synced", Health: "Healthy"}, signals(replicas(0, 1)), `{"status":"problem","reasons":[{"code":"replicas","ready":0,"wanted":1}]}`},
		{"errors at the limit", &envStatus{Sync: "Synced", Health: "Healthy"}, signals(errorShare(0.01)), `{"status":"problem","reasons":[{"code":"errors","errorShare":0.01}]}`},
		{"out of sync", &envStatus{Sync: "OutOfSync", Health: "Healthy"}, signals(nil), `{"status":"warning","reasons":[{"code":"out of sync"}]}`},
		{"suspended", &envStatus{Sync: "Synced", Health: "Suspended"}, signals(nil), `{"status":"warning","reasons":[{"code":"suspended"}]}`},
		{"memory at the limit", &envStatus{Sync: "Synced", Health: "Healthy"}, signals(memory(90)), `{"status":"warning","reasons":[{"code":"memory","memory":{"container":"app","usedBytes":90,"limitBytes":100}}]}`},
		{"progressing", &envStatus{Sync: "Synced", Health: "Progressing"}, signals(nil), `{"status":"deploying","reasons":[{"code":"progressing"}]}`},

		// Just within the limits.
		{"errors below the limit", &envStatus{Sync: "Synced", Health: "Healthy"}, signals(errorShare(0.0099)), `{"status":"healthy"}`},
		{"memory below the limit", &envStatus{Sync: "Synced", Health: "Healthy"}, signals(memory(89.9)), `{"status":"healthy"}`},
		{"more replicas than wanted", &envStatus{Sync: "Synced", Health: "Healthy"}, signals(replicas(3, 2)), `{"status":"healthy"}`},
		{"scaled to zero", &envStatus{Sync: "Synced", Health: "Healthy"}, signals(replicas(0, 0)), `{"status":"healthy"}`},

		// The first status that applies wins, and brings all of its reasons.
		{"unknown before problem", nil, signals(everything), `{"status":"unknown","reasons":[{"code":"no application"}]}`},
		{"problem before warning", &envStatus{Sync: "OutOfSync", Health: "Degraded"}, signals(everything),
			`{"status":"problem","reasons":[{"code":"degraded"},` + needsReplicas + `,` + needsErrors + `]}`},
		{"problem before deploying", &envStatus{Sync: "Synced", Health: "Progressing"}, signals(errorShare(0.5)), `{"status":"problem","reasons":[` + needsErrors + `]}`},
		{"warning before deploying", &envStatus{Sync: "OutOfSync", Health: "Progressing"}, signals(memory(95)),
			`{"status":"warning","reasons":[{"code":"out of sync"},` + needsMemory + `]}`},
		{"suspended and out of sync", &envStatus{Sync: "OutOfSync", Health: "Suspended"}, signals(nil), `{"status":"warning","reasons":[{"code":"suspended"},{"code":"out of sync"}]}`},
		{"new replicas start", &envStatus{Sync: "Synced", Health: "Progressing"}, signals(replicas(1, 2)), `{"status":"deploying","reasons":[{"code":"progressing"}]}`},

		// What Argo CD cannot tell is never healthy, and hides nothing worse.
		{"health unknown", &envStatus{Sync: "Synced", Health: "Unknown"}, signals(nil), `{"status":"unknown","reasons":[{"code":"argo cd unknown"}]}`},
		{"sync unknown", &envStatus{Sync: "Unknown", Health: "Healthy"}, signals(nil), `{"status":"unknown","reasons":[{"code":"argo cd unknown"}]}`},
		{"no status yet", &envStatus{}, signals(nil), `{"status":"unknown","reasons":[{"code":"argo cd unknown"}]}`},
		{"sync unknown and degraded", &envStatus{Sync: "Unknown", Health: "Degraded"}, signals(nil), `{"status":"problem","reasons":[{"code":"degraded"}]}`},

		// Without measurements only Argo CD's rules apply.
		{"healthy, no measurements", &envStatus{Sync: "Synced", Health: "Healthy"}, nil, `{"status":"healthy",` + allUnchecked + `}`},
		{"degraded, no measurements", &envStatus{Sync: "Synced", Health: "Degraded"}, nil, `{"status":"problem","reasons":[{"code":"degraded"}],` + allUnchecked + `}`},
		{"replicas not measured", &envStatus{Sync: "Synced", Health: "Healthy"}, signals(func(s *envSignals) { s.Ready = nil }), `{"status":"healthy","unchecked":["replicas"]}`},
		{"memory not measured", &envStatus{Sync: "Synced", Health: "Healthy"}, signals(func(s *envSignals) { s.Memory = nil }), `{"status":"healthy","unchecked":["memory"]}`},
		{"traffic not measured", &envStatus{Sync: "Synced", Health: "Healthy"}, signals(func(s *envSignals) { s.Traffic, s.ErrorShare = trafficUnknown, nil }), `{"status":"healthy","unchecked":["errors"]}`},
		{"no traffic", &envStatus{Sync: "Synced", Health: "Healthy"}, signals(func(s *envSignals) { s.Traffic, s.ErrorShare = trafficNone, nil }), `{"status":"healthy"}`},
		{"no route", &envStatus{Sync: "Synced", Health: "Healthy"}, signals(func(s *envSignals) { s.Traffic, s.ErrorShare = trafficNoRoute, nil }), `{"status":"healthy"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(judge(tt.live, tt.signals))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestStatusAnswer(t *testing.T) {
	live := func(context.Context) (map[string]envStatus, error) {
		return map[string]envStatus{
			"shop-dev":  {Sync: "Synced", Health: "Healthy"},
			"shop-prod": {Sync: "OutOfSync", Health: "Healthy"},
			"traefik":   {Sync: "Synced", Health: "Degraded"},
		}, nil
	}
	failing := func(context.Context) (map[string]envStatus, error) {
		return nil, errors.New("list Applications: 403 Forbidden")
	}
	measured := map[string]string{
		traefikUpQuery: result(series("1", "")),
		readyQuery: result(series("1", deployment("shop-dev", "shop")), series("1", deployment("shop-prod", "shop")),
			series("1", deployment("jobs-dev", "jobs"))),
		wantedQuery: result(series("2", deployment("shop-dev", "shop")), series("1", deployment("shop-prod", "shop")),
			series("1", deployment("jobs-dev", "jobs"))),
		memoryQuery: result(series("50", container("shop-dev", "app")), series("50", container("shop-prod", "app")),
			series("50", container("jobs-dev", "app"))),
		limitQuery: result(series("200", container("shop-dev", "app")), series("200", container("shop-prod", "app")),
			series("200", container("jobs-dev", "app"))),
	}
	const (
		unchecked  = `,"unchecked":["replicas","errors","memory"]`
		unreadable = `{"status":"unknown","reasons":[{"code":"argo cd unreadable"}]`
	)

	tests := []struct {
		name       string
		apps       fs.FS
		live       statusFunc
		prometheus string // up, down, or empty for none
		want       string
		log        string
	}{
		{"every source answers", files(signalApps), live, "up",
			`{"sources":{"git":"ready","argocd":"ready","prometheus":"ready"},"apps":{` +
				`"jobs":{"envs":{"dev":{"status":"unknown","reasons":[{"code":"no application"}]}}},` +
				`"shop":{"envs":{"dev":{"status":"problem","reasons":[{"code":"replicas","ready":1,"wanted":2}]},` +
				`"prod":{"status":"warning","reasons":[{"code":"out of sync"}]}}}}}`, ""},
		{"Prometheus is down", files(signalApps), live, "down",
			`{"sources":{"git":"ready","argocd":"ready","prometheus":"unavailable"},"apps":{` +
				`"jobs":{"envs":{"dev":{"status":"unknown","reasons":[{"code":"no application"}]` + unchecked + `}}},` +
				`"shop":{"envs":{"dev":{"status":"healthy"` + unchecked + `},` +
				`"prod":{"status":"warning","reasons":[{"code":"out of sync"}]` + unchecked + `}}}}}`, "signals unavailable"},
		{"Argo CD cannot be read", files(signalApps), failing, "up",
			`{"sources":{"git":"ready","argocd":"unavailable","prometheus":"ready"},"apps":{` +
				`"jobs":{"envs":{"dev":` + unreadable + `}}},"shop":{"envs":{"dev":` + unreadable + `},"prod":` + unreadable + `}}}}}`, "live status unavailable"},
		{"outside the cluster", files(signalApps), nil, "",
			`{"sources":{"git":"ready","argocd":"not configured","prometheus":"not configured"},"apps":{` +
				`"jobs":{"envs":{"dev":` + unreadable + unchecked + `}}},"shop":{"envs":{"dev":` + unreadable + unchecked + `},"prod":` + unreadable + unchecked + `}}}}}`, ""},
		{"no applications", files(nil), live, "up",
			`{"sources":{"git":"ready","argocd":"ready","prometheus":"ready"},"apps":{}}`, ""},
		{"Git cannot be read", os.DirFS("does-not-exist"), live, "up",
			`{"sources":{"git":"unavailable","argocd":"ready","prometheus":"ready"}}`, "cannot read the applications"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			cfg := handlerConfig{Apps: tt.apps, Web: files(nil), Status: tt.live, Logger: slog.New(slog.NewJSONHandler(&logs, nil))}
			if tt.prometheus != "" {
				p := newFakePrometheus(t, measured)
				if tt.prometheus == "down" {
					p.answerWith(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
				}
				cfg.Signals = newSignalSource(p.URL)
			}
			rec := httptest.NewRecorder()
			newHandler(cfg).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://localhost/api/status", nil))
			if rec.Code != http.StatusOK {
				t.Errorf("status %d, want 200", rec.Code)
			}
			if got := strings.TrimSpace(rec.Body.String()); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
			if tt.log == "" && logs.Len() > 0 || !strings.Contains(logs.String(), tt.log) {
				t.Errorf("logs %q, want %q", logs.String(), tt.log)
			}
		})
	}
}

// A file that cannot be read hides an environment, or all of them. The answer
// says so, and the other applications keep their status.
func TestStatusOfAnUnreadableApplication(t *testing.T) {
	live := func(context.Context) (map[string]envStatus, error) {
		healthy := envStatus{Sync: "Synced", Health: "Healthy"}
		return map[string]envStatus{"shop-dev": healthy, "shop-prod": healthy, "jobs-dev": healthy}, nil
	}
	tests := []struct {
		name, file, content string
		wantError           string // the start: the YAML library writes the rest
		wantEnvs            []string
	}{
		{"broken orbit.yaml", "shop/orbit.yaml", "team: [web\n", "shop/orbit.yaml: ", nil},
		{"no team", "shop/orbit.yaml", "route: {}\n", "shop/orbit.yaml: team is missing", nil},
		{"broken prod.yaml", "shop/env/prod.yaml", "image: [\n", "shop/env/prod.yaml: ", []string{"dev"}},
		{"no tag in dev.yaml", "shop/env/dev.yaml", "image: {}\n", "shop/env/dev.yaml: image.tag is missing", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			manifests := maps.Clone(signalApps)
			manifests[tt.file] = tt.content
			rec := getWithStatus(t, files(manifests), live, slog.New(slog.DiscardHandler), "/api/status")

			var answer struct {
				Sources struct{ Git string }
				Apps    map[string]struct {
					Error string
					Envs  map[string]struct{ Status string }
				}
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil {
				t.Fatalf("%v: %s", err, rec.Body)
			}
			shop, jobs := answer.Apps["shop"], answer.Apps["jobs"]
			if answer.Sources.Git != "ready" {
				t.Errorf("git %q, want ready", answer.Sources.Git)
			}
			if !strings.HasPrefix(shop.Error, tt.wantError) {
				t.Errorf("shop: error %q, want %q", shop.Error, tt.wantError)
			}
			if envs := slices.Sorted(maps.Keys(shop.Envs)); shop.Envs == nil || !slices.Equal(envs, tt.wantEnvs) {
				t.Errorf("shop: environments %v, want %v and not null", envs, tt.wantEnvs)
			}
			if jobs.Error != "" || jobs.Envs["dev"].Status != "healthy" {
				t.Errorf("jobs: %+v, want no error and a healthy dev", jobs)
			}
		})
	}
}

// The signals and the status share one read of Prometheus, and one failure.
func TestStatusAsksPrometheusNothingMore(t *testing.T) {
	p := newFakePrometheus(t, nil)
	s := newSignalsServer(files(signalApps), p.URL)
	for range 2 {
		s.get(t, "/api/signals")
		s.get(t, "/api/status")
	}
	if n := p.queries.Load(); n != 8 {
		t.Errorf("%d queries, want 8 for both", n)
	}

	p.answerWith(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	s.clock = s.clock.Add(signalsTTL + time.Second)
	s.get(t, "/api/status")
	s.get(t, "/api/signals")
	if n := strings.Count(s.logs.String(), "signals unavailable"); n != 1 {
		t.Errorf("the failure is logged %d times, want once", n)
	}
}
