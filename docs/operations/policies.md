# Policies

Every workload on the cluster has to follow Orbit's basic rules
([ADR-0010](../architecture/decisions/0010-policy-enforcement-with-kyverno.md),
[ADR-0023](../architecture/decisions/0023-policy-scope-and-failure-behaviour.md)).
Outside the platform's namespaces, **a workload that breaks one is refused**, also
while [Kyverno](https://kyverno.io), which the rules are written for, is stopped. In
the platform's namespaces a violation is reported and nothing is refused.

One more check asks who built an image: outside the platform's namespaces, a pod whose
Orbit image is **not signed by Orbit's workflow** is refused as well
([Image signatures](#image-signatures)). Only Kyverno can do this, so while it is stopped
new pods of the applications do not start, signed or not
([While Kyverno is stopped](#while-kyverno-is-stopped), with a gap).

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

An application that uses the Golden Path chart follows all of them. The signature of its
image is checked too, but only on the cluster.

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
refuses a pod with an image from `ghcr.io/azizmabrouki/` that has no valid signature of
Orbit's workflow `image.yaml` on `main`
([ADR-0024](../architecture/decisions/0024-keyless-image-signing.md),
[Signing](../deployment/ci.md#signing)).

- **Where**: outside the platform's namespaces, from the same `platform-namespaces.yaml`.
- **What**: new pods with their init containers, and two changes of a running pod: another
  image, and a debug container ([`kubectl debug`](#kubectl-debug)). A Deployment is not
  checked, only its pods. `git-sync` is not from Orbit's registry and not checked.
- **How**: for each of these, Kyverno's admission controller asks the registry for the
  image's digest and its signature, and Sigstore for the keys to verify it with.
- **The digest**: Kyverno adds the digest that it checked to the pod's image, as in
  `orbit-demo:65f57a8@sha256:...`. So the node runs exactly that image, even if somebody
  moves the tag. The Deployment keeps its tag, so Argo CD sees no difference.

A signature proves that Orbit's workflow built the image from `main`. It does **not** prove
which application the image is: the signature of every application names the same workflow.

[`orbit-image-digest`](../../gitops/platform/kyverno/policies/image-digest.yaml) covers for
a missing Kyverno. The API server applies it by itself, like the basic rules: a new pod's
Orbit images must have a digest. Kyverno adds the digest before this rule is applied, so an
image with only a tag is one that Kyverno has not seen. It looks at new pods only
([While Kyverno is stopped](#while-kyverno-is-stopped)).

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
`validate-policies.sh` name all of them, except a missing signature, which only the cluster
finds ([below](#when-the-signature-is-refused)).

| Rule in the message | What to change |
|---|---|
| `orbit-image-tag` | Name one version: `image.tag` in `env/<env>.yaml`, the Git commit the image was built from |
| `orbit-image-registry` | Let Orbit's workflow publish the image to `ghcr.io/azizmabrouki/` ([Publish an image](../developers/README.md#3-publish-an-image)), and name it in `image.repository` in `orbit.yaml` |
| `orbit-resources` | Set `resources.requests.cpu`, `resources.requests.memory` and `resources.limits.memory` on the container. The Golden Path chart does, for every [size](../../helm/orbit-app/README.md#sizes) |
| `orbit-probes` | Add `livenessProbe` and `readinessProbe`. The chart does |
| `orbit-security-context` | Set `securityContext.runAsNonRoot: true` on the pod, and remove `privileged`. The chart does. The image must name a numeric user other than 0 |

Of these rules, an application that uses the chart can only break the one about the
registry: the chart sets the rest, and its schema refuses a tag that is not a commit. If one
of the others appears for such an application, the chart is wrong and not the application.

### When the signature is refused

**Argo CD does not show the reason.** The Deployment is accepted, and only its new pod is
refused. The Deployment gives up after 10 minutes (`ProgressDeadlineExceeded`), and the pods
of the version before keep running. Argo CD takes the health from the Deployment, so the
Application is `Synced` and `Progressing`, and `Degraded` after those 10 minutes (602 s when
this was tried). The reason is an event of the ReplicaSet:

```sh
kubectl --context k3d-orbit -n <namespace> get events --field-selector reason=FailedCreate
```

```text
admission webhook "ivpol.validate.kyverno.svc-fail-finegrained-orbit-image-signature"
denied the request: Policy orbit-image-signature failed: Images from
ghcr.io/azizmabrouki/ must be signed by Orbit's image workflow on main. [...] image
"ghcr.io/azizmabrouki/orbit-demo:30aad4c@sha256:...", attestor "orbit": failed to verify
cosign signatures: no signatures found
```

The end of the message says what is wrong:

| The message has | Why | What to do |
|---|---|---|
| `no signatures found` | Orbit's workflow did not publish this image: it was pushed by hand, or it is from before signing | Use the tag of an image that CI published from `main` since signing began (`65f57a8` or newer) |
| `no matching attestations` | Another workflow or branch signed it | The same. Find out who pushed it |
| `failed to resolve digest`, `MANIFEST_UNKNOWN` | The tag does not exist | Check the tag |
| `failed to resolve digest`, `DENIED` | There is no such package. A private one should give the same answer (not tried) | Check the name, or make the package public |
| `failed to resolve digest` with another reason | Kyverno did not reach the registry | [Without a network](#without-a-network) |
| `failed to get imagedata` | One of these three, for an image that is written with a digest | The same |
| `does not have a digest` | A debug container for a pod that is older than this policy | [`kubectl debug`](#kubectl-debug) |
| `failed to initialize TUF client` | Kyverno did not reach Sigstore. This says nothing about the image, although the message calls it unsigned | [Without a network](#without-a-network) |
| `failed calling webhook "ivpol...` | Kyverno crashed or is starting | [While Kyverno is stopped](#while-kyverno-is-stopped) |
| `vpol-orbit-image-digest` | Kyverno is not there: scaled to 0, or not installed completely | The same |

An image cannot be signed later, and nobody signs one by hand. To check a tag before you
use it: [Verify an image by hand](../deployment/ci.md#verify-an-image-by-hand).

The Deployment tries again by itself, but waits longer each time, up to about a quarter of
an hour. So after a long failure, a pod can take that long to appear once the cause is gone.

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
[reported](#see-the-violations). To find why no new pod appears, look at the
[events](#when-the-signature-is-refused).

The signature is checked in the same way: a pod that runs already is not checked again,
also when its image has no signature. Its replacement is. Such a pod is not in the reports,
and it takes [no debug container](#kubectl-debug).

### `kubectl debug`

A debug container has to follow the rules about the image and the user, like any other,
and an Orbit image in it needs its signature. It needs no resources and no probes:
Kubernetes allows none. The images of the applications have no shell. This one has, and it
may be used:

```sh
kubectl --context k3d-orbit -n orbit-demo-dev debug -it <pod> --profile=general \
  --image=registry.k8s.io/git-sync/git-sync:v4.8.1 -- bash
```

It has `bash`, `curl` and `git`, but no `ps` and no DNS tools. A public image such as
`busybox` is refused, and so is `--profile=sysadmin`. A debug container stays in its pod
until the pod is replaced.

**A pod that is older than the signature policy takes no debug container**, whatever image
that has:

```text
Policy orbit-image-signature failed: image ghcr.io/azizmabrouki/orbit-demo:65f57a8 does
not have a digest
```

The policy wants a digest on every Orbit image of the pod. An old pod has only a tag, and
Kubernetes does not let a debug container change the pod's other images, so Kyverno cannot
add the digest. In a new pod it is there from the start, and the command above works. To see
which one you have:

```sh
kubectl --context k3d-orbit -n orbit-demo-dev get pods \
  -o custom-columns='POD:.metadata.name,IMAGE:.spec.containers[*].image'
```

Without `@sha256:` it is an old one. Replace it. The old pod runs until the new one is ready,
so it also keeps running if the new one is refused:

```sh
kubectl --context k3d-orbit -n orbit-demo-dev rollout restart deployment orbit-demo
```

What only the old pod shows is then gone, so read its logs first.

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

`fail` is a violation, and `error` means that Kyverno could not check. A pod without a
valid signature is not in the reports: it is refused, so it does not exist.

A new or changed object is checked within about half a minute, and every object again each
hour. So a pod that ends within about a minute, such as one of a Job, can be missing from
the reports. Argo CD does not show the reports: its defaults leave these kinds out, which
also keeps them out of its memory.

### Known violations

On 2026-12-29, all in the platform:

| Component | Rule | Missing |
|---|---|---|
| Argo CD's controller, ApplicationSet controller and Redis | `orbit-probes` | Liveness probe, or both |
| Alloy | `orbit-probes` | Liveness probe |
| Prometheus, container `config-reloader` | `orbit-probes` | Both probes |
| Kyverno's reports controller | `orbit-probes` | Both probes; its chart has no setting for them |
| Alloy | `orbit-security-context` | `runAsNonRoot` |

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

**It does not verify signatures**, so it needs neither the registry nor Sigstore, and an
outage there blocks no pull request. A pull request with an unsigned image is therefore
green, and the cluster refuses the pod. The script compares `orbit-image-signature`, as
Kustomize builds it, with its own copy. Any difference fails, so a change on purpose is made
in both places. The namespaces that are left out come from `platform-namespaces.yaml` in
both.

`orbit-image-digest` looks at pods after Kyverno has added the digests, so it is not
applied to the applications, which have tags. It has examples of its own:
[`image-digest.txt`](../../gitops/platform/kyverno/examples/image-digest.txt).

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

Kyverno checks the signatures of these pods too. The tags and digests in the examples are
partly made up, so some pods are refused for that and not for the rule that they are an
example of. The other kinds show the rules alone.

A stricter rule does not stop what already runs. Look at the
[reports](#see-the-violations) after the merge.

## What runs

Kyverno's own chart, in namespace `kyverno`, as the Argo CD Application
[`kyverno`](../../gitops/platform/kyverno/):

| Part | What it does |
|---|---|
| Admission controller | Checks a policy when it is created or changed, and generates the native ones. Checks the signatures of new pods, for which it asks the registry and Sigstore, and adds the digests |
| Reports controller | Checks the workloads against the basic rules, and writes the reports |

What refuses a workload that breaks a basic rule is neither of them, but the API server,
with one native `ValidatingAdmissionPolicy` and its binding for each rule and for
`orbit-image-digest`:

```sh
kubectl --context k3d-orbit get validatingadmissionpolicies,validatingadmissionpolicybindings
```

Orbit's are called `vpol-orbit-...`. Do not change them by hand: Kyverno puts them back.

For signatures the API server asks Kyverno, through two webhooks for pods. They leave out
`kyverno`, `kube-system` and the platform's namespaces, so no pod of the platform waits for
them:

```sh
kubectl --context k3d-orbit get mutatingwebhookconfigurations,validatingwebhookconfigurations -o json |
  jq '.items[].webhooks[]? | select(.name | startswith("ivpol")) | {name, namespaceSelector}'
```

The background and cleanup controllers are off: they create and delete objects, which
no rule of Orbit needs. Prometheus scrapes both parts while observability is on.
[Network rules](network.md) lists who may connect to them, and
[Memory baseline](memory-baseline.md) what they use.

## On a new cluster

One sync installs all of Kyverno, in this order: the CRDs, roles and Services, then the two
controllers, and once they are ready the policies. Until then nothing is checked and nothing
waits, and the applications do not wait either. So what
[ADR-0023](../architecture/decisions/0023-policy-scope-and-failure-behaviour.md) decides, that
the signature check fails closed while Kyverno is unavailable, does not hold before the
policies exist. This is a known gap, and whether to accept or to close it is an
[open question](../architecture/decisions/README.md#open-questions).

**The gap, on two new clusters of 2026-12-30.** On both, the five pods of the four
applications (`hello-orbit-dev`, `orbit-demo-dev`, two in `orbit-demo-prod`,
`orbit-portal-dev`) came first:

| | Pods created | Policies created | Unchecked for |
|---|---|---|---|
| First cluster, from its start | 2 min 41 s | 6 min 25 s | 3 min 44 s |
| Second cluster, from the start of the second run of `bootstrap.sh` | 2 min 13 s to 2 min 15 s | 5 min 14 s | 3 min |

In that time nothing checked a new pod, and these five ran unchecked until they were replaced.
A policy that arrives later does not stop them
([Workloads from before a rule](#workloads-from-before-a-rule)).

- **A broken basic rule shows** in the [reports](#see-the-violations) as soon as the policies
  exist, and CI has checked every application in this repository before.
- **A missing signature shows in neither.** CI verifies none, and the policy looks only at
  what is created or changed.
- **What shows an unchecked pod** is its image: the check of the signature adds the digest.
  This lists the pods of the applications that run without one. On the second cluster it
  listed exactly these five:

  ```sh
  kubectl --context k3d-orbit get pods -A -o json |
    jq -r '.items[] | select(any(.spec.containers[].image; startswith("ghcr.io/azizmabrouki/") and (contains("@sha256:") | not))) | "\(.metadata.namespace)/\(.metadata.name)"'
  ```

- **Replacing the pods closes the gap**: a new pod is checked, and refused if its image has
  no signature. With `kubectl rollout restart` on the Deployment the old pod runs until the
  new one is ready. On the second cluster the four Deployments took less than 25 s together. Afterwards
  the command listed nothing, and all five new pods had their digest.

**Why the applications do not wait today.** Each way to make them wait has a cost:

| Way | What speaks against it |
|---|---|
| Sync waves in `root`, with a health check for Applications | `root` then waits for Kyverno's health at every sync, not only at the first. While it waits it applies no new commit, so a Kyverno that breaks later holds back its own repair |
| The same, with a limit on the duration of a sync (`controller.sync.timeout.seconds`, off by default) | A repair commit waits until the limit ends the sync, so for up to the whole limit. The limit is one for all Applications and counts from the first attempt through every retry. A sync that it ends is not retried, and the same commit is not tried again. So it must be longer than the slowest first installation (Kyverno was ready 6 min 31 s after the start on 2026-12-30): too short, and a new cluster stops half-way until the next commit |
| The ApplicationSet inside the `kyverno` Application | `policy.enabled: false` deletes that Application, and could take every application with it |
| An object in each application of a kind that Kyverno installs | `root` does not wait, but the kinds exist before the policies, so this proves nothing |
| The same with a kind of Orbit's own, installed after the policies, and left out with `policy.enabled: false` | The only way without a wait in `root`: the applications fail at once and retry. It needs a kind that does nothing else, a wider permission in the project `applications` and more retries. From then on every sync of an application, also a rollback, needs this kind to exist. It proves that the policies were applied, not that they are in force |
| Progressive syncs of the ApplicationSet | They order the generated Applications among each other, not after a platform component |

A trial with a throwaway Application showed the first row on 2026-12-30. While its sync
waited for a component that never became healthy, a commit that repaired the component was
seen but not applied. It was applied within 6 s of ending the sync by hand. The trial also
showed that a sync ended by hand is not tried again without a new commit. The limit of the
second row was not tried: that it ends a sync in the same way is from the source of Argo CD
v3.6.4.

## While Kyverno is stopped

**The basic rules still hold**, and the platform keeps working: its own pods restart, Argo
CD syncs, and Kyverno itself can start. The API server applies the native policies by
itself.

**New pods of the applications do not start**, signed or not, because nobody can check the
signature ([ADR-0023](../architecture/decisions/0023-policy-scope-and-failure-behaviour.md)).
Pods that run already are not affected. How they are refused depends on how Kyverno stopped:

| Kyverno | What refuses a new pod | It comes back |
|---|---|---|
| Crashed or killed | Its webhooks stay, and fail closed: `failed calling webhook "ivpol...` | Kubernetes starts it again |
| Scaled to 0 | Kyverno removes its webhooks first, so nobody asks for a signature. `orbit-image-digest` refuses a new pod with an Orbit image that has only a tag, as every application's has | Argo CD sets the number of replicas back within seconds. Kyverno checks again after about half a minute |

The Deployments then start the missing pods by themselves
([When the signature is refused](#when-the-signature-is-refused)).

**An orderly stop and start of the node is the same case, for every application at once.**
`k3d cluster stop` deletes the pods, so the applications need new ones, and those wait for Kyverno.
On 2026-12-30 Kyverno was ready about 35 seconds after `k3d cluster start`. A new pod with a signed image was
last refused after 34 seconds and first accepted after 45, and all applications answered after
59 seconds, without a step by hand
([After a restart of the laptop](../deployment/local-setup.md#after-a-restart-of-the-laptop)).
After a hard stop the pods still exist, and their containers start again without waiting for Kyverno
([The node stops without warning](reliability.md#the-node-stops-without-warning)).

**A gap stays while Kyverno is scaled to 0.** `orbit-image-digest` looks only at new pods,
and only for a digest. So an Orbit image is accepted without a check of its signature in:

- a new pod, if the image is written with a digest,
- another image for a running pod (`kubectl set image pod/...`), with a tag too,
- a debug container (`kubectl debug`), with a tag too.

The rule leaves updates out because a pod from before it has a tag, and Kubernetes still has
to update that pod to release and delete it. Nothing in Orbit does any of the three: the
chart takes only a tag, and a Deployment replaces its pods instead of changing them. It takes
somebody who may scale Kyverno and change pods, and such a person could also remove the
policies. A pod that got in this way keeps running, and no report names it.

The reports stay as they were, and what happened in the meantime is checked when Kyverno is
back, except for signatures: a pod that exists is not checked for one.

Creating or changing a **policy** is refused as well. Kyverno checks policies through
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

### Without a network

Kyverno needs the registry each time and Sigstore after a start. What happens to a new pod
with a signed image:

| Not reachable | Kyverno kept running | Kyverno was restarted |
|---|---|---|
| The registry, or everything (the laptop is offline) | Refused with a tag, as every application has: Kyverno looks up its digest each time. Accepted with a digest whose signature it checked within the last hour | Refused |
| Only Sigstore | Accepted: Kyverno has the keys already | Refused |

The hour is Kyverno's default for `imageVerifyCacheTTLDuration`, which Orbit does not
change. Kyverno logs it when it starts (`setup image verify cache`, `ttl=1h0m0s`).

Kyverno does not affect pods that already run. The portal has another problem offline: its
`git-sync` container stops when it cannot reach GitHub, and the portal is
[away until it runs again](reliability.md#without-internet). So do not restart applications,
Kyverno or the cluster before you work offline. When the network is back, the Deployments
start their pods by themselves. A short failure of the name lookup has the same effect for
a moment.

[Without internet](reliability.md#without-internet) says what else stops working offline, what
shows it, and what to do before, during and after.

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

### Stop refusing unsigned images

Revert the pull request that made the policy refuse, and nothing else. Then
`orbit-image-digest` is gone, and `orbit-image-signature` only reports, as before.

### Remove the signature policy

In two pull requests, in this order:

1. Remove `image-signature.yaml` and `image-digest.yaml` from
   [`policies/kustomization.yaml`](../../gitops/platform/kyverno/policies/kustomization.yaml),
   and their checks from `validate-policies.sh`. Argo CD deletes the policies.
2. Only then remove `ImageValidatingPolicy` from
   [`projects/platform.yaml`](../../gitops/platform/projects/platform.yaml).

Both in one step **leaves the policy in the cluster, and it goes on refusing pods**: Argo CD
no longer may manage that kind, so it does not delete the policy, and every Application still
says `Synced`. Look for it, and delete it by hand:

```sh
kubectl --context k3d-orbit get imagevalidatingpolicies
```

```sh
kubectl --context k3d-orbit delete imagevalidatingpolicy orbit-image-signature
```
