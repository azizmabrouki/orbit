# Applications

Argo CD deploys every application in `gitops/apps/` through one
ApplicationSet. Nobody writes an application's Argo CD `Application` by
hand: adding an environment file deploys the environment, removing it
removes the workload
([ADR-0003](../architecture/decisions/0003-gitops-delivery-with-argo-cd.md)).

## How an application is deployed

```text
gitops/apps/<app>/orbit.yaml + env/<env>.yaml
  → ApplicationSet "apps" (argocd, rendered by the platform chart)
  → one Application per (app, env file): <app>-<env>
  → helm/orbit-app at the platform revision → namespace <app>-<env>
  → HTTPRoute <app>.<env>.<baseDomain> on Gateway orbit
```

- `gitops/apps/<app>/orbit.yaml` and `gitops/apps/<app>/env/<env>.yaml` are
  the values of the Golden Path chart, `helm/orbit-app`; its
  `values.schema.json` is the contract
  ([ADR-0002](../architecture/decisions/0002-developer-contract.md),
  [chart README](../../helm/orbit-app/README.md)).
- The ApplicationSet `apps` lives in
  `gitops/platform/apps/applicationset.yaml`. The platform chart renders it
  like the component Applications, so it reads the repository, the
  revision and the base domain from `gitops/platform/values.yaml`. The
  root Application owns it directly ([Bootstrap](bootstrap.md)).
- Its Git files generator lists `gitops/apps/*/env/*.yaml` at the platform
  revision and produces one Application per file. An environment exists
  exactly when its file exists.
- Each generated Application renders the chart from the same repository,
  at the same revision, so the chart and the manifests always come from
  one commit. A cluster pointed at a task branch deploys the applications
  from that branch too.

## The generated Application

For `gitops/apps/orbit-demo/env/dev.yaml`, the generator yields the
application `orbit-demo` (the directory under `gitops/apps/`) and the
environment `dev` (the file name without `.yaml`):

| Setting | Value |
|---|---|
| Name, namespace | `<app>-<env>` (`orbit-demo-dev`) in `argocd` |
| Labels | `orbit/app: <app>`, `orbit/environment: <env>` (read by the developer portal, [ADR-0007](../architecture/decisions/0007-developer-portal.md)) |
| Finalizer | `resources-finalizer.argocd.argoproj.io`: deleting the Application deletes its workload |
| Project | `applications`: see [What an application cannot do](#what-an-application-cannot-do) |
| Sources | 1. This repository at the platform revision, path `helm/orbit-app` (the chart). 2. The same repository and revision, directory `gitops/apps/<app>`, only the file `secrets/<env>.enc.yaml` (`recurse: true`, `include`): the environment's secrets, if it has any ([Application secrets](secrets.md#application-secrets)) |
| Helm release name | `<app>`: the chart names every resource after the application's `name` |
| Value files | `../../gitops/apps/<app>/orbit.yaml`, then `../../gitops/apps/<app>/env/<env>.yaml` (relative to the chart; the environment file wins) |
| Helm parameters | `environment=<env>`, `baseDomain=<baseDomain>`, `repoURL=<repoURL>`, `revision=<revision>` (as a string) |
| Destination | The local cluster, namespace `<app>-<env>`, created by Argo CD (`CreateNamespace=true`) |
| Sync | Automated, with prune and self-heal; on failure, 5 retries after 20, 40, 80, 160 and 180 s (`duration: 10s`, ×2, at most 3 min; [why the first is 20 s](bootstrap.md#the-order-on-a-new-cluster)) |

The environment, the base domain, and the repository and revision are set
by the platform; the last two are those of the platform itself
(`gitops/platform/values.yaml` and the root Application's revision) and
are read only by the chart's `gitSync` opt-in. Helm parameters take
precedence over value files, so a manifest that sets any of them cannot
change what is deployed; the schema documents each as "set by the
platform, never in orbit.yaml".

The ApplicationSet uses Go templates with `missingkey=error`: a wrong
variable makes it report `ErrorOccurred` and generate nothing, rather than
generate Applications with empty names.

## What an application cannot do

Every generated Application is in the Argo CD project `applications`
(`gitops/platform/projects/applications.yaml`). Argo CD refuses whatever the
project does not list, before it applies anything:

| | Allowed |
|---|---|
| Source | This repository only |
| Destination | This cluster, namespaces `*-dev` and `*-prod` |
| Cluster-wide kinds | `Namespace` only, named `*-dev` or `*-prod`: Argo CD needs it to create the namespace of a new environment |
| Namespaced kinds | Those of the Golden Path chart (Deployment, Service, ServiceAccount, HTTPRoute, ServiceMonitor, NetworkPolicy) and SopsSecret; ReplicaSet and Pod only for the resource tree (below) |

So neither a manifest in `gitops/apps/` nor a change to the chart can create a
Role, a RoleBinding, a ClusterRole, a plain Secret or an Argo CD Application, or
write to a namespace such as `argocd` or `monitoring`.

- The project covers all applications together. It does not separate one from
  another: that comes from the ApplicationSet, which sets the namespace, and from
  the chart, which never names one.
- It limits what Argo CD applies, not what a pod does once it runs.
- **ReplicaSet and Pod are listed for Argo CD's UI**, not for applications to
  ship. Argo CD leaves every kind that a project does not list out of the
  resource tree, so without them a Deployment's pods, their logs and their events
  would not be visible. The chart renders neither. For the same reason, the Secret
  that a SopsSecret creates does not appear under its application: Secret stays
  out.

What to change with it, in the same pull request:

| Change | In `projects/applications.yaml` |
|---|---|
| The chart renders a new kind | Add it to `namespaceResourceWhitelist`. If it grants rights or is cluster-wide, it belongs in `gitops/platform/` instead |
| A new environment name | Add its pattern to `destinations` and to `clusterResourceWhitelist` |

`validate-platform.sh` fails if one is missing. The platform's own projects are in
[Bootstrap](bootstrap.md#projects).

## Namespaces and hostnames

| Item | Pattern | orbit-demo in dev |
|---|---|---|
| Namespace | `<app>-<env>` ([ADR-0004](../architecture/decisions/0004-environments-and-promotion.md)) | `orbit-demo-dev` |
| Resource names | `<name>` from `orbit.yaml` | `orbit-demo` |
| Hostname, when `route.enabled` | `<name>.<env>.<baseDomain>` ([ADR-0005](../architecture/decisions/0005-gateway-api-with-traefik.md)) | `orbit-demo.dev.localhost` |

`baseDomain` is set once, in `gitops/platform/values.yaml`
(`baseDomain: localhost`). The ApplicationSet passes it to every
application; changing that line moves every hostname (and `PORTAL_HOST` in
`gitops/apps/orbit-portal/env/` must follow it). `localhost` needs no
DNS on the local machine ([Local setup](local-setup.md)).

The directory name under `gitops/apps/` and the `name` in `orbit.yaml`
should be the same: the directory names the Application, the namespace and
the Helm release; `name` names the resources and the hostname.

## NetworkPolicy

The chart denies all ingress to every pod in an application's namespace, with the
NetworkPolicy `default-deny-ingress`. A second one, named after the application, lets
in what the application's own pods need:

- from namespace `traefik`, to the application port only, when
  `route.enabled` is true: the Gateway's traffic;
- from namespace `monitoring`, to the metrics port only, when
  `metrics.enabled` is true: [Prometheus](../operations/observability.md)
  ([ADR-0017](../architecture/decisions/0017-separate-metrics-port.md)).

Other pods, including pods in other application namespaces and in the
application's own namespace, cannot connect. `/metrics` is never routed
through the Gateway, and only `monitoring` can reach the metrics port.
Kubelet probes keep working. Egress is not restricted. Nobody can connect to a pod
that is started in the namespace by hand, and `orbit.yaml` has no key to change any
of this. The rules are in the
[chart README](../../helm/orbit-app/README.md#networkpolicy), the platform's own in
[Network rules](../operations/network.md).

## Opt-ins: Git copy and Kubernetes API access

Two values in `orbit.yaml`, both off by default, serve an application that
reads the platform itself, such as the developer portal
([ADR-0020](../architecture/decisions/0020-deployed-portal-data-sources.md)).
An application that does not set them renders exactly as before.

| Value | What it adds |
|---|---|
| `gitSync.enabled: true` | A git-sync sidecar that clones the platform's repository, at the platform's revision, about every 60 s, shallow and without a credential. The application reads it read-only in the directory named by `ORBIT_REPO_DIR` (`/git/root/repo`), which exists once the first clone completes. The repository and revision come from the ApplicationSet's `repoURL` and `revision` parameters, never from `orbit.yaml`. |
| `kubernetesApi.enabled: true` | A short-lived service account token mounted in the pod (`automountServiceAccountToken: true` on the pod; the ServiceAccount keeps `false`). It grants nothing by itself. |

Details, resources and measurements are in the
[chart README](../../helm/orbit-app/README.md#opt-ins).

### Kubernetes API access

The chart never creates a Role or RoleBinding, and `orbit.yaml` has no key
for one. A permission is a **platform change**: a Role and RoleBinding in
`gitops/platform/`, applied by the root Application, reviewed like any
other platform pull request. An application cannot grant itself access: its
[project](#what-an-application-cannot-do) allows no Role and no RoleBinding.

The one grant today is `gitops/platform/portal-access/`, a component
Application like the others:

| Object | Namespace | Grants |
|---|---|---|
| Role `orbit-applications-reader` | `argocd` | `get`, `list`, `watch` on `applications.argoproj.io`, nothing else |
| RoleBinding `orbit-portal-dev` | `argocd` | That Role to the ServiceAccount `orbit-portal` in `orbit-portal-dev` |

A new environment of the portal needs its own RoleBinding there. The
component Application has the resources finalizer: removing the directory
revokes the grant. Check what an account may do:

```sh
kubectl auth can-i list applications.argoproj.io -n argocd \
  --as=system:serviceaccount:orbit-portal-dev:orbit-portal   # yes
kubectl auth can-i create applications.argoproj.io -n argocd \
  --as=system:serviceaccount:orbit-portal-dev:orbit-portal   # no
kubectl auth can-i get secrets -n argocd \
  --as=system:serviceaccount:orbit-portal-dev:orbit-portal   # no
```

## Onboarding an application

An application is added by a pull request, opened from the portal or written
by hand.

### From the portal

For an application whose image Orbit's workflow has already published, and so
signed: open the portal (`http://orbit-portal.dev.localhost/`), choose
**Create application** and fill in the form. The portal opens a pull request with `orbit.yaml` and
`env/dev.yaml`, and shows its link. CI checks it, a person merges it, and
Argo CD deploys the application to dev.

The form covers the name, team, image, tag, port, size and route. What it
leaves out:

- **No image workflow.** The portal's GitHub App may not change workflows, so
  new builds do not update the dev tag by themselves. Until a workflow is
  added ([CI](ci.md#adding-an-application)), change `image.tag` in
  `env/dev.yaml` with a pull request.
- **No check of the image.** If it does not exist, is not public or is not
  signed by Orbit's workflow, the pull request still passes CI. After the
  merge the cluster refuses the pods, so there are none
  ([Policies](../operations/policies.md#when-the-signature-is-refused)).
- Prod, secrets, `env` and the opt-ins: add them by hand, before or after the
  merge.

The rules and the answers are in the
[portal's README](../../apps/orbit-portal/README.md#creating-an-application).

### By hand

New code in this repository takes two pull requests, because the manifests
name an image that exists only after the first one is merged. For a public
image that Orbit's workflow has already published from `main`, and so signed,
only the second is needed.

**First, the code**: `apps/<app>/` with its `Dockerfile`, its image workflow,
and its entries in `ci.yaml` and `dependabot.yml`
(see [CI](ci.md#adding-an-application)). After the merge, the workflow
publishes `ghcr.io/azizmabrouki/<app>:<tag>` and deploys nothing. Make the
new GHCR package public: it starts private, and the cluster pulls without
credentials.

**Then, the manifests**:

1. `gitops/apps/<app>/orbit.yaml`. If the application has an image workflow,
   `image.repository` is the one the workflow publishes to.
2. `gitops/apps/<app>/env/dev.yaml` (and `env/prod.yaml` when it should run
   in prod), each with a quoted `image.tag` that exists in the registry.
3. If the application needs secrets: their names in `orbit.yaml`
   (`secrets.keys`), and for each environment file an encrypted
   `gitops/apps/<app>/secrets/<env>.enc.yaml` holding every one of them.
   See [Application secrets](secrets.md#application-secrets).

### Checks and deployment

Either way, CI renders every manifest against the chart (`validate-apps.sh`), with the
same platform values Argo CD passes, and checks that each environment's
secret file holds every declared secret (`validate-apps.sh`) and is a valid
encrypted SopsSecret (`validate-secrets.sh`). `validate-apps.sh` also checks
that a Go application's tests run in CI, and that `image.repository` is the
one its image workflow publishes to
([CI](ci.md#application-validation)). After the merge, the ApplicationSet
generates `<app>-dev` within Argo CD's Git polling interval (about
3 minutes), and Argo CD creates the namespace and deploys the workload. No
command is run.

## What a dev-tag merge does

When an application's code changes on `main`, CI builds and publishes its
image and opens a pull request that sets the new tag in
`gitops/apps/<app>/env/dev.yaml`; it merges itself once the checks pass
([CI](ci.md),
[ADR-0014](../architecture/decisions/0014-dev-tag-updates-through-auto-merged-pull-requests.md)).
Argo CD sees the new commit on its next poll and rolls the dev Deployment
to the new image (one new pod first, then the old one stops:
`maxUnavailable: 0`). Prod is unchanged: its tag moves only through a
promotion pull request.

## Promote to prod and roll back

Promotion and rollback are both pull requests. A person merges them, and
the merge is the approval
([ADR-0004](../architecture/decisions/0004-environments-and-promotion.md)).
No command is run against the cluster.

**Promote.** A promotion changes one line, `image.tag` in
`gitops/apps/<app>/env/prod.yaml`, to the tag in `env/dev.yaml`. Prod then
runs the image that dev already runs; nothing is rebuilt. Open the pull
request in one of two ways:

- **From the portal** (`http://orbit-portal.dev.localhost/`): choose **Promote
  to prod** on the application's card, check the two tags, then **Open pull
  request**. The card shows its link. The button is there when dev and prod have
  different tags. Each application has one open promotion at a time: after
  closing one without merging, delete its branch, `portal/promote/<app>`
  ([portal's README](../../apps/orbit-portal/README.md#promoting-to-prod)).
- **By hand**: change the line and open the pull request yourself. The first
  `env/prod.yaml` of an application is always added this way.

Before merging, check that dev is healthy on that tag. The status in the portal
and in the pull request can be a few minutes older than the tag.

**Roll back.** Press **Revert** on the merged promotion pull request, then
merge the pull request GitHub opens. It restores the previous tag, whose
image is still in the registry. Dev is not affected.

A tag from before images were signed cannot be restored: the cluster refuses its new pods,
and the pods of the current version keep running
([Policies](../operations/policies.md#when-the-signature-is-refused)). The first signed tag
of orbit-demo and orbit-portal is `65f57a8`.

Do not revert the pull request that first added `env/prod.yaml`: there is no
previous tag to restore, and removing the file removes prod, its workload
included ([Offboarding](#offboarding)). To change what prod runs then, set
another tag in `env/prod.yaml` with a pull request.

**Verify** after each merge, once Argo CD has polled Git (about 3 minutes):

```sh
kubectl --context k3d-orbit -n argocd get application <app>-prod
curl -s http://<app>.prod.localhost/
```

The Application is `Synced` and `Healthy`. For orbit-demo, the `version`
field of the response is the tag in `env/prod.yaml`. Until the poll, the
Application still reports `Synced` for the old commit, so check the version
as well as the status.

## Offboarding

Removing a file removes what it deployed, in a pull request like
onboarding:

- remove `gitops/apps/<app>/env/<env>.yaml` to remove one environment
  (and its `secrets/<env>.enc.yaml`, which CI rejects without the
  environment);
- remove `gitops/apps/<app>/` to remove the application everywhere.

The ApplicationSet then deletes the Application `<app>-<env>`. Its
finalizer makes Argo CD delete the workload's resources first (Deployment,
Service, HTTPRoute, NetworkPolicies, ServiceAccount, and the SopsSecret, whose
Secret the operator then deletes), then the Application itself. The **namespace stays**: Argo CD does not delete namespaces it
created. It is empty and harmless; delete it by hand if it is not coming
back:

```sh
kubectl --context k3d-orbit delete namespace <app>-<env>
```

Restoring the file redeploys the environment into the same namespace.

## Deleting the ApplicationSet

The ApplicationSet owns every generated Application, and each generated
Application carries the `resources-finalizer` (for offboarding, above). So
deleting the ApplicationSet with the default cascade deletes every
generated Application, and each one's finalizer deletes its workload: every
application in every environment goes down.

A change in Git never does that. The ApplicationSet carries the annotation
`argocd.argoproj.io/sync-options: Prune=false`, so `root` never prunes it.
If `gitops/platform/apps/applicationset.yaml` is removed or renamed, or its
`metadata.name` changes, `root` shows the old ApplicationSet as `OutOfSync`
(it would need pruning, which the annotation skips) and the ApplicationSet,
its Applications and their workloads keep running. Restoring the file
makes `root` `Synced` again; a renamed ApplicationSet runs next to the old
one until the old one is removed by hand.

Deleting the ApplicationSet is therefore a deliberate manual step. To
delete or re-create it without touching the workloads, orphan its
Applications:

```sh
kubectl --context k3d-orbit -n argocd delete applicationset apps --cascade=orphan
```

The Applications keep running and keep syncing. If the file is still in
Git, `root` re-creates the ApplicationSet within seconds (self-heal), and
the controller takes the existing Applications back.

`kubectl delete applicationset apps` without `--cascade=orphan` deletes
every generated Application and its workload. If the file is still in Git,
`root` then re-creates everything with new pods: a short outage of every
application, not a no-op.

## Checking it

```sh
kubectl --context k3d-orbit -n argocd get applicationsets,applications
kubectl --context k3d-orbit -n argocd get applicationset apps \
  -o jsonpath='{range .status.conditions[*]}{.type}={.status} {.message}{"\n"}{end}'
kubectl --context k3d-orbit -n argocd get application orbit-demo-dev -o yaml
kubectl --context k3d-orbit get pods,svc,httproute,networkpolicy -n orbit-demo-dev
kubectl --context k3d-orbit -n orbit-system get gateway orbit \
  -o jsonpath='{range .status.listeners[*]}{.name}: {.attachedRoutes}{"\n"}{end}'
```

A healthy ApplicationSet reports `ResourcesUpToDate=True` and
`ParametersGenerated=True`, and `ErrorOccurred=False`. Each generated
Application is `Synced` and `Healthy`. Each HTTPRoute reports
`Accepted=True` and `ResolvedRefs=True` for the Gateway `orbit`.

From the host:

```sh
curl -s -w ' %{http_code}\n' http://orbit-demo.dev.localhost/
curl -s -w ' %{http_code}\n' http://orbit-demo.prod.localhost/
curl -s -o /dev/null -w '%{http_code}\n' http://orbit-demo.dev.localhost/metrics
```

The first two answer `200` with the environment's message; `/metrics`
answers `404`, because the route only reaches the application port.

The NetworkPolicy, from a throwaway pod outside the application's
namespace, in `kube-system` because the
[policies](../operations/policies.md#where-they-apply) refuse a public image
elsewhere. K3s's network policy controller rejects the connection rather
than dropping it, so `wget` fails at once with `Connection refused`:

```sh
kubectl --context k3d-orbit -n kube-system run np-test --rm -i --restart=Never \
  --image=busybox:1.37 -- wget -T 3 -qO- http://orbit-demo.orbit-demo-dev
```

## Troubleshooting

| Symptom | Likely cause | Fix |
|---|---|---|
| No `<app>-<env>` Application; ApplicationSet `ErrorOccurred=True` | A template error, for example a wrong path variable with `missingkey=error` | Read the condition's message; fix `applicationset.yaml` in Git |
| No Application for a new app or environment; ApplicationSet up to date | The file does not match `gitops/apps/*/env/*.yaml` (wrong directory or extension), or Argo CD has not polled yet | Check the path; wait about 3 minutes |
| Application `ComparisonError` mentioning a values file | `orbit.yaml` or the env file is missing, or the revision does not exist | Restore the file, or push the branch |
| Application `ComparisonError` from the schema (`values don't meet the specifications of the schema`) | The manifest breaks the contract | Run `validate-apps.sh` and fix the manifest |
| Sync fails with `resource <group>:<kind> is not permitted in project applications` | The chart renders a kind that the project does not list | See [What an application cannot do](#what-an-application-cannot-do) |
| Application `InvalidSpecError`: `do not match any of the allowed destinations in project 'applications'` | The environment is not `dev` or `prod` | The same |
| Sync fails with `ValidatingAdmissionPolicy 'vpol-orbit-...' denied request` | The workload breaks one of Orbit's basic rules | Do what the message says; see [Policies](../operations/policies.md#when-a-workload-is-refused) |
| A new pod is missing, although the Application is `Synced`. It is `Progressing`, and `Degraded` after 10 minutes | The cluster refused the pod: the tag does not exist, the package is private, or Orbit's workflow did not sign the image. Argo CD does not show the reason | `kubectl --context k3d-orbit -n <app>-<env> get events --field-selector reason=FailedCreate`; see [Policies](../operations/policies.md#when-the-signature-is-refused) |
| A new pod is in `CrashLoopBackOff`, and the old one still serves. The Application is `Progressing`, and `Degraded` after 10 minutes | The application stops at its start, for example because of an invalid value in `env` that CI cannot know | Read its log: `kubectl --context k3d-orbit -n <app>-<env> logs <pod> --previous`. Then revert the pull request; see [Reliability](../operations/reliability.md#a-bad-change-through-git) |
| Pods `ImagePullBackOff` | The node cannot pull an image that Kyverno found when the pod was created: no network, or the image was deleted or made private since. A wrong tag gives no pod at all (the row above) | Read the pod's events; check the network and the GHCR package |
| Route returns `404` | The HTTPRoute is missing (`route.enabled` false), not attached (`Accepted=False`), or the hostname differs | Check the route's `status.parents`; see [Gateway](gateway.md#what-returns-404-and-why) |
| Route returns `502` or `504` while pods are Ready | The NetworkPolicy does not admit Traefik: wrong namespace label or port name | Check the policy against the [chart README](../../helm/orbit-app/README.md#networkpolicy) |
| Pods never become Ready | Probes fail: the application does not answer `/readyz` on `PORT` | Check the pod's events and logs |
| `/metrics` answers `200` through the hostname | The image serves `/metrics` on the application port, which predates the separate metrics port ([ADR-0017](../architecture/decisions/0017-separate-metrics-port.md)) | Deploy an image that serves it on `METRICS_PORT` |
| `root` `OutOfSync`, its ApplicationSet `apps` requires pruning; the sync succeeds with `PruneSkipped` for `apps` | `gitops/platform/apps/applicationset.yaml` was removed or renamed, or its `metadata.name` changed; the annotation `Prune=false` keeps the old ApplicationSet and every application running | Restore the file in Git; to remove the ApplicationSet on purpose, see [Deleting the ApplicationSet](#deleting-the-applicationset) |
| Namespace left after offboarding | Expected: Argo CD does not delete namespaces it created | Delete it by hand if it is not coming back |
