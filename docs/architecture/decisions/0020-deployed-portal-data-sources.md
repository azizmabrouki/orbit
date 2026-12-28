# ADR-0020: Data sources of the deployed portal

- **Status:** Accepted
- **Date:** 2026-12-28

## Context

[ADR-0007](0007-developer-portal.md) reads the portal's application catalog
from the manifests in Git and its live status from the Argo CD API, with
every credential delivered as a SOPS-encrypted secret. The first, local-only
version of the portal reads a local checkout of the repository and shows no
live status. Deploying the portal as an Orbit application raises two
questions that ADR-0007 leaves open:

1. How the portal, running in the cluster, obtains the manifests
   (open question 11): through the GitHub contents API, a git-sync sidecar,
   files built into the image, or data derived from Argo CD.
2. How it reads each application's sync and health status without holding a
   long-lived credential.

The Orbit repository is public, the cluster runs on a 16 GB host
([ADR-0013](0013-16-gb-host-baseline-and-resource-budget.md)), and the Golden Path chart today
runs one container per pod and disables the service account token
(`automountServiceAccountToken: false`).

## Decision

**Manifests: a git-sync sidecar.**

- The portal's pod runs the upstream `git-sync` image (Kubernetes SIGs,
  `registry.k8s.io/git-sync/git-sync`, pinned by version, per
  [ADR-0015](0015-upstream-charts-and-images-for-platform-components.md))
  as a second container. It clones the Orbit repository over HTTPS, at the
  platform's revision, into a shared `emptyDir` volume, and pulls about
  once a minute.
- The portal reads that directory exactly as it reads a local checkout
  today (`ORBIT_REPO_DIR`), so the catalog code does not change. The portal
  container mounts the volume read-only.
- No credential is used: the repository is public. The repository URL and
  revision come from the platform (the ApplicationSet's parameters), never
  from `orbit.yaml`, so an application cannot point the sidecar at another
  repository.
- The Golden Path chart offers this as one opt-in value in `orbit.yaml`;
  an application that does not set it renders exactly as before.

**Live status: the Kubernetes API, read-only.**

- The portal reads Argo CD `Application` resources
  (`applications.argoproj.io`) through the Kubernetes API, not through the
  Argo CD API: their status carries the sync and health state.
- Its service account gets a projected, short-lived token. The Golden Path
  chart offers this as an opt-in value in `orbit.yaml`; it mounts the token
  but grants nothing.
- The grant lives in platform configuration, not in the application's
  files: a `Role` in the `argocd` namespace allowing only `get`, `list` and
  `watch` on `applications.argoproj.io`, and a `RoleBinding` naming the
  portal's service account in each of its namespaces. An application's own
  Argo CD Application can never create it, so a grant is always a reviewed
  platform change.
- No Argo CD account or token exists for the portal. This replaces the
  "live status comes from the Argo CD API" line of ADR-0007; ADR-0007's
  other decisions stand. The GitHub credential for the self-service phase
  remains open question 3.

## Consequences

- Positive: no secret to create, store or rotate for the read-only portal;
  the Kubernetes token is short-lived and scoped to one read-only `Role`.
- Positive: the catalog is at most about a minute behind Git, ahead of Argo
  CD's own polling interval, and the portal's code path stays the same
  locally and in the cluster.
- Positive: the grant is explicit and reviewable in one platform file.
- Negative: the portal pod runs two containers; the sidecar costs some
  memory and the chart gains two opt-in values, which the developer
  contract documents.
- Negative: the sidecar depends on GitHub being reachable; when it is not,
  the portal serves the last successful clone.
- Negative: reading Kubernetes resources ties the status view to Argo CD's
  `Application` schema rather than its documented API; the portal reads
  only `status.sync.status`, `status.health.status` and the revision.
- Neutral: if the repository ever becomes private, the sidecar needs a
  read-only credential, delivered as an application secret
  ([ADR-0019](0019-application-secrets.md)).

## Alternatives considered

- **GitHub contents API** — no extra container, but unauthenticated calls
  are limited to 60 an hour, so it needs a token, and the portal would need
  new code to walk the repository.
- **Manifests built into the image** — the simplest, but the catalog is
  stale until the next portal build, which a change to another
  application's manifests never triggers.
- **Data derived from Argo CD** — the generated Applications do not carry
  the `orbit.yaml` fields the catalog shows, such as the team, and it
  still needs Argo CD access.
- **Argo CD API with a local account token** — the approach ADR-0007
  named. It needs a long-lived token delivered as a secret and rotated by
  hand, for data the Kubernetes API already exposes read-only.
