# orbit-demo

orbit-demo is Orbit's sample workload: a small Go HTTP service used to
exercise the platform. It is also the reference implementation of the Golden
Path workload contract
([ADR-0002](../../docs/architecture/decisions/0002-developer-contract.md),
[ADR-0011](../../docs/architecture/decisions/0011-go-for-platform-services.md)):
it listens on a configured port, exposes health and readiness endpoints
there and metrics on a separate port
([ADR-0017](../../docs/architecture/decisions/0017-separate-metrics-port.md)),
writes JSON logs to stdout, shuts down gracefully and runs as a non-root
user in a minimal image.

## Endpoints

All responses are JSON (`Content-Type: application/json`), except `/metrics`.

Application port (`PORT`, default 8080):

| Request | Response |
|---|---|
| `GET /` | 200 `{"service":"orbit-demo","message":…,"version":…,"hostname":…,"secret_configured":…}` |
| `GET /healthz` | 200 `{"status":"ok"}` while the process runs (liveness; checks nothing else) |
| `GET /readyz` | 200 `{"status":"ready"}`; 503 `{"status":"shutting down"}` once shutdown starts |
| Unknown path, including `/metrics` | 404 `{"error":"not found"}` |
| Wrong method on a known path | 405 `{"error":"method not allowed"}`, `Allow: GET, HEAD` |

Metrics port (`METRICS_PORT`, default 9090):

| Request | Response |
|---|---|
| `GET /metrics` | Prometheus text exposition |
| Unknown path | 404 `{"error":"not found"}` |
| Wrong method on `/metrics` | 405 `{"error":"method not allowed"}`, `Allow: GET, HEAD` |

`/metrics` is never served on the application port, so it is never
reachable through the Gateway: the route only sends traffic to the
application port.

orbit-demo has no dependencies, so it is ready as soon as its listener
accepts requests.

### Metrics

- Go runtime (`go_*`) and process (`process_*`) metrics.
- `http_requests_total{method,route,code}` and
  `http_request_duration_seconds{method,route}` (histogram, default buckets).
- `orbit_demo_build_info{version}`, always 1.

The request metrics count application traffic only: scrapes of the
metrics port are not counted.

`route` is the registered route (`/`, `/healthz`, `/readyz`), never the
raw request path; anything else, including `/metrics` on the application
port, is `route="unmatched"`. Unknown methods are counted as
`method="OTHER"`. Both keep label cardinality bounded.

## Configuration

Environment variables, validated at startup. An invalid value logs one JSON
error line and the process exits with code 1.

| Variable | Default | Meaning |
|---|---|---|
| `PORT` | `8080` | Application port (1–65535) |
| `METRICS_PORT` | `9090` | Metrics port (1–65535), must differ from `PORT` |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `MESSAGE` | `Hello from Orbit` | Returned by `/`, so a configuration change made through Git is visible |
| `DEMO_TOKEN` | unset | A secret, delivered by the platform from `gitops/apps/orbit-demo/secrets/<env>.enc.yaml` ([Application secrets](../../docs/deployment/secrets.md#application-secrets)). `/` reports `"secret_configured": true` when it is set and not empty, `false` otherwise. The value is never logged, returned or included in an error; nothing else uses it |
| `SHUTDOWN_DRAIN` | `5s` | Time between readiness turning 503 and the listener closing (Go duration, ≥ 0) |
| `SHUTDOWN_TIMEOUT` | `10s` | Maximum time for in-flight requests to finish (Go duration, > 0) |

## Logs

One JSON object per line on stdout, with `time`, `level` and `msg`:

- a startup line with the version, both listen addresses (`addr`,
  `metrics_addr`) and the effective configuration (for `DEMO_TOKEN`, only
  `secret_configured`, never the value);
- one `request` line per application request at `info`, with `method`,
  `path`, `route`, `status` and `duration_ms`. Requests to `/healthz` and
  `/readyz` are logged at `debug` only, so probes don't flood the logs.
  Scrapes of the metrics port are not logged;
- the shutdown steps.

```json
{"time":"…","level":"INFO","msg":"request","method":"GET","path":"/","route":"/","status":200,"duration_ms":0.393}
```

## Graceful shutdown

On SIGTERM or SIGINT:

1. `/readyz` returns 503 and a `shutting down` line is logged. Keep-alive
   connections are closed after their current request.
2. Both servers keep serving for `SHUTDOWN_DRAIN`, so Kubernetes can
   remove the pod from its endpoints before the listeners close, and a
   scrape during shutdown still works.
3. Both listeners close and in-flight requests on either port get up to
   `SHUTDOWN_TIMEOUT`, shared, to finish.
4. Exit code 0 on a clean shutdown, 1 if the timeout is hit.

If either server fails, the other one is shut down and the process exits
with code 1.

The defaults (5 s + 10 s) stay under Kubernetes' default 30 s termination
grace period. After a failed liveness probe the chart gives only 5 s, so
Kubernetes kills the process before in-flight requests get their 10 s.

## Image

- Multi-stage build: `golang:1.27.5` builds a static binary
  (`CGO_ENABLED=0`, `-trimpath`, `-s -w`); the runtime image is
  `gcr.io/distroless/static-debian13:nonroot`. Both are pinned by digest.
- The final image holds only the binary on top of distroless: no shell, no
  package manager.
- Runs as user `65532:65532` (numeric, so Kubernetes can enforce
  `runAsNonRoot`), exposes 8080 and 9090, and the binary is PID 1 (exec-form
  `ENTRYPOINT`).
- The version is injected at build time from the `VERSION` build argument
  (default `dev`) and is also the `org.opencontainers.image.revision` label.
  Images are tagged with the commit SHA, never `latest`; the `local` tag below
  is for local use only and is never pushed.

### Published image

CI builds, scans and publishes the image
([CI: Image pipeline](../../docs/deployment/ci.md#image-pipeline)):

- Published to `ghcr.io/azizmabrouki/orbit-demo`, a public package, only
  from `main`: after every merged change to `apps/orbit-demo/` or to the
  pipeline.
- Tagged with the first 7 characters of the commit on `main` (for example
  `ghcr.io/azizmabrouki/orbit-demo:7fe862e`), the same value as the
  reported version and the `org.opencontainers.image.revision` label. Tags
  are never overwritten and there is no `latest`.
- Not published if Trivy finds a fixable critical vulnerability. Each
  build's CycloneDX SBOM is a workflow artifact of its run.

```sh
docker pull ghcr.io/azizmabrouki/orbit-demo:<tag>
```

## Build, run and test locally

Requires Go 1.27 and Docker. Commands run from the repository root.

```sh
# Tests
cd apps/orbit-demo
gofmt -l .
go vet ./...
go test -race ./...
cd ../..

# Image
docker build --build-arg VERSION=$(git rev-parse --short HEAD) \
  -t orbit-demo:local apps/orbit-demo

# Run with the same restrictions the platform applies
docker run --rm -p 8080:8080 -p 9090:9090 --read-only --cap-drop=ALL \
  --security-opt no-new-privileges orbit-demo:local

curl -s localhost:8080/
curl -s localhost:8080/healthz
curl -s localhost:8080/readyz
curl -s localhost:9090/metrics
curl -s localhost:8080/metrics   # 404: not on the application port

# Overrides
docker run --rm -p 8081:8081 -p 9091:9091 -e PORT=8081 -e METRICS_PORT=9091 \
  -e MESSAGE="Hello from dev" orbit-demo:local
```

Without Docker: `go run .` from `apps/orbit-demo/` (version `dev`).
