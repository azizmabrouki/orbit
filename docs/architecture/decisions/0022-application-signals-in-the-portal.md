# ADR-0022: Application signals in the portal

- **Status:** Accepted
- **Date:** 2026-12-29

## Context

[ADR-0009](0009-observability.md) says that the portal links to, or displays,
each application's signals, and leaves open which and how. Prometheus now
scrapes every application, and Grafana shows a dashboard for each, behind a
login. The portal shows what is deployed and whether Argo CD considers it
healthy ([ADR-0020](0020-deployed-portal-data-sources.md)), but not whether the
application answers requests.

Three properties of the current setup matter:

- Prometheus has no login. A NetworkPolicy lets only Grafana and Prometheus
  itself connect to it.
- The portal has no sign-in and is reachable from the host only
  ([ADR-0021](0021-portal-write-access.md)).
- Observability can be switched off, and the portal must keep working then.

## Decision

**The portal shows a few numbers and links to Grafana for the rest.**

- For each application and environment: ready replicas, requests per second,
  share of 5xx answers, 95th percentile latency, and memory against its limit.
- Each has a link to the application's dashboard in Grafana, which keeps its
  own login. The portal shows no history, no logs and no charts.

**The portal's server asks Prometheus, with fixed queries.**

- The Go backend calls Prometheus's HTTP API inside the cluster. The queries are
  written in its code. The only variable parts are the application and the
  environment, and both must exist in the catalog.
- The browser never sends a query and never connects to Prometheus. The portal's
  API returns numbers only.
- Answers are kept for a few seconds, so that many open pages cause no more
  queries than one.

**Access is a network rule in platform configuration.**

- The NetworkPolicy of Prometheus also admits the portal's pods in the portal's
  own namespaces. As with the portal's `Role` (ADR-0020), an application cannot
  grant this to itself: it is a reviewed platform change.
- There is no new credential.

**The signals are optional.**

- Without an address for Prometheus, when it does not answer within a short time,
  or when observability is off, the portal says that the signals are unavailable.
  Everything else works as before.

## Consequences

- Positive: a developer sees whether an application works without leaving the
  portal or signing in to Grafana.
- Positive: no secret to create, store or rotate.
- Positive: the numbers come from the same source as the dashboards.
- Negative: network rules cannot limit what is read. Whoever takes over the
  portal's pod can read every metric in Prometheus: names, traffic and resource
  use, but no secrets and no logs.
- Negative: everyone who can open the portal sees these numbers without signing
  in. That is acceptable while it is reachable from the host only; exposing it
  further already requires sign-in (ADR-0021).
- Negative: the queries exist twice, in the portal and in the dashboards, and
  must be kept in step.

## Alternatives considered

- **Links to Grafana only** — nothing to build, but it needs a second login to
  learn whether an application is up.
- **Grafana panels embedded in the portal** — needs anonymous access or a shared
  session, which contradicts the login required for Grafana.
- **Grafana's API with a service account token** — would add access control, but
  also a long-lived credential, for data that the portal shows without sign-in.
- **The Kubernetes metrics API** — CPU and memory only, no requests, errors or
  latency, and it needs another permission.
- **An authenticating proxy in front of Prometheus** — could limit the queries,
  but is one more component to run for a single trusted client.
