# ADR-0024: Keyless image signing in CI

- **Status:** Accepted
- **Date:** 2026-12-29

## Context

[ADR-0008](0008-ci-and-supply-chain-security.md) deferred signing images with
cosign until something verifies the signatures, and
[ADR-0010](0010-policy-enforcement-with-kyverno.md) plans that verification at
admission. Until then the cluster runs any image found in the registry under an
accepted name.

A signature is worth as much as the protection of the identity that signs.
cosign can sign with a key pair, or without a stored key: the CI job proves
its identity to Sigstore with a short-lived OpenID Connect token from GitHub
and receives a certificate that is valid for a few minutes.

The images, the repository and its workflow runs are already public.

## Decision

- Images are signed with **cosign in keyless mode**, by digest, in the
  `publish` job of the reusable image workflow, right after the push. Only
  images published from `main` are signed.
- The `publish` job gets the permission **`id-token: write`**. The workflows
  that call the image workflow must allow it too; no other job uses it.
- Signatures are recorded in Sigstore's **public transparency log**.
- cosign is installed as a **pinned release binary checked against its
  checksum**, like Trivy, not through a third-party action.
- At admission, Kyverno accepts an image from the Orbit registry only with a
  signature whose certificate names **Orbit's image workflow on `main`** and
  GitHub's token issuer. A signature from another repository, workflow or
  branch is not enough.
- Verification starts in **Audit** and moves to **Enforce** once every
  environment runs signed images. Its scope and failure behaviour are set in
  [ADR-0023](0023-policy-scope-and-failure-behaviour.md).

## Consequences

- Positive: there is no signing key to store, protect, rotate or lose.
- Positive: an image pushed with a stolen registry credential does not run in
  the enforced namespaces, because it lacks the workflow's signature.
- Positive: the signature ties an image to the workflow and commit that built
  it.
- Negative: each signature leaves a permanent public entry with the
  repository, the workflow and the commit.
- Negative: signing depends on Sigstore's public services. While they are
  down, no new image can be released.
- Negative: anyone who can change the image workflow on `main` can sign. The
  protection of `main`
  ([ADR-0014](0014-dev-tag-updates-through-auto-merged-pull-requests.md)) is
  part of this trust.
- Neutral: images published before signing are not signed. They are replaced
  by new builds, not signed afterwards.

## Alternatives considered

- **A cosign key pair**: no public log entry and no dependency on Sigstore's
  certificate service, but one more long-lived secret in CI. Whoever copies it
  can sign anything until it is replaced everywhere.
- **GitHub artifact attestations**: also keyless, but made for provenance and
  verified most easily with GitHub's own tools; cosign signatures are what
  ADR-0008 and ADR-0010 planned for.
- **No signatures, digests only**: a digest shows that an image has not
  changed, not who built it.
