# ADR-0016: Memory cap on the k3d node

- **Status:** Accepted
- **Date:** 2026-12-04

## Context

Orbit's cluster is a single k3d node: one Docker container runs K3s and
every pod ([ADR-0001](0001-local-first-zero-cost-runtime.md)). Without a
memory limit on that container, a runaway workload or a platform component
that grows past its allocation takes memory from the host. The host then
swaps, and the desktop, the IDE and the cluster all slow down together,
with no clear signal of which workload caused it.

[ADR-0013](0013-16-gb-host-baseline-and-resource-budget.md) sets the
budget for everything enabled at 5 GiB, and requires the container runtime
to make at least 6 GiB available to containers. The first measurements
with Argo CD installed (`docs/operations/memory-baseline.md`, 2026-12-04)
show:

- the k3d containers use **1155 MiB** at idle with Argo CD managing
  itself;
- the server container peaked at **1255 MiB** during bootstrap, about
  110 MiB above its idle usage.

k3d can limit the memory of its node containers
(`options.runtime.serversMemory` in the cluster configuration). It sets a
Docker memory limit and mounts a `/proc/meminfo` that reports the limit,
so the kubelet sees the cap as the node's memory capacity. The kubelet
then evicts pods under memory pressure, and the scheduler stops placing
pods that do not fit, before the host is affected.

## Decision

- The k3d **server node is capped at 6 GiB** of memory, set in
  `infrastructure/k3d/orbit.yaml` (`options.runtime.serversMemory`).
- The value is the everything-enabled budget of ADR-0013 (5 GiB) plus
  **1 GiB of headroom** for spikes such as syncs, rollouts with a surge
  replica, image imports and Prometheus compaction. It equals the
  minimum that ADR-0013 requires the container runtime to provide.
- The k3d load balancer container is not capped (about 11 MiB measured).
- The cap does not change with the milestones. A component that needs
  more memory is tuned within its scope's ceiling (ADR-0013). The cap
  changes only through a new record, together with the ceilings it is
  derived from.

## Consequences

- Neutral: the cap is a ceiling, not a reservation. The cluster uses only
  what its processes use (about 1.1 GiB with Argo CD), and the rest stays
  available to the host's other applications.
- Positive: a workload that exceeds its share hits the node's limit:
  the kubelet evicts pods, or the kernel kills the container that runs
  out of memory. The host and the other applications on it are not
  affected.
- Positive: the node's reported capacity matches the budget, so
  `kubectl describe node` and the scheduler show how much of the budget
  is requested.
- Positive: memory problems become visible as evictions and
  out-of-memory kills in the cluster, which are part of the failure
  scenarios Orbit demonstrates.
- Negative: if the platform grows past 6 GiB, pods are evicted or not
  scheduled, even on a host with free memory. That is intended: it
  signals that the budget is exceeded.
- Negative: the cap is set when the cluster is created. Changing it
  means recreating the cluster with `cluster-delete.sh` and
  `bootstrap.sh`.
- Neutral: on a host with less than 6 GiB available to containers, the
  cap protects nothing; ADR-0013 already makes 6 GiB the minimum.

## Alternatives considered

- **No cap**: nothing to configure and nothing evicted, but a runaway
  workload degrades the whole host, which is what the measurements already
  show under memory pressure.
- **Cap at the core ceiling plus headroom (about 3 GiB), raised as
  components arrive**: tighter feedback during the early milestones, but
  the cap would change at every milestone, and each change recreates the
  cluster.
- **Cap at a larger value (8 GiB or more)**: fewer evictions, but on a
  16 GB host it leaves too little for the operating system, the desktop,
  an IDE and a browser, which ADR-0013 keeps outside the cluster.
