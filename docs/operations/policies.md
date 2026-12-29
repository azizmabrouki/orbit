# Policies

Every workload on the cluster has to follow Orbit's basic rules
([ADR-0010](../architecture/decisions/0010-policy-enforcement-with-kyverno.md),
[ADR-0023](../architecture/decisions/0023-policy-scope-and-failure-behaviour.md)).
Outside the platform's namespaces, **a workload that breaks one is refused**, also
while [Kyverno](https://kyverno.io), which the rules are written for, is stopped. In
the platform's namespaces a violation is reported and nothing is refused.

One more policy asks who built an image: [Image signatures](#image-signatures). For now it
only reports.

A pull request that adds or changes an application is checked against the same rules
first ([In CI](#in-ci)).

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

| Namespaces | A violation is |
|---|---|
| Every one that is not named below: those of the applications, `default`, and new ones | Refused, and reported if it was there before the rule |
| The platform's: [`platform-namespaces.yaml`](../../gitops/platform/kyverno/policies/platform-namespaces.yaml) | Reported only, so that the platform can always start |
| Kubernetes' own: `kube-system`, `kube-public`, `kube-node-lease` | Not checked |

`platform-namespaces.yaml` is the only list of the platform's namespaces, and
`validate-platform.sh` compares it with the Argo CD project `platform`. `default` is not
in it: no platform component runs there. A namespace on this list is held to the rules by
review only, so adding one is a decision and not a fix for a refusal.

In the platform's namespaces, `orbit-image-registry` does not even report, because the
platform's images come from their own projects
([ADR-0015](../architecture/decisions/0015-upstream-charts-and-images-for-platform-components.md)).

### Which objects

Pods, and the kinds that people write and that create pods: Deployments, StatefulSets,
DaemonSets, Jobs and CronJobs. So a mistake is refused where it was written, and reported
twice, for the Deployment and for each of its pods. ReplicaSets are left out, since their
Deployment and their pods are checked. Debug containers count as well
([`kubectl debug`](#kubectl-debug)).

### Image signatures

[`orbit-image-signature`](../../gitops/platform/kyverno/policies/image-signature.yaml)
reports a pod with an image from `ghcr.io/azizmabrouki/` that has no valid signature of
Orbit's workflow `image.yaml` on `main`
([ADR-0024](../architecture/decisions/0024-keyless-image-signing.md),
[Signing](../deployment/ci.md#signing)). **It refuses nothing yet.**

- **Where**: outside the platform's namespaces, from the same `platform-namespaces.yaml`.
- **What**: pods with their init and debug containers. So there is one report for each pod
  and none for its Deployment. `git-sync` is not from Orbit's registry and not checked.
- **How**: Kyverno's reports controller asks the registry for the signature, and Sigstore
  for the keys to verify it with. Only Kyverno can do this, never the API server by itself.

A signature proves that Orbit's workflow built the image from `main`. It does **not** prove
which application the image is: the signature of every application names the same workflow.

A report is about the tag, not about the running container. Kyverno looks up the tag when
it checks the pod, and the node looked it up when it pulled the image. If somebody moved
the tag in between, the two are different images, and the report describes the newer one.

## When a workload is refused

The message names the rule, the containers with their images, and what to change. From
`kubectl`:

```text
deployments.apps "shop" is forbidden: ValidatingAdmissionPolicy
'vpol-orbit-image-registry-enforce' with binding
'vpol-orbit-image-registry-enforce-binding' denied request: Images must come from
ghcr.io/azizmabrouki/. Containers: app (docker.io/library/busybox:1234567). Publish the
image there and use that one. See docs/operations/policies.md.
```

In Argo CD the Application is `OutOfSync`, and the result of its last sync has the same
text, for the Application and for the Deployment, which is `SyncFailed`. Everything else
of the application is created, so its health can still say `Healthy` although no pod
runs. Argo CD tries again a few times, and once more when Git changes.

The message names **one rule at a time**, even if several are broken. CI and
`validate-policies.sh` name all of them.

| Rule in the message | What to change |
|---|---|
| `orbit-image-tag` | Name one version: `image.tag` in `env/<env>.yaml`, the Git commit the image was built from |
| `orbit-image-registry` | Publish the image to `ghcr.io/azizmabrouki/` ([Publish an image](../developers/README.md#3-publish-an-image)), and name it in `image.repository` in `orbit.yaml` |
| `orbit-resources` | Set `resources.requests.cpu`, `resources.requests.memory` and `resources.limits.memory` on the container. The Golden Path chart does, for every [size](../../helm/orbit-app/README.md#sizes) |
| `orbit-probes` | Add `livenessProbe` and `readinessProbe`. The chart does |
| `orbit-security-context` | Set `securityContext.runAsNonRoot: true` on the pod, and remove `privileged`. The chart does. The image must name a numeric user other than 0 |

An application that uses the chart can only break the rule about the registry: the chart
sets the rest, and its schema refuses a tag that is not a commit. If one of the others
appears for such an application, the chart is wrong and not the application.

### Workloads from before a rule

A rule looks at a new object, and at an update that changes the pod's specification: the
images, containers and settings that the rules are about. **Any other update is
accepted**, although the object breaks a rule. It starts nothing that did not run
before, and refusing it would block the way out:

| With an old workload that breaks a rule | |
|---|---|
| Delete it, also when it has a finalizer | Works |
| Labels, annotations, scale to 0 | Work |
| A Job that finishes | Kubernetes releases its pod |
| Its pods that already run | Keep running |
| A new pod: scale up, restart, a pod that was deleted, the next run of a CronJob | Refused. The Deployment itself accepts the change, and the message is an event of its ReplicaSet |
| Change its image or settings, or roll back to a version that breaks a rule | Refused, unless the result follows every rule |

So an old workload has to be corrected before it can restart. While it runs, it is
[reported](#see-the-violations). To find why no new pod appears:

```sh
kubectl --context k3d-orbit -n <namespace> get events --field-selector reason=FailedCreate
```

### `kubectl debug`

A debug container has to follow the rules about the image and the user, like any other. It
needs no resources and no probes: Kubernetes allows none. The images of the applications
have no shell. This one has, and it may be used:

```sh
kubectl --context k3d-orbit -n orbit-demo-dev debug -it <pod> --profile=general \
  --image=registry.k8s.io/git-sync/git-sync:v4.8.1 -- bash
```

It has `bash`, `curl` and `git`, but no `ps` and no DNS tools. A public image such as
`busybox` is refused, and so is `--profile=sysadmin`. A debug container stays in its pod
until the pod is replaced.

For a look at the network or the node with any image, use `kube-system`, which the rules
leave out, and delete the pod afterwards. It cannot see into an application's pod:

```sh
kubectl --context k3d-orbit -n kube-system run debug --rm -it --restart=Never \
  --image=busybox:1.37 -- sh
```

## See the violations

As an event on the object itself, for about an hour after it was found:

```sh
kubectl --context k3d-orbit -n orbit-demo-dev describe deployment orbit-demo
```

```text
Warning  PolicyViolation  kyverno-scan  policy orbit-image-tag/validation fail: Every
image needs a tag other than "latest", or a digest. Containers: app
(ghcr.io/azizmabrouki/orbit-demo:latest). Use the tag of one version, such as ...
```

Argo CD shows the same event, in the Deployment's tab **Events**.

In the reports, one for each object, for as long as the violation exists. Everything
that breaks a rule:

```sh
kubectl --context k3d-orbit get policyreports --all-namespaces -o json |
  jq -r '.items[] | .metadata.namespace as $namespace | .scope as $object
    | .results[] | select(.result == "fail" or .result == "error")
    | [$namespace, $object.kind, $object.name, .policy, .message] | @tsv'
```

`fail` is a violation. `error` means that Kyverno could not check: for
`orbit-image-signature`, that it did not reach the registry, for example because the laptop
is offline. That says nothing about the image. The next check that works is expected to
replace it, which was not tried.

**A signed image can show `fail` too**: when the registry answers but Sigstore does not, and
Kyverno's reports controller has started since it last reached Sigstore. The message then
ends with `failed to initialize TUF client` and not with `no signatures found`, so read it
before you call an image unsigned. Tried on 2026-12-29: within a minute after Sigstore was
reachable again, the signed images showed `pass`, without any action.

A new or changed object is checked within about half a minute, or a minute for its
signature, and every object again each hour. So a pod that ends within about a minute, such
as one of a Job, can be missing from the reports. Argo CD does not show the reports: its
defaults leave these kinds out, which also keeps them out of its memory.

### Known violations

On 2026-12-29, all but the first in the platform:

| Component | Rule | Missing |
|---|---|---|
| `orbit-demo` in prod | `orbit-image-signature` | The signature: its image `30aad4c` is from before signing. A [promotion](../deployment/applications.md#promote-to-prod-and-roll-back) to a signed one corrects it |
| Argo CD's controller, ApplicationSet controller and Redis | `orbit-probes` | Liveness probe, or both |
| Alloy | `orbit-probes` | Liveness probe |
| Prometheus, container `config-reloader` | `orbit-probes` | Both probes |
| Kyverno's reports controller | `orbit-probes` | Both probes; its chart has no setting for them |
| Alloy | `orbit-security-context` | `runAsNonRoot` |

An unsigned image cannot be signed later. Use the tag of one that CI published from `main`
since signing began (`65f57a8` or newer). To check a tag before:
[Verify an image by hand](../deployment/ci.md#verify-an-image-by-hand).

## In CI

The job `policy` applies the enforcing policies with the Kyverno CLI to every
application and environment, as Argo CD would render them
([CI](../deployment/ci.md#policy-validation)). A violation fails the pull request:

```text
[FAIL] shop/dev: the cluster would refuse this
       Deployment shop breaks orbit-image-registry-enforce:
         Images must come from ghcr.io/azizmabrouki/. Containers: app
         (docker.io/library/busybox:1234567). Publish the image there and ...
```

The same check runs locally: `infrastructure/scripts/validate-policies.sh`.

It does not verify signatures, so it needs neither the registry nor Sigstore. It compares
`orbit-image-signature`, as Kustomize builds it, with the copy in the script. Any difference
fails, so a change on purpose is made in both places. The namespaces that are left out come
from `platform-namespaces.yaml` in both.

## Change a rule

Each rule is one file in
[`policies/rules/`](../../gitops/platform/kyverno/policies/rules/). Two variants are built
from it, and neither repeats the rule:

| Variant | Name | What it does |
|---|---|---|
| [`rules/common.yaml`](../../gitops/platform/kyverno/policies/rules/common.yaml) | `orbit-image-tag` | Kyverno reports violations |
| [`enforce/enforce.yaml`](../../gitops/platform/kyverno/policies/enforce/enforce.yaml) | `orbit-image-tag-enforce` | Kyverno generates a native policy from it, and the API server refuses |

There are two because Kyverno 1.20 writes no reports for a policy that has a native one
([kyverno#16153](https://github.com/kyverno/kyverno/issues/16153)). So where ADR-0023 says
that Kyverno generates a native policy from each policy, it means the enforcing ones.

1. Change the rule. The expressions are
   [CEL](https://kubernetes.io/docs/reference/using-api/cel/). Use only what Kubernetes
   itself understands and none of Kyverno's additions, or no native policy can be
   generated.
2. Add good and bad examples in
   [`examples.txt`](../../gitops/platform/kyverno/examples/examples.txt), one line each.
3. Run the check:

   ```sh
   infrastructure/scripts/validate-policies.sh
   ```

To see what the API server says to the examples, without creating any:

```sh
infrastructure/scripts/validate-policies.sh --examples orbit-demo-dev |
  kubectl --context k3d-orbit apply --dry-run=server -f -
```

A stricter rule does not stop what already runs. Look at the
[reports](#see-the-violations) after the merge.

## What runs

Kyverno's own chart, in namespace `kyverno`, as the Argo CD Application
[`kyverno`](../../gitops/platform/kyverno/):

| Part | What it does |
|---|---|
| Admission controller | Checks a policy when it is created or changed, and generates the native ones |
| Reports controller | Checks the workloads, asks the registry and Sigstore about signatures, and writes the reports |

What refuses a workload is neither of them, but the API server, with one native
`ValidatingAdmissionPolicy` and its binding for each rule:

```sh
kubectl --context k3d-orbit get validatingadmissionpolicies,validatingadmissionpolicybindings
```

Orbit's are called `vpol-orbit-...`. Do not change them by hand: Kyverno puts them back.

The background and cleanup controllers are off: they create and delete objects, which
no rule of Orbit needs. Prometheus scrapes both parts while observability is on.
[Network rules](network.md) lists who may connect to them, and
[Memory baseline](memory-baseline.md) what they use.

On a new cluster one sync installs everything, in this order: the CRDs, roles and
Services, then the two controllers, and once they are ready the policies. Until then
nothing is checked and nothing waits. What was created earlier is in the reports as soon
as the policies exist, and is not refused afterwards
([Workloads from before a rule](#workloads-from-before-a-rule)). An application in this
repository was checked in CI before.

## While Kyverno is stopped

**The rules still hold**, and everything else keeps working: good pods start,
applications roll out, Argo CD syncs them, and the platform's own pods restart. The API
server applies the native policies by itself, and no request for a workload waits for
Kyverno. Tried with Kyverno scaled to 0, and gone as after a crash. The reports stay as
they were, and what happened in the meantime is checked when Kyverno is back. That
includes signatures, which are only reported.

One thing is refused: creating or changing a **policy**. Kyverno checks policies through
a webhook that fails closed. After a crash the message is:

```text
failed calling webhook "validate-policy.kyverno.svc": ... no endpoints available
```

It goes away once the admission controller runs. Stopped in the normal way, Kyverno
removes its webhooks first.

The same webhook holds up [switching it off](#switch-it-off): the policies then wait to
be deleted, with the finalizer `foregroundDeletion`, although their native policies are
already gone. Kubernetes starts a crashed controller again by itself. If somebody scaled
it to 0, start it, and the rest finishes within a minute:

```sh
kubectl --context k3d-orbit -n kyverno scale deployment kyverno-admission-controller --replicas=1
```

## Switch it off

In [`gitops/platform/values.yaml`](../../gitops/platform/values.yaml), through a pull
request:

```yaml
policy:
  enabled: false
```

Argo CD then deletes the Application with its controllers, policies, native policies,
roles and webhooks, and nothing is refused any more. Kyverno has to be running for this
([While Kyverno is stopped](#while-kyverno-is-stopped)). This stays:

- **The CRDs**, which Argo CD never deletes with an Application. They run nothing.
- **The last reports.** Nothing updates them any more. Each goes with the object it
  describes, or all at once:

  ```sh
  kubectl --context k3d-orbit delete policyreports --all --all-namespaces
  ```

- **The namespace** `kyverno`, with the two Secrets that hold the certificate of
  Kyverno's webhook. Kyverno created them itself, so Argo CD does not know them.

Switched on again, Kyverno uses all of this and brings the reports up to date.

### Remove only the signature policy

In two pull requests, in this order:

1. Remove `image-signature.yaml` from
   [`policies/kustomization.yaml`](../../gitops/platform/kyverno/policies/kustomization.yaml),
   and its comparison from `validate-policies.sh`. Argo CD deletes the policy.
2. Only then remove `ImageValidatingPolicy` from
   [`projects/platform.yaml`](../../gitops/platform/projects/platform.yaml).

One revert of both **leaves the policy in the cluster**: Argo CD no longer may manage that
kind, so it does not delete the policy, and every Application still says `Synced`. Look for
it, and delete it by hand:

```sh
kubectl --context k3d-orbit get imagevalidatingpolicies
```

```sh
kubectl --context k3d-orbit delete imagevalidatingpolicy orbit-image-signature
```
