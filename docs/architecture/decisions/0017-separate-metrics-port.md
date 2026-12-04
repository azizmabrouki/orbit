# ADR-0017: Separate metrics port for Golden Path workloads

- **Status:** Accepted
- **Date:** 2026-12-04

## Context

[ADR-0002](0002-developer-contract.md) makes each application responsible
for a `/metrics` endpoint, and requires it to listen on the configured
port. In practice workloads serve `/metrics` on that same application
port. The Golden Path chart's HTTPRoute sends every path of
`<app>.<env>.<domain>` to that port
([ADR-0005](0005-gateway-api-with-traefik.md)), so an application's
metrics are reachable by anyone who can reach its route.

Locally that is harmless. It stops being harmless as soon as Orbit runs
anywhere reachable from outside the host, which is being considered (open
question 10). Metrics can reveal internal names, versions, traffic volumes
and error rates.

Gateway API's standard resources cannot deny one path of a route: an
HTTPRoute only selects traffic and forwards it. Blocking `/metrics` at the
route would need Traefik-specific middleware, which ADR-0005 rules out.

## Decision

- A Golden Path workload serves **`/metrics` on a separate port**, the
  **metrics port**, and **not** on its application port.
- The chart passes the metrics port to the container as the environment
  variable **`METRICS_PORT`**, next to `PORT`. Its value is the chart
  value `metrics.port`, **default 9090**, validated by the schema (an
  unprivileged port, different from `service.port`).
- The chart declares a container port and a Service port named
  `metrics`. The HTTPRoute keeps sending traffic only to the application
  port; the ServiceMonitor scrapes the `metrics` port.
- The application port keeps serving application traffic and the
  `/healthz` and `/readyz` probes.
- When network policies are added, the metrics port accepts traffic only
  from the monitoring namespace, and the application port from the gateway.
- `metrics.enabled` keeps its current meaning: it only controls whether
  the chart creates a ServiceMonitor. The metrics port is always part of
  the contract.
- Because this changes what a workload must do, the chart's version
  changes as a breaking change (ADR-0002).

## Consequences

- Positive: metrics are never reachable through the Gateway, whatever the
  domain or environment, without relying on any gateway feature.
- Positive: network policies can treat the two kinds of traffic
  separately, and scraping does not mix with application traffic in the
  access logs or request metrics.
- Positive: this is the common practice for Prometheus-instrumented
  services, so workloads written elsewhere fit the contract.
- Negative: every Golden Path workload runs a second listener. The
  existing workload, `orbit-demo`, has to change before it is deployed
  through Argo CD.
- Negative: one more port in the contract, the documentation and the
  network policies.

## Alternatives considered

- **Block `/metrics` at the route with Traefik middleware**: no change to
  workloads, but it uses Traefik-specific resources (ADR-0005) and protects
  metrics only as long as every route keeps the rule.
- **Routes that list each application's public paths**: precise, but
  every application must declare its paths in its manifest, which enlarges
  the contract for a problem that a port solves.
- **Accept the exposure until a cloud environment exists**: no work now,
  but the gap would have to be fixed under time pressure later, and
  `orbit-demo` would be deployed through Argo CD with the old contract
  first.
