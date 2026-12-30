# CI

Orbit's checks run in GitHub Actions
([ADR-0008](../architecture/decisions/0008-ci-and-supply-chain-security.md)),
defined in [`.github/workflows/ci.yaml`](../../.github/workflows/ci.yaml).
This workflow only checks the repository: it builds no images and uses no
secrets. Images are built by a separate pipeline, described in
[Image pipeline](#image-pipeline).

## When it runs

- On every pull request targeting `main`.
- On every push to `main`, which after merging means every merged pull
  request.

The workflow has no path filters, so it runs on every pull request,
including documentation-only ones and the dev tag pull requests CI opens
itself ([ADR-0014](../architecture/decisions/0014-dev-tag-updates-through-auto-merged-pull-requests.md)).

A new push to a pull request cancels the run still in progress for the
older commit. Runs on `main` are never cancelled.

## What runs

| Job | Checks |
|---|---|
| `go` | In `apps/orbit-demo` and `apps/orbit-portal`: `gofmt -l .` lists no file, `go vet ./...`, `go test -race ./...` |
| `chart` | `helm unittest --strict helm/orbit-app`, then `infrastructure/scripts/validate-apps.sh`, then `infrastructure/scripts/validate-platform.sh` |
| `portal` | In `apps/orbit-portal/web`: `npm ci --ignore-scripts`, `npm test`, `npm run build` (type-check, then build) |
| `shell` | `shellcheck` on every `infrastructure/scripts/*.sh` |
| `secrets` | `infrastructure/scripts/validate-secrets.sh` |
| `policy` | `infrastructure/scripts/validate-policies.sh` |
| `required` | Passes only if `go`, `portal`, `chart`, `shell`, `secrets` and `policy` all succeeded |

Every job runs on `ubuntu-26.04`, has a 10-minute timeout and a read-only
token (`contents: read`; the workflow default is no permissions at all).
Checkout does not keep the token in the repository's Git configuration.
Every `run:` step stops at its first failing command.

### Application validation

`validate-apps.sh` renders every application the way Argo CD does
([Applications](applications.md)): for each `gitops/apps/<app>/env/<env>.yaml`,
`helm lint --strict` and `helm template` of `helm/orbit-app` with
`orbit.yaml` and the environment file, `environment=<env>`, and
`baseDomain` read from `gitops/platform/values.yaml`. The chart's schema
checks both files, so a manifest that breaks the contract fails CI before
Argo CD sees it. For an application with secrets, it also checks that
`secrets/<env>.enc.yaml` exists and holds, under `stringData` or `data`,
every key the rendered Deployment reads from `<app>-secrets`
([Application secrets](secrets.md#application-secrets)).

It then makes two checks that catch what a new application can miss
([Adding an application](#adding-an-application)):

- **Its tests run.** Every `apps/<app>/` with a `go.mod` is in the matrix
  of the `go` job in `ci.yaml`. Code in another language is not checked.
- **Its image and its manifest match.** For every workflow that calls
  `image.yaml` with `app: <app>`, `image.repository` is the repository that
  workflow publishes to, `ghcr.io/<owner>/<app>`: in
  `gitops/apps/<app>/orbit.yaml`, and in every environment as rendered,
  because `env/<env>.yaml` can override it. The owner comes from `repoURL`
  in `gitops/platform/values.yaml`. An application that has no manifests yet
  passes, and one without an image workflow, such as `hello-orbit`, may use
  any image that the [policies](#policy-validation) accept.

Both read the workflows as text, in the form they have today: the matrix is
one line, `app: [<app>, <app>]`, without an `exclude`, and `app:` is a plain
name under the `with:` of the job that calls `image.yaml`. Anything else
fails, rather than pass unchecked.

It prints one `[ok]` or `[FAIL]` line per check, keeps going after a
failure, and exits non-zero listing every failure. Set `ORBIT_APPS_DIR` to
validate a copy of `gitops/apps/` instead; the code in `apps/` and the
workflows are still the repository's.

### Platform validation

`validate-platform.sh` checks the platform that Argo CD deploys
([Bootstrap](bootstrap.md)):

- `helm lint --strict` and `helm template` of the platform chart
  (`gitops/platform/`), once with the default revision (`main`) and once
  with another revision. Every rendered document must be an
  `argoproj.io/v1alpha1` `Application`, `ApplicationSet` or `AppProject`.
- Every Git source from the Orbit repository (the `repoURL` in
  `gitops/platform/values.yaml`) must use the rendered revision. A
  component whose `application.yaml` hard-codes `targetRevision: main` on
  such a source therefore fails the second render. For an ApplicationSet,
  this covers its Git generator's `revision` and its template's source.
- Every ApplicationSet must still contain Go-template expressions after
  rendering, and its template's name must be one. This proves that its
  `{{ ... }}` expressions are escaped from Helm's `tpl`; an unescaped one
  usually fails `helm template` outright.
- Every ApplicationSet carries the annotation
  `argocd.argoproj.io/sync-options` with `Prune=false`, so that `root`
  never deletes it, and every application's workload with it, because of
  a change in Git ([Applications](applications.md#deleting-the-applicationset)).
- Every Argo CD project carries `Prune=false` too, and a negative sync wave.
  Every Application is in the project meant for it, and each project allows
  the repositories, namespaces and kinds its Applications need, and no
  others ([Projects](bootstrap.md#projects)).
- Every Git source from another repository (for example the Gateway API
  CRDs) must be pinned to an exact release tag (`vX.Y.Z` or `X.Y.Z`) or a
  full 40-character commit. A branch, or a shortened commit, fails.
- With `observability.enabled=false`, exactly the observability Applications
  are gone and all others remain
  ([Observability](../operations/observability.md#switch-it-off)). The script
  lists them in `OBSERVABILITY_APPS`. The same for `policy.enabled=false` and
  `POLICY_APPS` ([Policies](../operations/policies.md#switch-it-off)).
- The namespaces that policies leave out are those of the Argo CD project
  `platform`, without Kubernetes' own
  ([Policies](../operations/policies.md#where-they-apply)).
- Nothing in `gitops/` or `helm/` sets `SkipDryRunOnMissingResource=true`, which
  can make a new cluster wait in vain
  ([The order on a new cluster](bootstrap.md#the-order-on-a-new-cluster)).
- Every component directory under `gitops/platform/` has an
  `application.yaml` or an `applicationset.yaml`.
- For every upstream chart source: the version is an exact `x.y.z`
  ([ADR-0015](../architecture/decisions/0015-upstream-charts-and-images-for-platform-components.md)),
  and `helm template` of that chart, at that version, with the component's
  Orbit values files (`$values/...`) succeeds, so a broken values file
  fails CI. The chart may come from an HTTP repository or, for a `repoURL`
  without a scheme, from an OCI registry.
- Every Grafana dashboard, through `validate-dashboards.sh`: valid JSON, a `uid`
  that no other dashboard has, one of the provisioned data sources in every panel,
  query and variable, and a line in the component's `kustomization.yaml`.
- `gitops/bootstrap/root.yaml` still has the `targetRevision: main` and
  `revision: main` lines that `bootstrap.sh` substitutes.

It prints one `[ok]` or `[FAIL]` line per check, keeps going after a
failure, and exits non-zero listing every failure. It needs network access
to the upstream chart repositories and registries (for Argo CD,
`https://argoproj.github.io/argo-helm`). Orbit's own Kustomize directories
are built with `kubectl kustomize`, which needs no cluster; GitHub's runner has
`kubectl` already.

### Policy validation

`validate-policies.sh` checks [Orbit's policies](../operations/policies.md) with the
Kyverno CLI, without a cluster. It takes the enforcing ones as Kustomize builds them, which
is what Argo CD applies:

- Every rule has an enforcing variant, from which Kyverno generates a native policy.
- **The examples** in
  [`gitops/platform/kyverno/examples/`](../../gitops/platform/kyverno/examples/examples.txt):
  each rule refuses exactly those that are meant to break it. So a rule that stops working
  fails, and so does one without a bad example.
- **The namespaces**: a bad pod is refused in `default` and in every application's
  namespace, and not in the platform's or Kubernetes' own.
- **Every application and environment**, rendered by `validate-apps.sh`: no rule refuses
  its workloads. A failure names the application, the environment, the rule, the container
  and what to change.
- **The policy about [image signatures](../operations/policies.md#image-signatures)** is
  exactly the one written in the script, so every change is made in both. No signature is
  verified here, so the job does not depend on Sigstore, and an unsigned image passes it.
- **The rule about digests**, `orbit-image-digest`, is a native policy that refuses and
  fails closed. It has examples of its own and the same namespaces, and looks at new pods
  only: a Deployment keeps its tag.

The platform's components are not checked here: they are
[reported on the cluster](../operations/policies.md#known-violations). The CLI cannot show
an update of an object that exists, so what the policies do then was tested on a cluster.
The CLI's version is the one of Kyverno on the cluster: change `KYVERNO_VERSION` in
`ci.yaml` together with the chart.

### Secrets validation

`validate-secrets.sh` checks that no secret reaches Git unencrypted
([Secrets](secrets.md)). It reads the files as text with shell and awk:
it needs no key and no `sops` binary, so CI installs nothing for it.

- `.sops.yaml` has exactly one `age:` line, listing `age1...` public keys.
- Every `*.enc.yaml` file in the repository has a top-level `sops` block
  with a `mac` (`ENC[AES256_GCM,...]`) and age recipients equal to those
  in `.sops.yaml`, and a `secretTemplates` key.
- Every value under `secretTemplates` in a `*.enc.yaml` file is
  `ENC[...]`, and so is every comment there (sops encrypts the whole list,
  comments included). A trailing comment after a key or an `ENC[...]`
  value there is plaintext and fails: sops never writes one.
- Every application secret file, `gitops/apps/<app>/secrets/<env>.enc.yaml`,
  is a `SopsSecret` named `<app>-secrets` without a namespace, with one
  `secretTemplates` item, for an environment that has `env/<env>.yaml`;
  and `secrets/` holds only `*.enc.yaml` files. The item's name is
  encrypted, so CI cannot check it
  ([Application secrets](secrets.md#what-ci-checks)).
- Under `gitops/`, no file holds `kind: Secret`, and every file that holds
  `kind: SopsSecret` is named `*.enc.yaml` (otherwise `.sops.yaml` would
  not encrypt it).

A failure names the file, the line and the key, never the value, which may
be a plaintext secret. Like the other validators, it prints one `[ok]` or
`[FAIL]` line per check, keeps going after a failure, and exits non-zero
listing every failure. Set `ORBIT_REPO_DIR` to validate a copy of the
repository instead, for example to try a change.

## The `required` check

`required` is the only check the `main` ruleset requires
([ADR-0014](../architecture/decisions/0014-dev-tag-updates-through-auto-merged-pull-requests.md)).
Adding a job to CI therefore needs no ruleset change: add it to the
`needs:` list of `required`.

`required` runs with `if: always()` and fails unless every job it needs
reports `success`. A failed, cancelled or skipped job makes it fail. This
matters because GitHub treats a *skipped* required check as passing: a gate
that was skipped whenever a job failed would let a broken change merge.

The ruleset must name the check exactly `required`. A ruleset that names a
check no workflow reports leaves every pull request waiting on "Expected"
forever.

## Running the checks locally

The same commands, from the repository root (prerequisites in
[Local setup](local-setup.md)):

```sh
# go
(cd apps/orbit-demo && test -z "$(gofmt -l .)" && go vet ./... && go test -race ./...)
(cd apps/orbit-portal && test -z "$(gofmt -l .)" && go vet ./... && go test -race ./...)

# portal
(cd apps/orbit-portal/web && npm ci --ignore-scripts && npm test && npm run build)

# chart
helm unittest --strict helm/orbit-app
infrastructure/scripts/validate-apps.sh
infrastructure/scripts/validate-platform.sh

# policy (needs the Kyverno CLI)
infrastructure/scripts/validate-policies.sh

# shell
shellcheck infrastructure/scripts/*.sh

# secrets
infrastructure/scripts/validate-secrets.sh
```

If Helm is installed as a snap, pipe its output through `| cat` when the
terminal shows nothing.

To lint the workflow itself, run actionlint from its container image, pinned
by digest:

```sh
docker run --rm -v "$PWD:/repo" -w /repo \
  rhysd/actionlint@sha256:b1934ee5f1c509618f2508e6eb47ee0d3520686341fec936f3b79331f9315667 \
  -ignore 'label "ubuntu-26\.04" is unknown'
```

actionlint 1.7.12 predates the `ubuntu-26.04` runner label and reports it as
unknown; the `-ignore` pattern silences only that message.

## Pinned tools

| Tool | Version | How it is pinned |
|---|---|---|
| `actions/checkout` | v7.0.1 | Full commit SHA in `uses:`, version in a trailing comment |
| `actions/setup-go` | v7.1.0 | Same; also caches Go modules, keyed on each application's `go.sum` |
| `actions/setup-node` | v7.2.0 | Same; also caches npm packages, keyed on `apps/orbit-portal/web/package-lock.json` |
| Go | 1.27.5 | `go-version` input of `setup-go` ([ADR-0011](../architecture/decisions/0011-go-for-platform-services.md)) |
| Node.js | 26.15.1 | `apps/orbit-portal/web/.nvmrc`, read by `setup-node` |
| Helm | 4.3.2 | Downloaded from `get.helm.sh`; its SHA-256 is written in the workflow and checked before use |
| helm-unittest | 1.2.0 | Installed from the release tarball; Helm verifies its signature against the project key, whose fingerprint is written in the workflow and checked first |
| Kyverno CLI | 1.20.0 | Downloaded from the GitHub release; its SHA-256 is written in the workflow and checked before use |
| shellcheck | runner's | Preinstalled on the runner image; each run prints its version |
| `actions/upload-artifact` | v7.0.2 | Full commit SHA in `uses:` (image pipeline) |
| `actions/download-artifact` | v8.0.2 | Same (image pipeline) |
| `actions/create-github-app-token` | v3.5.0 | Same (image pipeline, `dev-tag` on `main` only) |
| Trivy | 0.77.0 | Downloaded from the GitHub release; its SHA-256 is written in `image.yaml` and checked before use |
| cosign | 3.1.7 | Same as Trivy (image pipeline, `publish` only) |

No other third-party action is used. The Helm, Kyverno, Trivy and cosign checksums
are never downloaded at run time: a hash fetched next to the tarball would prove
nothing if the download location were compromised. A checksum or fingerprint mismatch fails
the job. Never weaken either check to make a job pass; find out why it
changed first.

Transient download failures are retried before a job fails: every `curl`
download uses `--retry 5 --retry-delay 5 --retry-connrefused` (HTTP 408,
429, 500, 502, 503 and 504, timeouts and refused connections), and
`helm plugin install` makes three attempts, 10 s apart; the checksum and
signature checks still run on whatever is downloaded.

## Dependabot

[`.github/dependabot.yml`](../../.github/dependabot.yml) checks weekly for:

| Ecosystem | Directory | Updates |
|---|---|---|
| `github-actions` | `/` | The action SHAs and their version comments |
| `gomod` | `/apps/orbit-demo` | orbit-demo's Go modules |
| `gomod` | `/apps/orbit-portal` | The portal's Go modules |
| `npm` | `/apps/orbit-portal/web` | The portal's frontend packages |
| `docker` | `/apps/orbit-demo` | The Dockerfile's base image tags and digests |
| `docker` | `/apps/orbit-portal` | The same, for the portal's Dockerfile |

Minor and patch updates are grouped into one pull request per ecosystem;
major updates come one per pull request. Dependabot's pull requests run the
same `required` check as any other and are merged by a person; none is
auto-merged.

Dependabot does not update the versions written in `run:` steps or inputs:
Helm and its SHA-256, helm-unittest and its fingerprint, Trivy and its
SHA-256, cosign and its SHA-256, the Kyverno CLI and its SHA-256, the Go version
given to `setup-go`, and the Node.js version in `.nvmrc`. Update those by hand,
together with the tested versions in [Local setup](local-setup.md). For
Trivy, take the hash of `trivy_<version>_Linux-64bit.tar.gz` from the
release's `trivy_<version>_checksums.txt`, and check it against the release
asset's digest on GitHub and against a file you downloaded yourself. For
cosign, do the same with `cosign-linux-amd64` and `cosign_checksums.txt`; the
signing step relies on cosign's exit code 10 for "no signature", so check that
it still means that. The Kyverno CLI has the version of Kyverno on the cluster:
move it together with the chart in `gitops/platform/kyverno/`, and take the hash of
`kyverno-cli_v<version>_linux_x86_64.tar.gz` from the release's `checksums.txt`.
When Dependabot moves the Dockerfile's
`golang` image to a new Go release, move `setup-go`'s `go-version` in the
same change so CI tests with the Go that builds the image. Move `.nvmrc`
in the same way with the portal's `node` image.

## Image pipeline

Each application's image is built, scanned and published by
[`.github/workflows/image.yaml`](../../.github/workflows/image.yaml), a
reusable workflow
([ADR-0008](../architecture/decisions/0008-ci-and-supply-chain-security.md)).
A small caller workflow per application holds the triggers; orbit-demo's is
[`.github/workflows/orbit-demo.yaml`](../../.github/workflows/orbit-demo.yaml).

```text
build → scan (Trivy, gate) → SBOM (Trivy, CycloneDX) → push to GHCR (main only)
  → sign and verify (cosign, main only) → dev tag pull request (main only)
```

Tests are not repeated here: `ci` runs them on every pull request and every
push to `main`.

### When it runs

orbit-demo's pipeline runs on pull requests to `main`, on pushes to `main`,
and by hand (`workflow_dispatch`). Pull requests and pushes trigger it only
when they change one of:

- `apps/orbit-demo/**`
- `.github/workflows/orbit-demo.yaml`
- `.github/workflows/image.yaml`

A change only to manifests under `gitops/`, to documentation or to other
workflows builds nothing
([ADR-0003](../architecture/decisions/0003-gitops-delivery-with-argo-cd.md)).
For a pull request, GitHub matches the paths against the whole pull request
diff, not the latest commit.

### Jobs

| Job | Permissions | Runs | Does |
|---|---|---|---|
| `build` | `contents: read` | Always | Checks the `app` input, builds `apps/<app>`, scans the image (gate), generates the SBOM, saves the image to a tarball and uploads the tarball and the SBOM as workflow artifacts |
| `publish` | `contents: read`, `packages: write`, `id-token: write` | On a push to `main`, or a manual run on `main` | Downloads and loads the tarball, checks the image ID equals the one `build` produced, logs in to GHCR, pushes, then signs the image and verifies the signature ([Signing](#signing)) |
| `dev-tag` | `contents: read`, plus the GitHub App's token on `main` | After `publish` on `main`; as a dry-run on pull requests | Sets the new tag in `gitops/apps/<app>/env/dev.yaml` through a pull request with auto-merge on; see [Dev deployment pull request](#dev-deployment-pull-request) |

The split keeps the token that can write packages away from the build. The
build runs code from the pull request (the Dockerfile and everything it
runs), so `build` gets a read-only token; `publish` never builds, it only
pushes and signs the image `build` already scanned. On pull requests `publish` does
not run at all, and pull requests from forks get a read-only token anyway.

`publish` logs in with the run's `GITHUB_TOKEN` only, passed to
`docker login --password-stdin` from an environment variable, and logs out
at the end. No personal token is used.

### Image name and tag

- Image: `ghcr.io/azizmabrouki/<app>`.
- Tag: the first 7 characters of the commit SHA, the form used in
  `gitops/apps/<app>/env/*.yaml`
  ([ADR-0004](../architecture/decisions/0004-environments-and-promotion.md)).
  The same value is passed as the `VERSION` build argument, so it is also
  the version the application reports and the image's
  `org.opencontainers.image.revision` label.
- On `main`, the commit is the squash commit of the merged pull request. On
  a pull request, it is the test merge commit GitHub creates; that image is
  never pushed.
- Tags are immutable. If the tag already exists in GHCR, `publish` pushes
  nothing and succeeds, saying so in the job summary, so re-running a run is
  safe. If it cannot tell whether the tag exists (any registry error other
  than "not found"), it fails rather than risk overwriting it. The pipeline
  never pushes `latest` or any other image tag; signing adds a tag of its own
  ([What signing adds to the package](#what-signing-adds-to-the-package)).
- After a push, the job summary shows the pushed digest.

The package must be public, so the cluster pulls without credentials
([ADR-0001](../architecture/decisions/0001-local-first-zero-cost-runtime.md)).
GHCR creates a new package as private: after an application's first push,
change its visibility to Public in the package settings. The Dockerfile's
`org.opencontainers.image.source` label links the package to this
repository.

### Vulnerability threshold

`build` fails, and so nothing is pushed, when Trivy finds a vulnerability
that has a fixed version and whose severity is in `TRIVY_SEVERITY`:

```sh
trivy image --scanners vuln --severity "$TRIVY_SEVERITY" --ignore-unfixed --exit-code 1 <image>
```

`TRIVY_SEVERITY` is set once, in the workflow-level `env` of `image.yaml`.
It is `CRITICAL`. To make the gate stricter, set it to a comma-separated
list, for example `CRITICAL,HIGH`. The scan prints its table whether it
passes or fails.

When the gate fails, fix the cause: update the Go version or the dependency
in a pull request. Do not weaken the gate to make a run pass: no lower
threshold, no `--exit-code 0`, no `.trivyignore`. A justified exception
needs an architecture decision.

Trivy downloads its vulnerability database on every run. If the download
fails or is rate-limited, the job fails; re-run it. The scan is never
skipped.

### SBOM

`build` generates a CycloneDX SBOM of the image with Trivy and uploads it
as the workflow artifact `<app>-<tag>-sbom` (file `<app>-<tag>.cdx.json`),
kept for 90 days:

```sh
gh run download <run-id> -n <app>-<tag>-sbom
```

The SBOM is not attached to the image in the registry, and it is not signed.

### Signing

`publish` signs every image it publishes from `main` with
[cosign](https://docs.sigstore.dev/cosign/signing/overview/), in keyless mode
([ADR-0024](../architecture/decisions/0024-keyless-image-signing.md)). There is
no signing key: with `id-token: write`, the job gets a short-lived token from
GitHub that says which workflow runs, and Sigstore issues a certificate for that
identity, valid for a few minutes. The signature proves two things:

- **who built the image**: `image.yaml` of this repository, on `main`. The
  identity is that of the reusable workflow, not of the application's own one,
  so it is the same for every application;
- **from which commit**: the certificate names it.

Each signature is a permanent, public entry in Sigstore's transparency log, with
the repository, the workflow and the commit. Nothing is signed on a pull request:
`publish` does not run there, and no other job can request the token. The two
calling workflows list `id-token: write` only because a called workflow cannot
have more permissions than its caller.

The job signs the digest, never the tag, and only an image that it can account
for:

| The image in the registry | What `publish` does |
|---|---|
| Has no signature, and is the one this run's `build` job made | Signs it, then verifies the signature |
| Has a valid signature of this workflow for this commit | Nothing: it is not signed twice |
| Has no signature, and is another image | Fails and signs nothing |
| Has only a signature of somebody else, or cannot be checked | Fails and signs nothing |

If signing or verifying fails, `publish` fails, so `dev-tag` does not run and
the image is not deployed.

The cluster [refuses](../operations/policies.md#image-signatures) a pod whose image has no
valid signature, outside the platform's namespaces. Images published before signing was
introduced have none, so they do not start any more: use `65f57a8` or newer.

#### Verify an image by hand

With [cosign](https://github.com/sigstore/cosign/releases) 3, for the tag or the
digest of any image published since:

```sh
cosign verify \
  --certificate-identity https://github.com/azizmabrouki/orbit/.github/workflows/image.yaml@refs/heads/main \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  ghcr.io/azizmabrouki/<app>:<tag>
```

It needs no login. It exits with 0 and prints the digest it checked, or fails:
`no signatures found` for an unsigned image, `no matching CertificateIdentity
found` for one that somebody else signed. Always give the complete identity: a
pattern that also matches another workflow or branch proves much less. To check
the commit too, add `--certificate-github-workflow-sha <full commit SHA>`, as
`publish` does.

#### When signing fails

The run on `main` is red at `publish`, step "Sign and verify", and `dev-tag` is
skipped. Dev keeps its version. The image is in GHCR, without a signature.

| Cause | What to do |
|---|---|
| Sigstore is down, or GHCR did not answer (`Could not verify`, or an error of `cosign sign`) | Look at [status.sigstore.dev](https://status.sigstore.dev). When it is back, use **Re-run failed jobs**, within a day of the build. No image can be released until then |
| `this run built sha256:...` | The registry has another image under this tag. After **Re-run all jobs** this is expected: the image was built again, and a new build has a new digest. Merge a new commit, which gets its own tag. If nobody re-ran the build, find out who pushed the image first |
| `Could not verify`, with `no matching` in the reason | Somebody else signed the image. Find out who can write to the package before anything else |

Use **Re-run failed jobs**, not **Re-run all jobs**: it keeps the image that
`build` made, and the new attempt signs exactly that one. That image is kept as
a workflow artifact for one day. After that, merge a new commit: a build of the
same commit cannot replace the unsigned image, because tags are immutable.

Never sign an image by hand to repair a run, and never remove the check.

#### What signing adds to the package

GHCR does not offer the registry API that lists what belongs to an image, so
cosign uses the standard's fallback. For each signed image, the package gets:

- the signature, a small manifest without a tag;
- a tag `sha256-<digest of the image>`, an index that points at the signature.

Both show up among the versions on the package page, next to the image tags.
They are not images and cannot be run. A signature cannot replace an image tag:
image tags are 7 characters of a commit, and cosign writes only to that longer
name.

Nothing cleans up the package today. A later clean-up must not delete versions
only because they have no tag: signatures have none, and neither have the
manifests inside each image. To delete an image, delete its tag,
the manifests inside it, its `sha256-` tag and the signature that tag points at.

### Not a required check

The image pipeline is path-filtered, so it does not run on every pull
request, and a required check that never reports would block merging
([ADR-0014](../architecture/decisions/0014-dev-tag-updates-through-auto-merged-pull-requests.md)).
Only `required` from `ci` gates merges. As a result:

- On a pull request, the scan is advisory. A failing `build` shows on the
  pull request, but does not block the merge. Do not merge with it red.
- On `main`, the scan blocks the push: if `build` fails, nothing is
  published and the environments keep the previous image.

### Concurrency

Runs are grouped per workflow and Git ref. On a pull request, a new push
cancels the run still in progress. On `main` a running build is never
cancelled, but GitHub keeps only one pending run per group: when commits
reach `main` quickly, a newer push replaces the run still waiting, so an
intermediate commit's image may never be built. This is acceptable because
the dev environment always follows the newest build.

### Dev deployment pull request

After `publish` has pushed (or found) and signed the image on `main`,
`dev-tag` deploys it to dev
([ADR-0004](../architecture/decisions/0004-environments-and-promotion.md),
[ADR-0014](../architecture/decisions/0014-dev-tag-updates-through-auto-merged-pull-requests.md)):

```text
publish and sign → dev tag pull request (GitHub App) → required
  → auto-merge (squash) → env/dev.yaml on main → Argo CD syncs dev
```

1. It checks out the current `main` and sets `image.tag` in
   `gitops/apps/<app>/env/dev.yaml` to the new tag, double-quoted (the
   chart's schema needs a string). It is a strict line edit: only the value
   of the one `tag:` key under `image:` changes; comments, order and other
   values are kept. It then checks that exactly one line differs and that
   it is the tag line, and fails otherwise. A file with no `image.tag`, or
   with more than one `tag:` under `image:`, fails the job.
2. If `env/dev.yaml` already has the tag, it does nothing and succeeds (for
   example when a run is re-run). If the application has no
   `env/dev.yaml` yet, it skips with a notice.
3. It checks the tag is in GHCR, then creates a short-lived token for
   Orbit's GitHub App ([GitHub App](github-app.md)), limited to this
   repository and to contents and pull requests write.
4. Through the GitHub API, it points branch `ci/dev-tag/<app>` at the
   `main` commit it read plus one commit that changes only `env/dev.yaml`
   (`chore(<app>): deploy <tag> to dev`). GitHub signs that commit and
   attributes it to the app. An existing branch is force-updated.
5. It opens a pull request from that branch to `main`, or updates the open
   one's title and body. The body gives the tag, the image reference with
   its digest, the source commit and the run.
6. It checks that the pull request's head is `ci/dev-tag/<app>`, its base
   is `main`, and that it changes exactly one line of `env/dev.yaml` and no
   other file. Only then does it enable auto-merge (squash).

The pull request is opened by the app, not with `GITHUB_TOKEN`, so `ci`
runs on it; it merges by itself once `required` passes, and GitHub deletes
the branch. It changes only `gitops/`, so it starts no image build, and its
merge does not either.

On pull requests, `dev-tag` is a **dry-run**: it runs step 1 against
`main`, prints the diff and stops. It creates no token and writes nothing,
and pull requests from forks, which get no secrets, run it too. The diff
shows the edit logic of the pull request's own `image.yaml`.

Only these pull requests are auto-merged. Code changes, Dependabot updates
and promotions to prod are merged by a person. Promotion to prod is a
manual pull request that copies the tag from `env/dev.yaml` to
`env/prod.yaml` (quoted, nothing else) and is never auto-merged.

When the dev tag pull request does not merge:

| Symptom | Cause and action |
|---|---|
| `required` failed on it | It stays open and unmerged; dev keeps the previous tag. Fix the cause on `main`; the next build force-updates the branch to its newer tag and the checks run again |
| `dev-tag` failed: credentials missing | The variable `ORBIT_CI_APP_CLIENT_ID` or the secret `ORBIT_CI_APP_PRIVATE_KEY` is not set. The image is already published; set them ([GitHub App](github-app.md)) and re-run the failed job |
| `dev-tag` failed with 403 or 404 | The app is not installed on the repository, or lacks a permission. Fix the installation; never replace the app with `GITHUB_TOKEN` or a personal token |
| `dev-tag` failed enabling auto-merge | "Allow auto-merge" is off in the repository settings. Turn it on and re-run the job |
| `dev-tag` failed the file check | The pull request changes something other than one line of `env/dev.yaml`. Auto-merge stays off; find out who changed the branch before doing anything else |

### Adding an application

Copy `orbit-demo.yaml` to `.github/workflows/<app>.yaml` and change:

- `name:` to `<app>`;
- the paths, to `apps/<app>/**` and the new workflow's own file (keep
  `.github/workflows/image.yaml`);
- `app:` to `<app>`.

Keep the `secrets:` block that passes `ORBIT_CI_APP_PRIVATE_KEY`; never
use `secrets: inherit`. Keep the `permissions:` block as it is: without
`id-token: write`, GitHub refuses to start the workflow.

In the same pull request:

- For a Go application, add `<app>` to the `go` job's matrix in
  [`ci.yaml`](../../.github/workflows/ci.yaml)
  (`app: [orbit-demo, orbit-portal, <app>]`). The image workflow runs no
  tests, and `validate-apps.sh` fails without this entry. Code in another
  language needs its own job, listed in the `needs:` of `required`.
- In [`.github/dependabot.yml`](../../.github/dependabot.yml), copy
  orbit-demo's `gomod` and `docker` entries and set `directory:` to
  `/apps/<app>`. Without them, the application's modules and base images are
  never updated. No check covers this.

The application needs `apps/<app>/Dockerfile`. After its first push, make
the GHCR package public. Do not make the new workflow a required check.
Until `gitops/apps/<app>/env/dev.yaml` exists, `dev-tag` skips. The
manifests come in a second pull request, once the image exists
([Applications](applications.md#by-hand)); their `image.repository` must be
`ghcr.io/azizmabrouki/<app>`.
