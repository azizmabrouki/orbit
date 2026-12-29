# ADR-0023: Policy scope and behaviour when Kyverno is unavailable

- **Status:** Accepted
- **Date:** 2026-12-29

## Context

[ADR-0010](0010-policy-enforcement-with-kyverno.md) chose Kyverno and listed
the first policies. It left three points open:

- what happens to admission requests while Kyverno is unavailable (its
  failure policy);
- whether "resource requests and limits" includes a CPU limit. The Golden
  Path chart sets none, to avoid CPU throttling;
- which workloads the policies apply to. Read literally, "allow images only
  from the Orbit registry" would reject every platform component, whose
  images come from their own projects
  ([ADR-0015](0015-upstream-charts-and-images-for-platform-components.md)).

Orbit runs on one node with one replica of Kyverno, so Kyverno will be
unavailable at times: during an upgrade, a restart or a fresh installation.
A webhook that rejects everything at such a moment can stop the platform from
starting again, Kyverno included.

## Decision

### When Kyverno is unavailable

- The policies that only look at the resource itself (image tag and
  registry, resources, probes, security context) are **enforced by the
  Kubernetes API server**. They are written as Kyverno policies, and Kyverno
  generates a native `ValidatingAdmissionPolicy` from each one. They stay in
  force while Kyverno is down.
- The image signature check
  ([ADR-0024](0024-keyless-image-signing.md)) needs Kyverno and the network.
  It **fails closed**: while Kyverno cannot answer, new pods in the namespaces
  it covers are rejected. Running pods are not affected.
- **Platform namespaces are never blocked** by a policy, so the platform,
  Kyverno included, can always start and recover.

### Where the policies apply

- Policies are enforced in **every namespace except a fixed list of platform
  namespaces**, kept in Git. A new namespace is covered without any action.
- In the platform namespaces violations are **reported, not blocked**. The
  namespaces of Kubernetes itself (`kube-system` and similar) are left out.
- In the enforced namespaces, images come only from the Orbit registry, with
  **one named exception**: the `git-sync` sidecar of the Golden Path chart
  ([ADR-0020](0020-deployed-portal-data-sources.md)), which comes from
  `registry.k8s.io` and is also exempt from the probe rule. The exception
  names that image repository; it is not a general rule for sidecars.

### Resources

- A container must set a **CPU request, a memory request and a memory
  limit**. A CPU limit is **not required**, for applications and platform
  components alike.

### Records this record changes

- [ADR-0010](0010-policy-enforcement-with-kyverno.md): "require resource
  requests and limits" and "allow images only from the Orbit registry" are
  replaced by the rules above. Everything else in it stands.

## Consequences

- Positive: stopping Kyverno does not switch the basic rules off.
- Positive: a failure of Kyverno cannot lock the platform out of its own
  recovery.
- Positive: a workload may use idle CPU; the CPU request still guarantees its
  share when the node is busy.
- Negative: while Kyverno is down, or signatures cannot be reached because the
  host is offline, a new application pod may be rejected.
- Negative: platform components are held to the rules by review and reports
  only. Adding a platform namespace to the list weakens enforcement, so it is
  a reviewed change.
- Negative: without CPU limits, a busy container can take all idle CPU of the
  node and make other latencies vary.
- Neutral: policies are limited to what a generated `ValidatingAdmissionPolicy`
  can express.

## Alternatives considered

- **Fail open for everything**: never blocks a deployment, but stopping the
  policy engine is then a way around every rule.
- **Fail closed for everything, platform included**: the strictest, but with
  one replica on one node the cluster can lock itself out, and recovery needs
  someone to delete webhooks by hand.
- **CPU limits everywhere**: more predictable, but containers are throttled
  while the CPU is idle.
- **Copies of all platform images in the Orbit registry**: one source for
  every image, but about 15 images to copy, scan and update by hand.
- **Enforcement only in namespaces with a label**: simpler to introduce, but a
  namespace without the label would silently not be covered.
