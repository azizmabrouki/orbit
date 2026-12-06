# ADR-0018: In-cluster decryption with sops-secrets-operator

- **Status:** Accepted
- **Date:** 2026-12-06

## Context

[ADR-0006](0006-secrets-with-sops-and-age.md) makes SOPS with age Orbit's
secret encryption standard and requires decryption inside the cluster, by
an operator that turns an encrypted custom resource into a Kubernetes
Secret, so that Argo CD only ever handles ciphertext. It names
sops-secrets-operator as the primary candidate, to be validated during the
GitOps phase, and keeps the KSOPS plugin as a fallback that would need its
own record. This is open question 1.

Two operators decrypt SOPS files inside the cluster:

- **sops-secrets-operator** (`isindir/sops-secrets-operator`): a
  `SopsSecret` resource (`isindir.github.com/v1alpha3`) holds one or more
  encrypted Secret templates; the operator decrypts it and creates the
  Secrets in the same namespace, owned by the `SopsSecret`. The age key is
  a Secret mounted into the operator. It publishes its own Helm chart and
  image, and released regularly through 2026 (app 0.22.5, chart 0.30.2,
  2026-11-22). Most of its development is done by one maintainer.
- **sops-operator** of Project Capsule (formerly `peak-scale/sops-operator`):
  cluster-scoped `SopsProvider` resources select, by label, which key
  Secrets decrypt which `SopsSecret` resources. It is designed for
  multi-tenant clusters where tenants bring their own keys. Its API is
  `v1alpha1`.

Orbit is a single-tenant platform with one age key
([ADR-0006](0006-secrets-with-sops-and-age.md)).

## Decision

- Orbit decrypts secrets with **sops-secrets-operator**, installed through
  GitOps from its upstream chart at an exact version
  ([ADR-0015](0015-upstream-charts-and-images-for-platform-components.md)),
  with its own image.
- It runs as a **single cluster-wide replica** in its own namespace and
  reconciles `SopsSecret` resources in every namespace.
- Encrypted secrets are committed as `SopsSecret` resources. Argo CD
  applies only the encrypted resource; the Secrets the operator creates
  are not in Git.
- The age private key reaches the operator as a Kubernetes Secret that the
  **bootstrap script creates** from a key file on the host, before Argo CD
  installs the operator. The bootstrap script never creates a key: it
  stops if the key file is missing, or if the key does not match the
  public recipient in `.sops.yaml`.
- Argo CD reports a `SopsSecret` as healthy only when the operator reports
  it as decrypted, so a key that cannot decrypt shows as a degraded
  Application.
- Open question 1 is resolved. The KSOPS fallback of ADR-0006 is not used.

## Consequences

- Positive: Argo CD's cache, diffs and UI only ever contain ciphertext, as
  ADR-0006 requires.
- Positive: a single, simple resource type; no tenant or key-selection
  model to configure.
- Positive: the encrypted files are standard SOPS documents. Replacing the
  operator later changes the resource that wraps them, not the encryption
  or the key.
- Negative: one more platform component and CRD, within the SOPS
  operator's 64 MiB allocation in
  [ADR-0013](0013-16-gb-host-baseline-and-resource-budget.md), to be
  measured on install.
- Negative: the project depends mostly on one maintainer. If it stops
  being maintained, Orbit moves to another in-cluster operator through a
  new record; the encrypted values and the age key are kept.
- Negative: the host that runs the bootstrap must hold the age key file
  and the `age` tools; losing the key still means re-encrypting every
  secret (ADR-0006).

## Alternatives considered

- **Project Capsule sops-operator** — maintained and Apache-2.0, but its
  provider model solves multi-tenant key distribution, which single-tenant
  Orbit does not need, and its API is less mature (`v1alpha1`).
- **KSOPS in the Argo CD repo server** — kept by ADR-0006 as a fallback
  only; it decrypts during manifest generation, so plaintext would enter
  Argo CD's cache. Not needed, since the primary candidate fits.
