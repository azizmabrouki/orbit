# Policies

[Kyverno](https://kyverno.io) checks every workload on the cluster against Orbit's
basic rules and reports what breaks one
([ADR-0010](../architecture/decisions/0010-policy-enforcement-with-kyverno.md),
[ADR-0023](../architecture/decisions/0023-policy-scope-and-failure-behaviour.md)).
**It blocks nothing yet**: a workload that breaks a rule still starts.

## The rules

| Policy | A violation is | Init containers |
|---|---|---|
| [`orbit-image-tag`](../../gitops/platform/kyverno/policies/rules/image-tag.yaml) | An image with the tag `latest`, or with neither tag nor digest | Covered |
| [`orbit-image-registry`](../../gitops/platform/kyverno/policies/rules/image-registry.yaml) | An image from anywhere but `ghcr.io/azizmabrouki/` | Covered |
| [`orbit-resources`](../../gitops/platform/kyverno/policies/rules/resources.yaml) | A container without a CPU request, a memory request or a memory limit. A CPU limit is not required | Covered |
| [`orbit-probes`](../../gitops/platform/kyverno/policies/rules/probes.yaml) | A long-running container without a liveness or a readiness probe. Jobs and CronJobs are not long-running | Only sidecars (`restartPolicy: Always`) |
| [`orbit-security-context`](../../gitops/platform/kyverno/policies/rules/security-context.yaml) | A privileged container, or one without `runAsNonRoot: true` on itself or its pod | Covered |

An application that uses the Golden Path chart follows all of them.

**One exception**: images from `registry.k8s.io/git-sync/git-sync`, the chart's sidecar
that reads the Git repository
([ADR-0020](../architecture/decisions/0020-deployed-portal-data-sources.md)), may come
from there and need no probes. The other three rules apply to them. The exception is
that image repository, not a container's name, and it is part of the two rules:
Kyverno's own PolicyExceptions are switched off.

### Where they apply

In every namespace, new ones included, except Kubernetes' own: `kube-system`,
`kube-public` and `kube-node-lease`.

`orbit-image-registry` also leaves out the platform's namespaces, because the
platform's images come from their own projects
([ADR-0015](../architecture/decisions/0015-upstream-charts-and-images-for-platform-components.md)).
[`platform-namespaces.yaml`](../../gitops/platform/kyverno/policies/platform-namespaces.yaml)
is the only list of them, and `validate-platform.sh` compares it with the namespaces of
the Argo CD project `platform`. `default` is not in it: no platform component runs
there, so what does is held to every rule.

### Which objects

Pods, and the kinds that people write and that create pods: Deployments, StatefulSets,
DaemonSets, Jobs and CronJobs. So a violation is reported twice, for the Deployment and
for each of its pods. ReplicaSets are left out, since their Deployment and their pods
are checked.

## See the violations

As an event on the object itself, for about an hour after it was found:

```sh
kubectl --context k3d-orbit -n orbit-demo-dev describe deployment orbit-demo
```

```text
Warning  PolicyViolation  kyverno-scan  policy orbit-image-tag/validation fail: Every
image needs a tag other than "latest", or a digest. Containers: app
```

Argo CD shows the same event, in the Deployment's tab **Events**.

In the reports, one for each object, for as long as the violation exists. Everything
that breaks a rule:

```sh
kubectl --context k3d-orbit get policyreports --all-namespaces -o json |
  jq -r '.items[] | .metadata.namespace as $namespace | .scope as $object
    | .results[] | select(.result == "fail")
    | [$namespace, $object.kind, $object.name, .policy, .message] | @tsv'
```

A new or changed object is checked within about half a minute, and every object again
each hour. Argo CD does not show the reports: its defaults leave these kinds out, which
also keeps them out of its memory.

### Known violations

All in the platform, on 2026-12-29. The applications have none.

| Component | Rule | Missing |
|---|---|---|
| Argo CD's controller, ApplicationSet controller and Redis | `orbit-probes` | Liveness probe, or both |
| Alloy | `orbit-probes` | Liveness probe |
| Prometheus, container `config-reloader` | `orbit-probes` | Both probes |
| Kyverno's reports controller | `orbit-probes` | Both probes; its chart has no setting for them |
| Alloy | `orbit-security-context` | `runAsNonRoot` |

## Change a rule

Each rule is one file in
[`policies/rules/`](../../gitops/platform/kyverno/policies/rules/). What all of them
share, such as the namespaces and kinds, is in `common.yaml` beside them. To see the
result:

```sh
kubectl kustomize gitops/platform/kyverno/policies
```

The expressions are [CEL](https://kubernetes.io/docs/reference/using-api/cel/). Use only
what Kubernetes itself understands and none of Kyverno's additions, so that the API
server can enforce the same rule later (ADR-0023).

## What runs

Kyverno's own chart, in namespace `kyverno`, as the Argo CD Application
[`kyverno`](../../gitops/platform/kyverno/):

| Part | What it does |
|---|---|
| Admission controller | Checks a policy when it is created or changed |
| Reports controller | Checks the workloads and writes the reports |

The background and cleanup controllers are off: they create and delete objects, which
no rule of Orbit needs. Prometheus scrapes both parts while observability is on.
[Network rules](network.md) lists who may connect to them, and
[Memory baseline](memory-baseline.md) what they use.

On a new cluster one sync installs everything, in this order: the CRDs, roles and
Services, then the two controllers, and once they are ready the policies. Until then
nothing is checked and nothing waits. What was created earlier is in the reports as soon
as the policies exist.

## While Kyverno is stopped

Everything keeps working: new pods start, Argo CD syncs, and the platform's own pods
restart. The rules look at what runs in the cluster and not at the requests to change
it, so no request waits for Kyverno. The reports stay as they were, and what happened in
the meantime is checked when Kyverno is back.

One thing is refused: creating or changing a **policy**. Kyverno checks policies through
a webhook that fails closed. After a crash the message is:

```text
failed calling webhook "validate-policy.kyverno.svc": ... no endpoints available
```

It goes away once the admission controller runs. Argo CD retries by itself. Stopped in
the normal way, Kyverno removes its webhooks first.

## Switch it off

In [`gitops/platform/values.yaml`](../../gitops/platform/values.yaml), through a pull
request:

```yaml
policy:
  enabled: false
```

Argo CD then deletes the Application with its controllers, policies, roles and
webhooks. This stays:

- **The CRDs**, which Argo CD never deletes with an Application. They run nothing.
- **The last reports.** Nothing updates them any more. Each goes with the object it
  describes, or all at once:

  ```sh
  kubectl --context k3d-orbit delete policyreports --all --all-namespaces
  ```

- **The namespace** `kyverno`, with the two Secrets that hold the certificate of
  Kyverno's webhook. Kyverno created them itself, so Argo CD does not know them.

Switched on again, Kyverno uses all of this and brings the reports up to date.
