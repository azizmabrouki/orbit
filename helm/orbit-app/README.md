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
| `metrics.enabled` | Boolean | `true` | Prometheus scrapes `/metrics`, once the cluster runs Prometheus ([ADR-0009](../../docs/architecture/decisions/0009-observability.md)). Controls only the ServiceMonitor: the metrics port is always part of the contract. |
| `metrics.port` | Integer, 1024–65535, different from `service.port` | `9090` | Port the container serves `/metrics` on, passed to the application as `METRICS_PORT` ([ADR-0017](../../docs/architecture/decisions/0017-separate-metrics-port.md)) |
| `env` | Map. Keys in `UPPER_SNAKE_CASE` (`^[A-Z_][A-Z0-9_]*$`), `PORT` and `METRICS_PORT` reserved; values strings | `{}` | Plain configuration, passed as environment variables. **Not for secrets.** |
| `secrets.keys` | List of unique names in `UPPER_SNAKE_CASE`; not `PORT` or `METRICS_PORT`, and not also an `env` key | `[]` | Set in `orbit.yaml`. The application's secrets, by name only: each is passed as an environment variable of the same name, read from the Secret `<name>-secrets` ([ADR-0019](../../docs/architecture/decisions/0019-application-secrets.md), [Application secrets](../../docs/deployment/secrets.md#application-secrets)) |
| `secrets.revision` | Integer, at least 1 | `1` | Set in `env/<env>.yaml`. Bump it in the pull request that changes a secret's value: it is the pod annotation `orbit.dev/secrets-revision`, so the pods roll out and read the new value |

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
- shut down within 30 seconds of SIGTERM.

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

Every resource is named `<name>`, lives in the release namespace
(`<name>-<environment>`) and carries these labels. The Deployment's pod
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
| ServiceAccount | Always | `automountServiceAccountToken: false` |
| Deployment | Always | See below |
| Service | Always | ClusterIP, port 80 named `http` → the container's `http` port; port `metrics.port` named `metrics` → the container's `metrics` port |
| HTTPRoute (`gateway.networking.k8s.io/v1`) | `route.enabled: true` | Hostname `<name>.<environment>.<baseDomain>`, attached to the shared Gateway `orbit` in `orbit-system`, backend the Service on port 80 only |
| ServiceMonitor (`monitoring.coreos.com/v1`) | `metrics.enabled: true` **and** the cluster serves the ServiceMonitor API | Port `metrics`, path `/metrics`, every 30 s |
| NetworkPolicy (`networking.k8s.io/v1`) | Always | Default-deny ingress for the workload's pods, see [NetworkPolicy](#networkpolicy) |

The Deployment:

- `replicas`; rolling updates with `maxSurge: 1` and `maxUnavailable: 0`, so
  capacity never drops during a rollout; `revisionHistoryLimit: 3`.
- Pod: the application's ServiceAccount with no token mounted,
  `terminationGracePeriodSeconds: 30`, `runAsNonRoot: true`, seccomp profile
  `RuntimeDefault`.
- `enableServiceLinks: false`: Kubernetes injects no variables for the other
  Services in the namespace, so the `env` map and the declared secrets are
  the whole configuration.
- Pod annotation `orbit.dev/secrets-revision: "<secrets.revision>"`, only
  when `secrets.keys` is not empty. Without secrets the Deployment has no
  pod annotation, exactly as before secrets existed.
- One container, `app`:
  - image `<image.repository>:<image.tag>`, `imagePullPolicy: IfNotPresent`;
  - port `http` = `service.port`, port `metrics` = `metrics.port`;
  - environment: `PORT`, then `METRICS_PORT`, then the `env` map in key
    order, then each `secrets.keys` name in list order, from
    `valueFrom.secretKeyRef` (Secret `<name>-secrets`, the same key,
    `optional: false`: the pod does not start until the Secret holds it);
  - requests and limits from `resources.size`;
  - `allowPrivilegeEscalation: false`, read-only root filesystem, all
    capabilities dropped;
  - an `emptyDir` at `/tmp` (64Mi), the only writable path;
  - readiness probe `GET /readyz` every 5 s, liveness probe `GET /healthz`
    every 10 s, both on port `http` (never `metrics`) with a 2 s timeout
    and 3 failures allowed.

## NetworkPolicy

Every workload denies all ingress by default. The policy selects the pods by
their selector labels, has `policyTypes: [Ingress]` and admits only:

| From | To | When |
|---|---|---|
| Namespace `traefik` (the Gateway implementation) | Container port `http` only | `route.enabled: true` |
| Namespace `monitoring` (Prometheus) | Container port `metrics` only | `metrics.enabled: true` |

With both off, the policy has no rule (`ingress: []`) and nothing reaches the
pods. Other pods, including those in the application's own namespace, are
not admitted. Kubelet probes keep working under the policy (checked with
K3s's embedded network policy controller). A blocked connection is
rejected (`Connection refused`), not dropped.

Namespaces are matched by their `kubernetes.io/metadata.name` label. Both
namespace names are platform constants in `templates/_helpers.tpl`, like the
Gateway's name and namespace, not values: `orbit.yaml` cannot widen the
policy. The `monitoring` namespace is where the observability milestone
installs Prometheus; until then nothing is admitted on the metrics port.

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
an HTTPRoute for `orbit-demo.dev.localhost`, all named `orbit-demo` in
`orbit-demo-dev`.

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
| `tests/servicemonitor_test.yaml` | Absent without the API or with metrics disabled; endpoint on the `metrics` port when both hold |
| `tests/secrets_test.yaml` | No secret variable and no annotation without `secrets.keys`; each key from `<name>-secrets` after the `env` map; the revision annotation and its change; a key that is also an `env` key, a bad or duplicate name, a reserved name, a bad revision and a value under `secrets` fail |
| `tests/schema_test.yaml`, `tests/schema_required_test.yaml` | The contract: each invalid manifest fails with an error naming the value |

`tests/values/base.yaml` holds the minimal valid values the suites start
from. The `tests/` directory is excluded from the packaged chart.
