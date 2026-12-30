# Architecture Decision Records

This directory is the authoritative record of the architecture and technology
decisions behind Orbit. Each record describes the context, the decision, its
consequences and the alternatives that were considered.

## Rules

- A decision is recorded when it is made, in the same change that relies on
  it.
- Accepted records are immutable. A decision that changes is superseded by a
  new record, and the old record is marked **Superseded by ADR-NNNN**.
- Anything undecided or contradictory goes under
  [Open questions](#open-questions), never into a record.

## Status values

- **Proposed**: under discussion
- **Accepted**: part of Orbit's design
- **Superseded**: replaced by a later record (linked)
- **Accepted; … superseded by ADR-NNNN**: the named part is replaced by a
  later record (linked); the rest of the record stands

## Index

| ADR | Title | Decision in brief | Status |
|---|---|---|---|
| [0001](0001-local-first-zero-cost-runtime.md) | Local-first, zero-cost platform runtime | Single-node k3d/K3s on a laptop; public GitHub repository, Actions and GHCR; no Terraform; optional capabilities can be switched off | Accepted; host requirement and resource budget superseded by 0013 |
| [0002](0002-developer-contract.md) | Developer contract: the Orbit application manifest | `orbit.yaml` plus `env/<env>.yaml` is the values input of the `helm/orbit-app` Golden Path chart, validated by `values.schema.json` | Accepted; where `/metrics` is served superseded by 0017 |
| [0003](0003-gitops-delivery-with-argo-cd.md) | GitOps delivery with Argo CD | Argo CD is the only applier after bootstrap: app-of-apps, one ApplicationSet-generated Application per application and environment, single repository, no cluster credentials in CI | Accepted |
| [0004](0004-environments-and-promotion.md) | Environments and promotion | Two environments (`dev`, `prod`); immutable SHA tags; CI updates dev; prod promotion by pull request; rollback by revert | Accepted; direct dev-tag push superseded by 0014 |
| [0005](0005-gateway-api-with-traefik.md) | Traffic management with Gateway API and Traefik | Gateway API implemented by Traefik, installed through GitOps; `<app>.<env>.localhost`; TLS deferred | Accepted |
| [0006](0006-secrets-with-sops-and-age.md) | Secrets management with SOPS and age | SOPS + age, decrypted inside the cluster by an operator; age key kept outside Git | Accepted |
| [0007](0007-developer-portal.md) | Developer portal | Custom portal (React, TypeScript, Vite + Go backend, one container) that writes only through pull requests and has no database | Accepted |
| [0008](0008-ci-and-supply-chain-security.md) | CI and supply-chain security | GitHub Actions: test → build → Trivy scan + SBOM → GHCR → dev tag update; SHA-pinned actions; cosign deferred to the security phase, added by 0024 | Accepted |
| [0009](0009-observability.md) | Observability | Prometheus + Grafana (trimmed), Loki + Alloy; can be switched off; tracing deferred | Accepted; 8 GB consequence superseded by 0013 |
| [0010](0010-policy-enforcement-with-kyverno.md) | Policy enforcement with Kyverno | Kyverno in the security phase: Audit then Enforce, same policies checked in CI | Accepted; resource and registry rules superseded by 0023 |
| [0011](0011-go-for-platform-services.md) | Go for platform-owned services | Go for platform-owned services, starting with `orbit-demo` | Accepted |
| [0012](0012-native-linux-development-environment.md) | Native Linux development environment | Develop on native Ubuntu with Docker Engine; measurements are compared with the budget, not with free memory | Accepted; budget target superseded by 0013 |
| [0013](0013-16-gb-host-baseline-and-resource-budget.md) | 16 GB host baseline and revised resource budget | Minimum host 16 GB RAM, ≥ 6 GiB for containers; core ≤ 2.5 GiB, observability ≤ 2 GiB, policy ≤ 0.5 GiB, everything ≤ 5 GiB; all capabilities on by default; explicit requests and limits, measured on install | Accepted |
| [0014](0014-dev-tag-updates-through-auto-merged-pull-requests.md) | Dev image tag updates through auto-merged pull requests | `main` protected by a ruleset (pull requests, required checks, no bypass); CI opens one dev-tag pull request per app and auto-merges it; people merge everything else; CI authenticates as a GitHub App | Accepted |
| [0015](0015-upstream-charts-and-images-for-platform-components.md) | Upstream charts and images for platform components | Charts and images from each component's own project, never Bitnami; community chart only with a stated reason; exact chart versions pulled from upstream; values in `gitops/platform/<component>/` | Accepted |
| [0016](0016-node-memory-cap.md) | Memory cap on the k3d node | The k3d server node is capped at 6 GiB (`serversMemory`): the 5 GiB everything-enabled budget plus 1 GiB headroom; changed only with the ceilings | Accepted |
| [0017](0017-separate-metrics-port.md) | Separate metrics port for Golden Path workloads | Workloads serve `/metrics` on a separate port (`METRICS_PORT`, default 9090), never on the application port; the route targets only the application port, the ServiceMonitor the metrics port | Accepted |
| [0018](0018-sops-secrets-operator.md) | In-cluster decryption with sops-secrets-operator | sops-secrets-operator (upstream chart, one cluster-wide replica) turns `SopsSecret` resources into Secrets; bootstrap injects the age key from the host and checks it against `.sops.yaml`; KSOPS not used | Accepted |
| [0019](0019-application-secrets.md) | Application secrets in the developer contract | An app's secrets per environment are one `SopsSecret` file, `gitops/apps/<app>/secrets/<env>.enc.yaml`, applied by the environment's Application; `orbit.yaml` declares key names; the chart maps them to env vars; CI checks the pairing; rotation bumps `secrets.revision` | Accepted |
| [0020](0020-deployed-portal-data-sources.md) | Data sources of the deployed portal | The deployed portal reads the manifests from a git-sync sidecar (public repository, no credential) and Argo CD sync and health from `Application` resources through the Kubernetes API, with a read-only `Role` granted in platform configuration; no Argo CD token | Accepted |
| [0021](0021-portal-write-access.md) | Portal write access to GitHub | The portal opens pull requests as its own GitHub App, separate from CI's, installed on the Orbit repository only, with its key as an application secret; it never merges; the cluster publishes port 80 on the host's loopback address only | Accepted |
| [0022](0022-application-signals-in-the-portal.md) | Application signals in the portal | The portal shows a few live numbers per application and environment and links to Grafana for the rest; its server asks Prometheus with fixed queries, never the browser; access is a NetworkPolicy rule in platform configuration, no credential; without observability the signals are "unavailable" | Accepted |
| [0023](0023-policy-scope-and-failure-behaviour.md) | Policy scope and behaviour when Kyverno is unavailable | Basic policies enforced by the API server through generated ValidatingAdmissionPolicies; the signature check fails closed; enforced everywhere except listed platform namespaces, which are only reported; no CPU limit required | Accepted |
| [0024](0024-keyless-image-signing.md) | Keyless image signing in CI | cosign without a stored key, in the `publish` job (`id-token: write`), public transparency log; admission accepts only Orbit's image workflow on `main` | Accepted |

## Deferred by decision

These items are decided: they are introduced when there is a reason for them.

| Item | Introduced when | ADR |
|---|---|---|
| Distributed tracing (OpenTelemetry, Tempo) | A workload scenario needs it | 0009 |
| Alertmanager | Alerting is demonstrated | 0009 |
| TLS | There is a need to demonstrate it | 0005 |
| Portal sign-in with GitHub OAuth | After single-user local use | 0007 |
| Terraform | There is cloud infrastructure to manage | 0001 |

## Open questions

1. *Resolved by [ADR-0018](0018-sops-secrets-operator.md)* (SOPS
   operator).
2. *Resolved by
   [ADR-0014](0014-dev-tag-updates-through-auto-merged-pull-requests.md)*
   (branch protection and CI's dev tag updates). Kept so that the other
   questions keep their numbers.
3. *Resolved by [ADR-0021](0021-portal-write-access.md)* (portal GitHub
   credential).
4. *Resolved by
   [ADR-0023](0023-policy-scope-and-failure-behaviour.md)*
   (Kyverno failure policy).
5. *Resolved by
   [ADR-0015](0015-upstream-charts-and-images-for-platform-components.md)*
   (chart and image sourcing).
6. *Resolved by [ADR-0017](0017-separate-metrics-port.md)* (`/metrics`
   through the route).
7. *Resolved by
   [ADR-0023](0023-policy-scope-and-failure-behaviour.md)*
   (CPU limits).
8. *Resolved by [ADR-0016](0016-node-memory-cap.md)* (node memory cap).
9. **Platform chart updates.**
   [ADR-0015](0015-upstream-charts-and-images-for-platform-components.md)
   pins each platform chart in its Argo CD Application, which Dependabot
   does not read, so versions are updated by hand. Whether to automate
   these updates, and with which tool, is undecided.
10. **Cloud environment.** Orbit runs only on a local k3d cluster
    ([ADR-0001](0001-local-first-zero-cost-runtime.md)). An optional,
    short-lived cloud environment, created with Terraform on a managed
    Kubernetes service and bootstrapped from the same Git repository, with
    a real domain and TLS, would show that the platform is not tied to the
    local runtime. Whether to add it, on which provider, and how to keep it
    within free credits are undecided. It would partly change ADR-0001 and
    ADR-0005 (TLS deferred), and is planned after the observability phase.
    Until then, local-only assumptions (the `localhost` base domain, the
    k3d load balancer) stay configurable rather than hard-coded.
11. *Resolved by [ADR-0020](0020-deployed-portal-data-sources.md)*
    (portal manifest source).
12. **The core platform's memory share.** At rest on a new cluster the core
    platform used 2951 MiB on 2026-12-30, 391 MiB more than its share of
    2.5 GiB in
    [ADR-0013](0013-16-gb-host-baseline-and-resource-budget.md). The total
    was within its budget (3531 of 5120 MiB). K3s itself is the reason: its
    allocation was measured on an empty cluster. Whether to reduce the use
    or to divide the same total differently, in a new record, is undecided.
    See the
    [memory baseline](../../operations/memory-baseline.md#2026-12-30--a-new-cluster-with-kyverno).
13. **Application pods before the policies on a new cluster.**
    [ADR-0023](0023-policy-scope-and-failure-behaviour.md) lets the signature
    check fail closed while Kyverno is unavailable. On a new cluster this does
    not hold until Kyverno's policies exist: on 2026-12-30 five application
    pods started 3 min 44 s before them and ran unchecked until they were
    replaced. Making the applications wait would let a Kyverno that breaks
    later hold back its own repair, or needs a kind of Orbit's own. Whether to
    accept the gap or to close it, in a new record, is undecided. See
    [Policies](../../operations/policies.md#on-a-new-cluster).

## Template

```markdown
# ADR-NNNN: Title

- **Status:** Proposed | Accepted | Superseded by ADR-XXXX
- **Date:** YYYY-MM-DD

## Context

## Decision

## Consequences

## Alternatives considered
```
