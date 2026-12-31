package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// envSignals says how one application does in one environment (ADR-0022).
// What is not known is absent, which is not the same as 0.
type envSignals struct {
	// Ready of Wanted replicas receive traffic.
	Ready  *float64 `json:"ready,omitempty"`
	Wanted *float64 `json:"wanted,omitempty"`
	// Traffic is one of the traffic constants below. The three numbers after it
	// are only there when it is trafficMeasured.
	Traffic           string   `json:"traffic"`
	RequestsPerSecond *float64 `json:"requestsPerSecond,omitempty"`
	// ErrorShare is the share of 5xx answers, from 0 to 1.
	ErrorShare *float64      `json:"errorShare,omitempty"`
	P95Seconds *float64      `json:"p95Seconds,omitempty"`
	Memory     *memorySignal `json:"memory,omitempty"`
}

// memorySignal is the memory of one container. A limit applies to a container,
// not to an application, so the portal shows the one nearest to its limit.
type memorySignal struct {
	Container  string  `json:"container"`
	UsedBytes  float64 `json:"usedBytes"`
	LimitBytes float64 `json:"limitBytes"`
}

// What is known about an environment's traffic.
const (
	trafficMeasured = "measured"
	trafficNone     = "none"     // no request in the last two minutes
	trafficNoRoute  = "no route" // Git asks for no route
	trafficUnknown  = "unknown"  // Prometheus has no numbers from Traefik
)

const (
	// signalsTimeout bounds all the queries together.
	signalsTimeout = 3 * time.Second
	// signalsTTL is how long an answer, or a failure, serves every request.
	signalsTTL = 10 * time.Second
	// maxQueryAnswerLen is far above what one query returns: about 200 bytes
	// for each application and environment.
	maxQueryAnswerLen = 1 << 20 // bytes
)

// The queries, with the definitions of the Application dashboard
// (gitops/platform/kube-prometheus-stack/manifests/dashboards/application.json):
// change both together. Each returns every application at once. They are
// constants: nothing from a request, or from Git, is ever put in one.
const (
	// The namespaces <app>-<env> of Orbit's two environments (ADR-0004).
	inAppNamespace = `namespace=~".+-(dev|prod)"`
	// The routers of HTTPRoutes only. Traefik also has one for the listener,
	// which counts every request a second time.
	ofRoute = `router=~"httproute-.+-gw-.+"`

	readyQuery  = `max by (namespace, deployment) (kube_deployment_status_replicas_ready{` + inAppNamespace + `})`
	wantedQuery = `max by (namespace, deployment) (kube_deployment_spec_replicas{` + inAppNamespace + `})`

	// Traefik names a router httproute-<namespace>-<route>-gw-<gateway>…: the
	// label "route" becomes <namespace>-<route>.
	byRoutePrefix = ` (label_replace(rate(`
	byRouteSuffix = `[2m]), "route", "$1", "router", "httproute-(.+)-gw-.+"))`

	requestsQuery = `sum by (route)` + byRoutePrefix + `traefik_router_requests_total{` + ofRoute + `}` + byRouteSuffix
	errorsQuery   = `sum by (route)` + byRoutePrefix + `traefik_router_requests_total{` + ofRoute + `,code=~"5.."}` + byRouteSuffix
	p95Query      = `histogram_quantile(0.95, sum by (le, route)` + byRoutePrefix + `traefik_router_request_duration_seconds_bucket{` + ofRoute + `}` + byRouteSuffix + `)`
	// Without Traefik's numbers, no requests would look like no traffic.
	traefikUpQuery = `max(up{job="traefik"})`

	memoryQuery = `max by (namespace, pod, container) (container_memory_working_set_bytes{container!="",` + inAppNamespace + `})`
	limitQuery  = `max by (namespace, container) (kube_pod_container_resource_limits{resource="memory",` + inAppNamespace + `})`
)

// sample is one series of an answer: its labels and its value, always finite.
type sample struct {
	labels map[string]string
	value  float64
}

// measurements is what Prometheus knows about every application, before it is
// matched with the catalog.
type measurements struct {
	at time.Time
	// By namespace and Deployment name, joined with a slash.
	ready, wanted map[string]float64
	// By <namespace>-<route>.
	requests, errors, p95 map[string]float64
	traefikUp             bool
	// By namespace.
	memory map[string]memorySignal
}

// signalSource reads the measurements from Prometheus, and keeps the last
// answer so that many open pages cost no more than one.
type signalSource struct {
	queryURL string
	http     *http.Client
	now      func() time.Time

	mu      sync.Mutex // held while Prometheus is asked: the others wait for that answer
	expires time.Time
	last    *measurements
	lastErr error
}

// newSignalSource returns the source for the Prometheus at baseURL, which
// loadConfig has checked.
func newSignalSource(baseURL string) *signalSource {
	return &signalSource{
		queryURL: baseURL + "/api/v1/query",
		http: &http.Client{
			// Its own transport, so no proxy from the environment is used.
			Transport: &http.Transport{MaxIdleConnsPerHost: 8, IdleConnTimeout: 90 * time.Second},
			// Prometheus does not redirect. Whatever does is not Prometheus.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		now: time.Now,
	}
}

// read returns the current measurements, at most signalsTTL old. A failure is
// kept as long as an answer, so that a Prometheus that is gone delays one
// request in ten seconds and not every one. fresh reports whether Prometheus
// was asked just now.
func (s *signalSource) read(ctx context.Context) (m *measurements, fresh bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.now().Before(s.expires) {
		return s.last, false, s.lastErr
	}
	// The answer is for every request, so the one that happens to ask must not
	// cancel it when its page is closed.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), signalsTimeout)
	defer cancel()
	s.last, s.lastErr = s.measure(ctx)
	s.expires = s.now().Add(signalsTTL)
	return s.last, true, s.lastErr
}

// measure runs every query. One that fails fails all of them: half of the
// numbers would look like an application with a problem. All are asked about the
// same moment: a few milliseconds apart, the errors would not match the requests.
func (s *signalSource) measure(ctx context.Context) (*measurements, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	at := s.now()

	var ready, wanted, requests, errs, p95, traefikUp, memory, limits []sample
	queries := []struct {
		name, query string
		dst         *[]sample
	}{
		{"ready replicas", readyQuery, &ready},
		{"wanted replicas", wantedQuery, &wanted},
		{"requests", requestsQuery, &requests},
		{"errors", errorsQuery, &errs},
		{"latency", p95Query, &p95},
		{"traefik", traefikUpQuery, &traefikUp},
		{"memory", memoryQuery, &memory},
		{"memory limits", limitQuery, &limits},
	}
	errc := make(chan error, len(queries))
	for _, q := range queries {
		go func() {
			samples, err := s.query(ctx, q.query, at)
			if err != nil {
				err = fmt.Errorf("query %s: %w", q.name, err)
			}
			*q.dst = samples
			errc <- err
		}()
	}
	var first error
	for range queries {
		if err := <-errc; err != nil && first == nil {
			first = err
			cancel() // the others are of no use any more
		}
	}
	if first != nil {
		return nil, first
	}

	byDeployment := func(l map[string]string) string { return l["namespace"] + "/" + l["deployment"] }
	byRoute := func(l map[string]string) string { return l["route"] }
	return &measurements{
		at:        at,
		ready:     index(ready, byDeployment),
		wanted:    index(wanted, byDeployment),
		requests:  index(requests, byRoute),
		errors:    index(errs, byRoute),
		p95:       index(p95, byRoute),
		traefikUp: len(traefikUp) == 1 && traefikUp[0].value == 1,
		memory:    fullest(memory, limits),
	}, nil
}

// index maps the values of samples by a key made from their labels.
func index(samples []sample, key func(map[string]string) string) map[string]float64 {
	values := make(map[string]float64, len(samples))
	for _, s := range samples {
		values[key(s.labels)] = s.value
	}
	return values
}

// fullest returns, for each namespace, the container nearest to its limit.
// Containers without a limit are left out.
func fullest(used, limits []sample) map[string]memorySignal {
	key := func(l map[string]string) string { return l["namespace"] + "/" + l["container"] }
	limitOf := index(limits, key)
	memory := map[string]memorySignal{}
	for _, u := range used {
		m := memorySignal{Container: u.labels["container"], UsedBytes: u.value, LimitBytes: limitOf[key(u.labels)]}
		if m.LimitBytes <= 0 {
			continue
		}
		ns := u.labels["namespace"]
		if top, ok := memory[ns]; !ok || m.UsedBytes/m.LimitBytes > top.UsedBytes/top.LimitBytes {
			memory[ns] = m
		}
	}
	return memory
}

// query runs one instant query, at the given time. Its errors are for the log, never for the
// browser. They leave out the URL that net/http puts in its own, which holds
// the whole query, and anything that the server answered.
func (s *signalSource) query(ctx context.Context, query string, at time.Time) ([]sample, error) {
	target := s.queryURL + "?" + url.Values{"query": {query}, "time": {at.UTC().Format(time.RFC3339Nano)}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, errors.New("cannot build the request")
	}
	req.Header.Set("Accept", "application/json")

	resp, err := s.http.Do(req)
	if err != nil {
		if urlErr, ok := errors.AsType[*url.Error](err); ok {
			err = urlErr.Err
		}
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxQueryAnswerLen+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxQueryAnswerLen {
		return nil, fmt.Errorf("the answer is larger than %d bytes", maxQueryAnswerLen)
	}
	return parseVector(body)
}

// parseVector reads the answer to an instant query. A value that is not a
// finite number says nothing, such as a percentile of no requests (NaN), and
// is left out: JSON has no way to write it either.
func parseVector(body []byte) ([]sample, error) {
	var answer struct {
		Status string `json:"status"`
		Data   struct {
			ResultType string `json:"resultType"`
			Result     []struct {
				Metric map[string]string `json:"metric"`
				// The time, a number, then the value, a string.
				Value [2]any `json:"value"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	if answer.Status != "success" || answer.Data.ResultType != "vector" {
		return nil, errors.New("the answer is not a vector")
	}
	samples := make([]sample, 0, len(answer.Data.Result))
	for _, r := range answer.Data.Result {
		text, ok := r.Value[1].(string)
		if !ok {
			return nil, errors.New("a value is missing")
		}
		value, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil, errors.New("a value is not a number")
		}
		if math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}
		samples = append(samples, sample{labels: r.Metric, value: value})
	}
	return samples, nil
}

// of returns the signals of one application in one environment. The Golden
// Path names the namespace <app>-<env>, and the Deployment and the route <app>.
func (m *measurements) of(name, env string, routed bool) envSignals {
	lookup := func(values map[string]float64, key string) *float64 {
		if v, ok := values[key]; ok {
			return &v
		}
		return nil
	}
	namespace := name + "-" + env
	s := envSignals{
		Ready:  lookup(m.ready, namespace+"/"+name),
		Wanted: lookup(m.wanted, namespace+"/"+name),
	}
	if memory, ok := m.memory[namespace]; ok {
		s.Memory = &memory
	}

	route := namespace + "-" + name
	requests := m.requests[route]
	switch {
	case !routed:
		s.Traffic = trafficNoRoute
	case !m.traefikUp:
		s.Traffic = trafficUnknown
	case requests <= 0:
		s.Traffic = trafficNone
	default:
		s.Traffic = trafficMeasured
		share := m.errors[route] / requests
		if share > 1-1e-9 {
			share = 1 // all of them, whatever the rounding of the sums
		}
		s.RequestsPerSecond, s.ErrorShare = &requests, &share
		s.P95Seconds = lookup(m.p95, route)
	}
	return s
}

// readSignals returns the current measurements, or nil, and one of the states
// ready, not configured and unavailable.
func readSignals(ctx context.Context, cfg handlerConfig) (*measurements, string) {
	if cfg.Signals == nil {
		return nil, stateNotConfigured
	}
	m, fresh, err := cfg.Signals.read(ctx)
	if err != nil {
		if fresh { // once for each failure, not for each page
			cfg.Logger.Warn("signals unavailable", "error", err.Error())
		}
		return nil, stateUnavailable
	}
	return m, stateReady
}

// signalsAnswer is what GET /api/signals returns.
type signalsAnswer struct {
	// Status is ready, not configured or unavailable, as for self-service.
	Status string `json:"status"`
	// Grafana is the address of the dashboards, if there is one.
	Grafana string `json:"grafana,omitempty"`
	// Time is when the numbers were read.
	Time *time.Time `json:"time,omitempty"`
	// Apps maps an application, then an environment, to its signals.
	Apps map[string]map[string]envSignals `json:"apps,omitempty"`
}

// handleSignals serves GET /api/signals: always 200 when the catalog can be
// read, so that the page can tell the states apart. It takes nothing from the
// request.
func handleSignals(cfg handlerConfig) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		answer := signalsAnswer{Status: stateNotConfigured, Grafana: cfg.GrafanaURL}
		if cfg.Signals == nil {
			writeJSON(w, http.StatusOK, answer)
			return
		}
		catalog, err := readCatalog(cfg.Apps)
		if err != nil {
			writeCatalogError(w, cfg.Logger, err)
			return
		}
		m, state := readSignals(r.Context(), cfg)
		answer.Status = state
		if m == nil {
			writeJSON(w, http.StatusOK, answer)
			return
		}

		at := m.at.UTC().Truncate(time.Second)
		answer.Time = &at
		answer.Apps = map[string]map[string]envSignals{}
		for _, a := range catalog {
			envs := map[string]envSignals{}
			for env := range a.Tags {
				envs[env] = m.of(a.Name, env, a.routed[env])
			}
			answer.Apps[a.Name] = envs
		}
		writeJSON(w, http.StatusOK, answer)
	}
}

func writeCatalogError(w http.ResponseWriter, logger *slog.Logger, err error) {
	logger.Error("cannot read the applications", "error", err.Error())
	writeJSON(w, http.StatusInternalServerError,
		map[string]string{"error": "cannot read the applications"})
}
