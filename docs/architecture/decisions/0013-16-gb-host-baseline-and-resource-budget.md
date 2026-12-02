# ADR-0013: 16 GB host baseline and revised resource budget

- **Status:** Accepted
- **Date:** 2026-12-02

## Context

[ADR-0001](0001-local-first-zero-cost-runtime.md) set Orbit's target host
to an 8 GB laptop, where the container runtime typically has 3.5–4 GiB,
and derived a memory budget of at most 1.5 GiB for the core platform and
3 GiB with every optional capability enabled.
[ADR-0012](0012-native-linux-development-environment.md) kept that budget
when development moved to native Linux.

Orbit's audience is engineers who build and operate a local Internal
Developer Platform. For that audience 16 GB of RAM is a common workstation
baseline, and the 8 GB target was forcing trade-offs that weaken the
platform: the expensive capabilities could not be expected to run together,
and every component had to be trimmed against a ceiling that leaves no
room for normal operation (rollouts, syncs, image imports).

The first measurements (`docs/operations/memory-baseline.md`) show what
the old budget leaves:

- the empty K3s cluster alone uses **494–537 MiB** (measured, idle,
  K3s v1.36.5), about a third of the 1.5 GiB core budget;
- a Golden Path workload (`orbit-demo`, size `small`) uses about **4 MiB**
  at idle, but reserves 64 MiB and may grow to 128 MiB.

That leaves about 1 GiB for Argo CD, Traefik, the SOPS operator, the
portal and every application replica in two environments. The observability
stack (Prometheus, Grafana, Loki, Alloy) and Kyverno would then have to fit
in the remaining 1.5 GiB together. Both ceilings are tighter than the
components' expected footprints (see the estimates below), so the old
budget could only be met by disabling capabilities, which is the opposite
of the platform's goal.

## Decision

### Host requirement

- Orbit's **minimum supported host has 16 GB of RAM**. It replaces the
  8 GB laptop of ADR-0001 as the reference host.
- The container runtime must make **at least 6 GiB** available to
  containers. Docker Engine on Linux uses host memory directly; Docker
  Desktop's virtual machine must be configured with at least 6 GiB.
- The rest of the host is left to the operating system, the desktop, an
  IDE and a browser.

### Resource budget

The budget is the steady-state memory of the k3d containers, measured as
in `docs/operations/memory-baseline.md` (sum of `docker stats` for every
k3d container after 5 minutes idle).

| Scope | Budget |
|---|---|
| Core platform | ≤ **2.5 GiB** |
| Observability (metrics and logs) | ≤ **2 GiB** |
| Policy enforcement (Kyverno) | ≤ **0.5 GiB** |
| **Everything enabled** | ≤ **5 GiB** |

The core platform is the K3s node, Argo CD, Traefik with Gateway API, the
SOPS operator, the developer portal and the applications deployed in `dev`
and `prod`.

The planning allocations below justify the ceilings. Only the K3s node and
the `orbit-demo` workload have been measured; every other figure is an
**estimate** for the trimmed configurations in the other records, to be
replaced by a measurement when the component is installed.

| Component | Planning allocation | Basis |
|---|---|---|
| K3s node and k3d load balancer | 640 MiB | Measured 494–537 MiB idle, plus headroom |
| Argo CD (single replicas, no Dex, no notifications) | 768 MiB | Estimate |
| Traefik | 128 MiB | Estimate |
| SOPS operator | 64 MiB | Estimate |
| Developer portal | 128 MiB | Estimate, Go service like `orbit-demo` |
| Applications: `orbit-demo` (1 replica in dev, 2 in prod) | 384 MiB | Memory limit of size `small` (128 MiB) × 3 |
| **Core total** | **2112 MiB** | Leaves about 450 MiB under the 2.5 GiB ceiling |
| Prometheus (short retention), Prometheus Operator, kube-state-metrics, node-exporter | 896 MiB | Estimate |
| Grafana | 192 MiB | Estimate |
| Loki (single binary) | 384 MiB | Estimate |
| Alloy | 256 MiB | Estimate |
| **Observability total** | **1728 MiB** | Under the 2 GiB ceiling |
| Kyverno (admission controller, auxiliary controllers reduced) | 384 MiB | Estimate, under the 0.5 GiB ceiling |

### Capabilities run together

- On the reference host, **every capability runs at the same time by
  default**: the core platform, observability and policy enforcement.
- Observability and policy enforcement stay **individually switchable**,
  as in ADR-0001, so that a smaller host can still run the core platform.
- No component, technology choice or scope decided in the other records
  changes because of this record.

### Efficiency stays an engineering requirement

A larger host is not a larger allowance for waste:

- Every platform component sets **explicit memory requests and limits** in
  its GitOps configuration. Requests are based on measured steady-state
  usage; limits bound spikes.
- The trimmed configurations in the other records stay (for example Argo
  CD without Dex or notifications, Prometheus with short retention).
- Each component is **measured when it is installed** and the result is
  recorded in `docs/operations/memory-baseline.md`, next to its planning
  allocation.
- A component that exceeds its allocation is tuned first. If the overrun is
  justified, the allocation changes within the scope's ceiling and the
  baseline document says why. A ceiling changes only through a new record.

### Records this record changes

- [ADR-0001](0001-local-first-zero-cost-runtime.md): the 8 GB host in its
  context and the 1.5 GiB / 3 GiB resource budget are replaced by this
  record. Everything else in ADR-0001 stands.
- [ADR-0012](0012-native-linux-development-environment.md): the budget
  "targets an 8 GB laptop" is replaced by the 16 GB reference host. The
  rule that measurements are compared with the budget, not with the memory
  free on the development machine, stands.
- [ADR-0009](0009-observability.md): its consequence that running
  observability continuously on an 8 GB machine is not expected no longer
  applies; observability runs by default on the reference host.

## Consequences

- Positive: the whole platform (delivery, routing, secrets, portal,
  observability and policy) can run at the same time, so its capabilities
  can be demonstrated together, including failure scenarios that cross
  them.
- Positive: components get room for normal operation (rollouts with a
  surge replica, Argo CD syncs, Prometheus compaction) instead of running at
  their ceiling.
- Positive: per-capability allocations make an overrun visible as soon as a
  component is installed.
- Negative: Orbit no longer targets 8 GB hosts. The core platform alone may
  still run on one, with observability and policy disabled, but that is not
  tested.
- Negative: most figures are estimates until each component is installed
  and measured; the allocations may move within the ceilings.
- Neutral: some alternatives in other records were rejected partly for
  memory reasons (a third `staging` environment, External Secrets Operator
  with a local secret store, Envoy Gateway, Backstage). Each of those
  decisions also rests on reasons unrelated to memory, so none is reopened
  by this record.

## Alternatives considered

- **Keep the 8 GB target** — keeps Orbit runnable on more machines, but the
  measured K3s footprint leaves too little room for the core platform, and
  observability and policy enforcement could not be expected to run
  together.
- **Target 32 GB** — removes every constraint, but excludes a large share
  of the intended audience and removes the pressure to keep components
  efficient.
- **16 GB without a budget** — simpler, but loses the measurement
  discipline that keeps the platform efficient and makes regressions
  visible.
- **16 GB, with observability and policy off by default** — the most
  economical, but the platform would be demonstrated without two of its
  defining capabilities.
