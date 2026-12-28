# ADR-0019: Application secrets in the developer contract

- **Status:** Accepted
- **Date:** 2026-12-28

## Context

[ADR-0006](0006-secrets-with-sops-and-age.md) makes SOPS with age the secret
encryption standard, and [ADR-0018](0018-sops-secrets-operator.md) decrypts
`SopsSecret` resources inside the cluster with sops-secrets-operator. Both
are in place for platform secrets only. Applications on the Golden Path
have no way to receive a secret: the developer contract
([ADR-0002](0002-developer-contract.md)) has only plain environment
variables (`env`), which the chart documents as not for secrets.

The contract must let an application declare the secrets it needs, keep
every secret value encrypted in Git, and leave the rest of the delivery
model unchanged: one Argo CD Application per application and environment
([ADR-0003](0003-gitops-delivery-with-argo-cd.md)), and CI editing the dev
image tag in `env/dev.yaml` through a pull request
([ADR-0014](0014-dev-tag-updates-through-auto-merged-pull-requests.md)).

## Decision

- An application's secrets for one environment are a single **`SopsSecret`
  file**, `gitops/apps/<app>/secrets/<env>.enc.yaml`, encrypted with the
  platform's age recipient by the existing `.sops.yaml` rule. Anyone with
  the repository can encrypt (the recipient is public); only the cluster
  can decrypt.
- The file produces **one Kubernetes Secret named `<app>-secrets`** in the
  environment's namespace (`<app>-<env>`). The file sets no namespace; the
  Application's destination provides it.
- **The same Argo CD Application applies it**, as a second source next to
  the Golden Path chart. The secret is created, updated and deleted with
  the environment it belongs to, and Argo CD's health check for
  `SopsSecret` makes a decryption failure visible on that Application.
- **`orbit.yaml` declares only the names** of the secret keys, under
  `secrets`, in the same `UPPER_SNAKE_CASE` as `env`. The chart exposes
  each declared key as an environment variable read from `<app>-secrets`.
  The schema validates the names; it never sees a value.
- **CI checks the pairing**: every key an application declares exists in
  the secret file of each environment it has an env file for, every secret
  file is encrypted for the platform recipient and holds only a
  `SopsSecret` named `<app>-secrets`, and no plaintext value or comment is
  committed.
- **Rotation** is a pull request that changes the encrypted value and bumps
  `secrets.revision` in the environment's env file. The chart writes that
  revision as a pod annotation, so the Deployment rolls out and the new
  value is read; without the bump, running pods keep the old value.

## Consequences

- Positive: secret values never appear in Git, in Argo CD's manifests or
  in CI logs; the platform and applications use one mechanism.
- Positive: CI's dev-tag edits never touch an encrypted file, so they
  cannot break SOPS metadata.
- Positive: the developer declares what the application needs in
  `orbit.yaml`; a missing key fails in CI, not at pod start.
- Negative: an application with secrets has two files per environment to
  keep in step; CI enforces it.
- Negative: rotation needs a revision bump to restart pods; a forgotten
  bump leaves the old value running until the next rollout.
- Negative: anyone who can merge to `main` can change a secret's value;
  repository protection ([ADR-0014](0014-dev-tag-updates-through-auto-merged-pull-requests.md))
  is the control.

## Alternatives considered

- **Encrypted block inside `env/<env>.yaml`**, rendered into a `SopsSecret`
  by the chart: one file per environment, but every env file becomes a SOPS
  file, and CI's tag edits would have to preserve its metadata
  (`mac_only_encrypted`). Rejected for coupling routine deploys to
  encryption.
- **External secret store** (External Secrets Operator with Vault or a
  cloud store): realistic in production, but adds components, memory and
  an external dependency, against
  [ADR-0001](0001-local-first-zero-cost-runtime.md).
- **Secrets mounted as files** instead of environment variables: files
  update in running pods without a restart, but the Golden Path workloads
  read configuration from the environment; can be added later as an
  option without changing this decision.
