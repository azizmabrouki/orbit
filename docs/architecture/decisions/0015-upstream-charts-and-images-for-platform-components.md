# ADR-0015: Upstream charts and images for platform components

- **Status:** Accepted
- **Date:** 2026-12-04

## Context

From the GitOps phase on, Orbit installs third-party platform components
with Helm through Argo CD ([ADR-0003](0003-gitops-delivery-with-argo-cd.md)):
Argo CD itself, Traefik, the SOPS operator, and later the observability
stack and Kyverno. Each needs a chart and the images that chart deploys.
Until now Orbit had no rule for where those come from.

Every component planned in the other records publishes its own Helm chart
and images, maintained by the project that writes the software:

| Component | Maintained by |
|---|---|
| Argo CD | Argo project (`argo-helm`) |
| Traefik | Traefik Labs |
| sops-secrets-operator | its own project |
| Prometheus, Prometheus Operator, kube-state-metrics, node-exporter | Prometheus community |
| Grafana, Loki, Alloy | Grafana Labs |
| Kyverno | Kyverno project |

Repackaged catalogs such as Bitnami's are a common alternative. In 2025
Broadcom moved Bitnami's versioned images to a legacy repository that no
longer receives updates; the free tier keeps only the `latest` tag of a
subset of images, intended for development. Pinned, updated versions now
need a paid subscription.

## Decision

- **Charts and images come from the project that maintains the
  component**: its own Helm repository (HTTP or OCI) and its own image
  registry, as the upstream chart references by default.
- **Bitnami charts and images are not used.**
- A **community chart** is used only when the project publishes none. The
  reason is written in the component's documentation.
- Every chart is **pinned to an exact version** in its Argo CD Application
  (`targetRevision`). No ranges, no `latest`. Images follow the chart's
  version unless a value overrides them for a stated reason.
- Charts are **pulled from their upstream repository** at the pinned
  version, not copied into this repository.
- Each component's **values live in Git** under
  `gitops/platform/<component>/`, next to its Application. The Application
  combines the upstream chart with that values file (Argo CD multi-source
  Application). Values stay minimal: only what Orbit changes from the
  chart's defaults, such as the trimmed configurations, resource requests
  and limits ([ADR-0013](0013-16-gb-host-baseline-and-resource-budget.md)).
- The bootstrap script installs Argo CD from the **same chart version and
  values file** as Argo CD's own Application, so that Argo CD adopts its
  installation without changes.

## Consequences

- Positive: components are installed as their maintainers document and
  test them, with their security fixes published where Orbit looks.
- Positive: no dependency on a vendor catalog whose terms can change.
- Positive: a chart upgrade is a one-line pull request that changes a
  version, reviewed and reverted like any other change.
- Negative: Orbit depends on each upstream repository being reachable when
  Argo CD renders a chart. A cluster cannot sync while one is down.
- Negative: charts from different projects differ in structure and value
  names. Each component's values file is written against its own chart.
- Neutral: chart versions are updated by hand. Dependabot does not read
  Argo CD Applications; automating these updates is a separate decision.

## Alternatives considered

- **Bitnami charts and images**: one consistent structure across
  components, but versioned images are no longer maintained for free, and
  the software is repackaged by a third party.
- **Charts copied into the repository** (vendored): works without access
  to upstream and shows every chart change in review, but adds thousands of
  generated lines and must be refreshed by hand.
- **Per-component choice with no rule**: flexible, but each choice is
  argued again, and nothing keeps unmaintained sources out.
