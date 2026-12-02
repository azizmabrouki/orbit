# ADR-0014: Dev image tag updates through auto-merged pull requests

- **Status:** Accepted
- **Date:** 2026-12-02

## Context

[ADR-0004](0004-environments-and-promotion.md) has CI push the new image
tag to `gitops/apps/<app>/env/dev.yaml` directly on `main`. That requires
CI to bypass any protection on `main`, which conflicts with protecting the
branch that Argo CD deploys from: a direct push skips every check, and the
credential that can do it can change anything on `main`.

A pull request created with the workflow's built-in `GITHUB_TOKEN` does not
start other workflows (GitHub prevents recursive runs). Its required checks
would never report, so it could never be merged automatically.

## Decision

- `main` is **protected** by a repository ruleset: changes arrive only
  through pull requests, the required status checks must pass, force pushes
  and deletion are blocked. No approval count is required (the repository
  has a single maintainer; merging is the approval). There is no bypass
  list.
- The dev image tag update is a **pull request opened by CI** after the
  image is built, scanned and pushed. It changes only `image.tag` in
  `gitops/apps/<app>/env/dev.yaml`.
- CI enables **auto-merge** on that pull request. It merges when the
  required checks pass, and Argo CD then deploys it to `dev`.
- Auto-merge is used **only** for CI's dev tag pull requests. Code
  changes and production promotions
  ([ADR-0004](0004-environments-and-promotion.md)) are merged by a person.
- One pull request branch per application (`ci/dev-tag/<app>`), updated in
  place, so a newer build replaces an unmerged older one instead of
  competing with it.
- CI opens the pull request as a **GitHub App** owned by the maintainer,
  not with `GITHUB_TOKEN`, so that the pull request's checks run:
  - installed on the Orbit repository only;
  - permissions: contents and pull requests read and write (plus the
    mandatory metadata read); no webhook;
  - each workflow run creates a short-lived installation token from the
    app's ID and private key, stored as GitHub Actions secrets, with a
    SHA-pinned action ([ADR-0008](0008-ci-and-supply-chain-security.md));
  - only the job that opens the dev tag pull request receives the token.

## Consequences

- Positive: nothing reaches `main`, including CI's own changes, without
  passing the same checks; there is no credential that can push to `main`
  directly.
- Positive: every dev deployment has a pull request in the history, with
  its checks, which the portal can link to
  ([ADR-0007](0007-developer-portal.md)).
- Positive: no long-lived token tied to a person; installation tokens
  expire after an hour, and the app's pull requests are attributed to the
  app.
- Negative: a dev deployment waits for the pull request's checks, which
  adds their run time to the delivery time.
- Negative: the app's private key is a long-lived secret with write access
  to the repository's contents and pull requests. It is stored only as an
  Actions secret and rotated by generating a new key in the app settings.
- Negative: the maintainer can no longer push to `main` either; every
  change, including documentation, goes through a pull request.

## Alternatives considered

- **Direct push with a ruleset bypass for CI** — fastest, and what
  ADR-0004 assumed, but the bypassing credential skips every check and can
  change anything on `main`.
- **No protection on `main`** — simplest, but nothing stops an unchecked
  change from being deployed.
- **Argo CD Image Updater** — already rejected in ADR-0004: an extra
  component that hides the promotion logic.
- **Fine-grained personal access token** for the pull request — simpler
  to set up, but long-lived, tied to the maintainer's account, and the
  pull requests appear as written by the maintainer.
- **`GITHUB_TOKEN`** — needs no setup, but pull requests it opens do not
  start workflows, so the required checks never run and auto-merge never
  happens.
