# CI

Orbit's checks run in GitHub Actions
([ADR-0008](../architecture/decisions/0008-ci-and-supply-chain-security.md)),
defined in [`.github/workflows/ci.yaml`](../../.github/workflows/ci.yaml).
This workflow only checks the repository: it builds no images and uses no
secrets.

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
| `go` | In `apps/orbit-demo`: `gofmt -l .` lists no file, `go vet ./...`, `go test -race ./...` |
| `chart` | `helm unittest --strict helm/orbit-app`, then `infrastructure/scripts/validate-apps.sh` |
| `shell` | `shellcheck` on every `infrastructure/scripts/*.sh` |
| `required` | Passes only if `go`, `chart` and `shell` all succeeded |

Every job runs on `ubuntu-26.04`, has a 10-minute timeout and a read-only
token (`contents: read`; the workflow default is no permissions at all).
Checkout does not keep the token in the repository's Git configuration.
Every `run:` step stops at its first failing command.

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

# chart
helm unittest --strict helm/orbit-app
infrastructure/scripts/validate-apps.sh

# shell
shellcheck infrastructure/scripts/*.sh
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
| `actions/setup-go` | v7.1.0 | Same; also caches Go modules, keyed on `apps/orbit-demo/go.sum` |
| Go | 1.27.1 | `go-version` input of `setup-go` ([ADR-0011](../architecture/decisions/0011-go-for-platform-services.md)) |
| Helm | 4.3.2 | Downloaded from `get.helm.sh`; its SHA-256 is written in the workflow and checked before use |
| helm-unittest | 1.2.0 | Installed from the release tarball; Helm verifies its signature against the project key, whose fingerprint is written in the workflow and checked first |
| shellcheck | runner's | Preinstalled on the runner image; each run prints its version |

No other third-party action is used. The Helm checksum is never downloaded
at run time: a hash fetched next to the tarball would prove nothing if the
download location were compromised. A checksum or fingerprint mismatch fails
the job. Never weaken either check to make a job pass; find out why it
changed first.

## Dependabot

[`.github/dependabot.yml`](../../.github/dependabot.yml) checks weekly for:

| Ecosystem | Directory | Updates |
|---|---|---|
| `github-actions` | `/` | The action SHAs and their version comments |
| `gomod` | `/apps/orbit-demo` | orbit-demo's Go modules |
| `docker` | `/apps/orbit-demo` | The Dockerfile's base image tags and digests |

Minor and patch updates are grouped into one pull request per ecosystem;
major updates come one per pull request. Dependabot's pull requests run the
same `required` check as any other and are merged by a person; none is
auto-merged.

Dependabot does not update the versions written in `run:` steps or inputs:
Helm and its SHA-256, helm-unittest and its fingerprint, and the Go version
given to `setup-go`. Update those by hand, together with the tested versions
in [Local setup](local-setup.md). When Dependabot moves the Dockerfile's
`golang` image to a new Go release, move `setup-go`'s `go-version` in the
same change so CI tests with the Go that builds the image.
