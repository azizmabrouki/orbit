# ADR-0021: Portal write access to GitHub

- **Status:** Accepted
- **Date:** 2026-12-28

## Context

In its self-service phase the portal opens pull requests: one that adds an
application's manifest, one that promotes a release
([ADR-0007](0007-developer-portal.md)). It therefore needs a GitHub
credential. ADR-0007 fixes its scope, the Orbit repository alone, and its
delivery, an encrypted secret; open question 3 left its kind open.

Until now the portal has held no credential and changed nothing
([ADR-0020](0020-deployed-portal-data-sources.md)). Two properties of the
current setup matter once it can write:

- The portal has no sign-in: ADR-0007 starts with single-user local use.
- The k3d load balancer publishes port 80 on every network interface of the
  host. Any device on the same network can reach the Gateway, and so the
  portal, by sending the right `Host` header.

Together they would let anyone on the same network open pull requests
through the portal.

## Decision

**Credential: a GitHub App used only by the portal.**

- The maintainer owns the app. It is installed on the Orbit repository only,
  with contents and pull requests read and write (plus the mandatory
  metadata read), no webhook, and no workflows permission, so it cannot
  change `.github/workflows/`.
- It is separate from the CI app
  ([ADR-0014](0014-dev-tag-updates-through-auto-merged-pull-requests.md)).
  Each app's key exists in one place, and either can be suspended without
  stopping the other.
- The private key is an application secret of the portal
  ([ADR-0019](0019-application-secrets.md)). The app's client ID is not
  secret and is plain configuration.
- The Go backend signs a short-lived JWT with the key and exchanges it for
  an installation token, which expires after an hour. It requests the token
  for the Orbit repository and the two permissions above only. Neither the
  key nor a token is logged, returned by the API or sent to the browser.
- Without the credential the portal runs read-only, as before.

**What the portal may do with it.**

- The portal only creates branches and opens pull requests. It never merges,
  never enables auto-merge and never writes to `main`. A person merges, as
  ADR-0004 and ADR-0014 require.

**Who can reach it.**

- The cluster publishes port 80 on the host's loopback address only
  (`127.0.0.1`). This is in place before the credential is added to the
  cluster.
- Requests that change state are rejected when they come from another
  origin, so a page open in the user's browser cannot act through the
  portal.
- Exposing the portal beyond the host requires sign-in first (GitHub OAuth,
  deferred in ADR-0007).

## Consequences

- Positive: tokens are short-lived and scoped to one repository, and the
  portal's pull requests are attributed to the app, not to a person.
- Positive: the pull requests start the required checks, which requests
  opened with `GITHUB_TOKEN` would not.
- Positive: no application in the cluster is reachable from the network any
  more, not only the portal.
- Negative: the private key is a long-lived secret held in the cluster. The
  `main` ruleset requires passing checks but no approval, so whoever obtains
  the key could merge a pull request that passes them. Not merging is a rule
  of the portal's code, not a limit of the credential. On any suspicion the
  app is suspended and the key replaced.
- Negative: a second GitHub App to create, document and rotate.
- Negative: changing the published address recreates the k3d cluster. The
  cluster is rebuilt from Git and the age key.
- Negative: applications can no longer be shown from another device on the
  network.
- Neutral: workloads inside the cluster can still reach the portal through
  the Gateway. They run only code merged to the Orbit repository.

## Alternatives considered

- **Fine-grained personal access token** — quicker to set up, but
  long-lived, tied to the maintainer's account, and its pull requests appear
  as written by the maintainer.
- **Reusing the CI app** — one app fewer, but its key would leave GitHub
  Actions for the cluster, and suspending it for one use would stop the
  other.
- **No credential, links to GitHub's prefilled "new file" page** — nothing
  to protect, but an existing file cannot be prefilled, so promotion would
  stay manual, and it does not deliver what ADR-0007 decided.
- **Sign-in now instead of the loopback address** — needed once the portal
  is shared, but it adds sessions and an OAuth application for a single
  local user.
