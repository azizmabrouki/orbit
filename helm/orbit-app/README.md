# orbit-app — the Golden Path chart

`orbit-app` deploys an application on Orbit. An application never writes
Kubernetes manifests: it describes itself in a short manifest, `orbit.yaml`,
plus one file per environment, and those files are this chart's values
([ADR-0002](../../docs/architecture/decisions/0002-developer-contract.md)).

[`values.schema.json`](values.schema.json) is the **developer contract**.
Helm validates the merged values against it on every render, so a manifest
that breaks the contract fails before anything reaches the cluster. The
schema is strict: an unknown key, including a typo such as `replica` for
`replicas`, is an error, not silently ignored.

Chart version: `0.3.0`. The contract is versioned with the chart: a breaking
change to the schema is a new chart version.

## The contract

### Set by developers

In `gitops/apps/<app>/orbit.yaml` and `gitops/apps/<app>/env/<env>.yaml`.
Helm merges the two (maps merge deeply; the environment file wins) and
validates the result.

| Value | Rule | Default | Meaning |
|---|---|---|---|
| `name` | **Required.** Lowercase letters, digits and `-`, starting with a letter, not ending with `-` (`^[a-z]([-a-z0-9]*[a-z0-9])?$`); at most 40 characters | — | Name of every resource. The namespace is `<name>-<environment>`. |
| `team` | **Required.** Same format as `name`; at most 63 characters (a label value) | — | Owning team, label `orbit/team` |
| `image.repository` | **Required.** Lowercase; includes the registry host (and port, if any) and at least one path component; no tag, no digest | — | For example `ghcr.io/<owner>/<app>` |
| `image.tag` | **Required.** A Git commit SHA: 7 to 40 lowercase hex characters (`^[0-9a-f]{7,40}$`) | — | Usually set in `env/<env>.yaml`. `latest` and version tags are rejected ([ADR-0004](../../docs/architecture/decisions/0004-environments-and-promotion.md)). |
| `service.port` | Integer, 1024–65535 | `8080` | Port the container listens on for application traffic, passed to the application as `PORT` |
| `replicas` | Integer, 1–3 | `1` | Number of pods |
| `resources.size` | `small`, `medium` or `large` | `small` | Requests and limits, see [Sizes](#sizes) |
| `route.enabled` | Boolean | `false` | HTTPRoute at `<name>.<environment>.<baseDomain>` on the shared Gateway ([ADR-0005](../../docs/architecture/decisions/0005-gateway-api-with-traefik.md)) |
| `metrics.enabled` | Boolean | `true` | Prometheus scrapes `/metrics`, while [observability](../../docs/operations/observability.md) is on ([ADR-0009](../../docs/architecture/decisions/0009-observability.md)). Controls only the ServiceMonitor: the metrics port is always part of the contract. |
| `metrics.port` | Integer, 1024–65535, different from `service.port` | `9090` | Port the container serves `/metrics` on, passed to the application as `METRICS_PORT` ([ADR-0017](../../docs/architecture/decisions/0017-separate-metrics-port.md)) |
| `env` | Map. Keys in `UPPER_SNAKE_CASE` (`^[A-Z_][A-Z0-9_]*$`), `PORT`, `METRICS_PORT` and `ORBIT_REPO_DIR` reserved; values strings | `{}` | Plain configuration, passed as environment variables. **Not for secrets.** |
| `secrets.keys` | List of unique names in `UPPER_SNAKE_CASE`; not `PORT`, `METRICS_PORT` or `ORBIT_REPO_DIR`, and not also an `env` key | `[]` | Set in `orbit.yaml`. The application's secrets, by name only: each is passed as an environment variable of the same name, read from the Secret `<name>-secrets` ([ADR-0019](../../docs/architecture/decisions/0019-application-secrets.md), [Application secrets](../../docs/deployment/secrets.md#application-secrets)) |
| `secrets.revision` | Integer, at least 1 | `1` | Set in `env/<env>.yaml`. Bump it in the pull request that changes a secret's value: it is the pod annotation `orbit.dev/secrets-revision`, so the pods roll out and read the new value |
| `gitSync.enabled` | Boolean; `gitSync` has no other key | `false` | Opt-in. A git-sync sidecar keeps a read-only copy of the platform's repository, at the platform's revision, in the directory named by `ORBIT_REPO_DIR` ([ADR-0020](../../docs/architecture/decisions/0020-deployed-portal-data-sources.md), [git-sync sidecar](#git-sync-sidecar-gitsyncenabled)) |
| `kubernetesApi.enabled` | Boolean; `kubernetesApi` has no other key | `false` | Opt-in. Mounts a short-lived service account token in the pod, for the Kubernetes API. It grants nothing: a permission is a platform change ([ADR-0020](../../docs/architecture/decisions/0020-deployed-portal-data-sources.md), [Kubernetes API access](#kubernetes-api-access-kubernetesapienabled)) |

The schema cannot compare two values, so the chart itself fails the render
when `metrics.port` equals `service.port`, or when a `secrets.keys` name is
also an `env` key.

**Quote the image tag.** A short SHA made only of digits (`"1234567"`), or
one that looks like a number in scientific notation (`"1234e56"`), is read
by YAML as a number and fails the schema (`got number, want string`). On
the command line, use `--set-string image.tag=...` for the same reason.

### Set by the platform

Never in `orbit.yaml`. Orbit's ApplicationSet passes them as Helm
parameters for each environment, and parameters override the value files, so
a manifest cannot change them (see
[Applications](../../docs/deployment/applications.md)).

| Value | Rule | Default | Meaning |
|---|---|---|---|
| `environment` | **Required.** `dev` or `prod` | — | Used in the route hostname and the labels |
| `baseDomain` | A lowercase DNS name: dot-separated labels of `a-z`, `0-9` and `-`, no label starting or ending with `-`, no leading or trailing `.` | `localhost` | Route hostnames are `<name>.<environment>.<baseDomain>`. The platform sets it from `baseDomain` in `gitops/platform/values.yaml`. |
| `repoURL` | An `https://` URL without credentials (no `@`) | — | The repository the platform deploys from (`repoURL` in `gitops/platform/values.yaml`). Read only by `gitSync`; required when it is enabled. |
| `revision` | A Git branch, tag or commit: starts with a letter or digit, then letters, digits, `-`, `.`, `_`, `/`; at most 255 characters | — | The revision the platform deploys from (the root Application's revision). Read only by `gitSync`; required when it is enabled. |

Because `repoURL` and `revision` come from the platform, an application
with `gitSync` can only ever clone the platform's own repository, at the
commit its own manifests were deployed from.

### What the workload must do

A workload on the Golden Path must
([ADR-0002](../../docs/architecture/decisions/0002-developer-contract.md)):

- listen on the port given in the `PORT` environment variable;
- answer `GET /healthz` (liveness) and `GET /readyz` (readiness) on that port;
- serve Prometheus metrics at `GET /metrics` on the port given in the
  `METRICS_PORT` environment variable, and **never** on `PORT`
  ([ADR-0017](../../docs/architecture/decisions/0017-separate-metrics-port.md)):
  the route only sends traffic to `PORT`, so metrics are never reachable
  through the Gateway;
- write structured JSON logs to stdout;
- run as a non-root user with a numeric UID, and write only to `/tmp`;
- shut down within 30 seconds of SIGTERM (after a failed liveness probe,
  within 5 seconds).

[`apps/orbit-demo`](../../apps/orbit-demo) is the reference implementation.

## Sizes

Platform constants, defined in the chart. There is no CPU limit, so a busy
application is never throttled; memory has a hard limit.

| Size | CPU request | Memory request | Memory limit |
|---|---|---|---|
| `small` | 50m | 64Mi | 128Mi |
| `medium` | 100m | 128Mi | 256Mi |
| `large` | 250m | 256Mi | 512Mi |

## What the chart renders

Every resource except the namespace's default deny is named `<name>`. All live in the release namespace
(`<name>-<environment>`) and carry these labels. The Deployment's pod
template carries the same labels except `helm.sh/chart`, which changes with
every chart version and would otherwise restart every application's pods on a
chart upgrade, even when the pod spec is unchanged.

| Label | Value | On the pod template |
|---|---|---|
| `app.kubernetes.io/name` | `<name>` | Yes |
| `app.kubernetes.io/instance` | `<name>-<environment>` | Yes |
| `app.kubernetes.io/version` | `<image.tag>` | Yes |
| `app.kubernetes.io/part-of` | `orbit` | Yes |
| `app.kubernetes.io/managed-by` | the tool that rendered it (`Helm`) | Yes |
| `helm.sh/chart` | `orbit-app-<chart version>` | No |
| `orbit/team` | `<team>` | Yes |
| `orbit/environment` | `<environment>` | Yes |

Selectors use only `app.kubernetes.io/name` and `app.kubernetes.io/instance`,
so they never change after the first deployment.

| Resource | When | Details |
|---|---|---|
| ServiceAccount | Always | `automountServiceAccountToken: false`, also with `kubernetesApi.enabled` (the pod mounts the token, not the account) |
| Deployment | Always | See below |
| Service | Always | ClusterIP, port 80 named `http` → the container's `http` port; port `metrics.port` named `metrics` → the container's `metrics` port |
| HTTPRoute (`gateway.networking.k8s.io/v1`) | `route.enabled: true` | Hostname `<name>.<environment>.<baseDomain>`, attached to the shared Gateway `orbit` in `orbit-system`, backend the Service on port 80 only |
| ServiceMonitor (`monitoring.coreos.com/v1`) | `metrics.enabled: true` **and** the cluster serves the ServiceMonitor API | Port `metrics`, path `/metrics`, every 30 s |
| NetworkPolicy (`networking.k8s.io/v1`) | Always | Which connections the workload's pods accept, see [NetworkPolicy](#networkpolicy) |
| NetworkPolicy `default-deny-ingress` | Always | Default-deny ingress for every pod in the namespace |

The Deployment:

- `replicas`; rolling updates with `maxSurge: 1` and `maxUnavailable: 0`, so
  capacity never drops during a rollout; `revisionHistoryLimit: 3`.
- Pod: the application's ServiceAccount with no token mounted (a token
  with `kubernetesApi.enabled`), `terminationGracePeriodSeconds: 30`, `runAsNonRoot: true`, seccomp profile
  `RuntimeDefault`.
- `enableServiceLinks: false`: Kubernetes injects no variables for the other
  Services in the namespace, so the `env` map and the declared secrets are
  the whole configuration.
- Pod annotation `orbit.dev/secrets-revision: "<secrets.revision>"`, only
  when `secrets.keys` is not empty. Without secrets the Deployment has no
  pod annotation, exactly as before secrets existed.
- One container, `app` (and a second, `git-sync`, with `gitSync.enabled`):
  - image `<image.repository>:<image.tag>`, `imagePullPolicy: IfNotPresent`;
  - port `http` = `service.port`, port `metrics` = `metrics.port`;
  - environment: `PORT`, then `METRICS_PORT`, then `ORBIT_REPO_DIR` (only
    with `gitSync.enabled`), then the `env` map in key
    order, then each `secrets.keys` name in list order, from
    `valueFrom.secretKeyRef` (Secret `<name>-secrets`, the same key,
    `optional: false`: the pod does not start until the Secret holds it);
  - requests and limits from `resources.size`;
  - `allowPrivilegeEscalation: false`, read-only root filesystem, all
    capabilities dropped;
  - an `emptyDir` at `/tmp` (64Mi), the only writable path;
  - readiness probe `GET /readyz` every 5 s, liveness probe `GET /healthz`
    every 10 s, both on port `http` (never `metrics`) with a 2 s timeout
    and 3 failures allowed. After a failed liveness probe the container gets
    5 s to stop, not the pod's 30 s: an application that hangs does not react
    to SIGTERM, so a longer wait only makes the outage longer. The cost: an
    application that is only too slow does start its shutdown, but is killed
    before its open requests finish. Every other stop keeps the 30 s.

## Opt-ins

Both are off by default. An application that does not set them renders
exactly as before they existed.

### git-sync sidecar (`gitSync.enabled`)

For an application that reads Orbit's own manifests, such as the developer
portal ([ADR-0020](../../docs/architecture/decisions/0020-deployed-portal-data-sources.md)).
With `gitSync.enabled: true` the Deployment gains:

- a second container, `git-sync`: the upstream image
  `registry.k8s.io/git-sync/git-sync:v4.8.1` (pinned,
  [ADR-0015](../../docs/architecture/decisions/0015-upstream-charts-and-images-for-platform-components.md)),
  with `--repo=<repoURL>`, `--ref=<revision>`, `--root=/git/root`,
  `--link=repo`, `--period=60s`, `--depth=1` (shallow), `--submodules=off`,
  `--max-failures=-1` (it never gives up: without the internet the pod stays
  Ready and the application keeps reading the last clone) and
  `--stale-worktree-timeout=30s` (a read that started before an update still
  finds its files). No credential: the repository is public.
  The same security context as `app` (read-only root filesystem, all
  capabilities dropped, no privilege escalation), under the pod's
  `runAsNonRoot` (the image runs as UID 65533). Requests 10m CPU and 32Mi,
  memory limit 64Mi;
- the `emptyDir` `git` (128Mi), mounted at `/git` in `git-sync` and
  **read-only** in `app`, and the `emptyDir` `git-sync-tmp` (16Mi) at
  `/tmp` in `git-sync`, its `HOME`;
- in `app`, `ORBIT_REPO_DIR=/git/root/repo`: a symbolic link to the current
  checkout, which git-sync replaces atomically on each update. Until the
  first clone completes, the path does not exist: the application should
  fail `/readyz` until then.

A failed pull does not restart the container. It shows only in its log, as
`error syncing repo, will retry` with the number of failures so far
(`failCount`). git-sync waits 60 s after each failure. An attempt that fails
at once, for example because the name does not resolve, is logged about once a
minute. On a network that drops packets, an attempt can last up to 2 minutes
(git-sync's default `--sync-timeout`), so up to 3 minutes pass between two
log lines. The first clone is retried in the same way: a pod that starts
without the internet runs, but is not Ready until the clone succeeds.

The repository and revision are `repoURL` and `revision`, set by the
platform, so an application cannot point the sidecar at another repository.
git-sync's `--root` is a subdirectory that it creates itself: git refuses
to work in a directory owned by another user ("dubious ownership"), and an
`emptyDir`'s own directory belongs to root.

Measured on this repository (2026-12-28), in a scratch pod on the k3d
cluster: a clone of 2.6 MB on disk; container memory (cgroup
`memory.peak`) 18 MiB after the first clone and 20 MiB after a further
pull, about 10 MiB between pulls. The 64Mi limit is three times the peak.

### Kubernetes API access (`kubernetesApi.enabled`)

With `kubernetesApi.enabled: true` the pod sets
`automountServiceAccountToken: true`: Kubernetes mounts a projected,
short-lived token for the application's ServiceAccount, `<name>`, at
`/var/run/secrets/kubernetes.io/serviceaccount/`. The ServiceAccount itself
keeps `automountServiceAccountToken: false`.

The token grants nothing beyond what every authenticated account may do
(such as API discovery). The chart never renders a Role or RoleBinding,
and the schema has no key for one: a permission is a Role and RoleBinding
in the platform configuration (`gitops/platform/`), a reviewed platform
change. See [Applications](../../docs/deployment/applications.md#kubernetes-api-access).

## NetworkPolicy

The chart renders two policies, both with `policyTypes: [Ingress]`.

`default-deny-ingress` selects every pod in the namespace and admits nothing. It is
there for a pod that does not belong to the workload, such as one that somebody
starts by hand: nothing can connect to it. No value switches it off.

`<name>` selects the workload's pods by their selector labels and admits only:

| From | To | When |
|---|---|---|
| Namespace `traefik` (the Gateway implementation) | Container port `http` only | `route.enabled: true` |
| Namespace `monitoring` (Prometheus) | Container port `metrics` only | `metrics.enabled: true` |

With both off, this policy has no rule (`ingress: []`) and nothing reaches the
pods. Other pods, including those in the application's own namespace, are
not admitted. Kubelet probes keep working under both policies (checked with
K3s's embedded network policy controller). A blocked connection is
rejected (`Connection refused`), not dropped.

Namespaces are matched by their `kubernetes.io/metadata.name` label. Both
namespace names are platform constants in `templates/_helpers.tpl`, like the
Gateway's name and namespace, not values: `orbit.yaml` cannot widen the
policy. The `monitoring` namespace is where Prometheus runs; while
[observability](../../docs/operations/observability.md) is off, nothing connects
to the metrics port.

Egress is not restricted.

## Example

`gitops/apps/orbit-demo/orbit.yaml`:

```yaml
name: orbit-demo
team: platform
image:
  repository: ghcr.io/azizmabrouki/orbit-demo
service:
  port: 8080
route:
  enabled: true
resources:
  size: small
```

`gitops/apps/orbit-demo/env/dev.yaml`:

```yaml
image:
  tag: "7fe862e"
replicas: 1
env:
  MESSAGE: Hello from dev
```

Render it the way the platform does, with the environment and base domain
set by the platform:

```sh
helm template orbit-demo helm/orbit-app \
  --namespace orbit-demo-dev \
  -f gitops/apps/orbit-demo/orbit.yaml \
  -f gitops/apps/orbit-demo/env/dev.yaml \
  --set environment=dev \
  --set baseDomain=localhost
```

This produces a ServiceAccount, a Deployment, a Service, a NetworkPolicy and
an HTTPRoute for `orbit-demo.dev.localhost`, all named `orbit-demo`, and the
NetworkPolicy `default-deny-ingress`, all in `orbit-demo-dev`.

## Developing the chart

The chart uses only Helm 3-compatible features (chart `apiVersion: v2`,
JSON Schema draft-07), because Argo CD renders it with its own bundled Helm.

Lint it with an application's values (the chart alone has no `name`, `team`
or `image`, so it does not pass the schema without them):

```sh
helm lint --strict helm/orbit-app \
  -f gitops/apps/orbit-demo/orbit.yaml \
  -f gitops/apps/orbit-demo/env/dev.yaml \
  --set environment=dev \
  --set baseDomain=localhost
```

### Tests

Unit tests use the [helm-unittest](https://github.com/helm-unittest/helm-unittest)
plugin, version 1.2.0 (see
[local setup](../../docs/deployment/local-setup.md)). They render the
templates without a cluster:

```sh
helm unittest helm/orbit-app
```

| Suite | Covers |
|---|---|
| `tests/metadata_test.yaml` | Every resource's kind, name, namespace and labels; pod-template labels without `helm.sh/chart`; selectors limited to name and instance |
| `tests/deployment_test.yaml` | Image, ports, `PORT`, `METRICS_PORT` and `env`, `metrics.port` equal to `service.port` fails, probes, security contexts, `enableServiceLinks`, `/tmp`, rollout strategy, replicas, each size |
| `tests/service_test.yaml` | Service ports (`http` and `metrics`), ServiceAccount token |
| `tests/httproute_test.yaml` | Absent when disabled; hostname per environment and with a custom `baseDomain`, the Gateway reference, backend port 80 only |
| `tests/networkpolicy_test.yaml` | Always rendered, ingress only, pod selector; no rule with routing and metrics off; `traefik` only on `http` with `route.enabled`; `monitoring` only on `metrics` with `metrics.enabled` |
| `tests/networkpolicy_default_deny_test.yaml` | Always rendered and always the same: every pod, no rule; its name, namespace and labels; a `networkPolicy` value fails |
| `tests/servicemonitor_test.yaml` | Absent without the API or with metrics disabled; endpoint on the `metrics` port when both hold |
| `tests/gitsync_test.yaml` | Nothing added without `gitSync.enabled`; the pinned sidecar with the platform's repository and revision, its security context and resources; the read-only mount and `ORBIT_REPO_DIR`; a missing `repoURL` or `revision` fails; `gitSync.repo`, `gitSync.ref` and `gitSync.image`, a `repoURL` with credentials or not `https`, a `revision` starting with `-`, and `ORBIT_REPO_DIR` in `env` or `secrets.keys` fail |
| `tests/kubernetesapi_test.yaml` | No token without `kubernetesApi.enabled`; the pod's token with it, while the ServiceAccount keeps automount off; no Role or RoleBinding rendered; `kubernetesApi.rules` and `kubernetesApi.serviceAccountName` fail |
| `tests/secrets_test.yaml` | No secret variable and no annotation without `secrets.keys`; each key from `<name>-secrets` after the `env` map; the revision annotation and its change; a key that is also an `env` key, a bad or duplicate name, a reserved name, a bad revision and a value under `secrets` fail |
| `tests/schema_test.yaml`, `tests/schema_required_test.yaml` | The contract: each invalid manifest fails with an error naming the value |

`tests/values/base.yaml` holds the minimal valid values the suites start
from. The `tests/` directory is excluded from the packaged chart.
