# Bootstrap

One script turns a machine with the [prerequisites](local-setup.md)
installed into a cluster where Argo CD runs and manages Orbit's platform
from Git
([ADR-0003](../architecture/decisions/0003-gitops-delivery-with-argo-cd.md)):

```sh
infrastructure/scripts/bootstrap.sh
```

After it, nothing in the cluster is changed by hand. Every platform
component is a directory under `gitops/platform/`, added or changed through
a pull request.

## What the script does

In this order:

1. Checks the prerequisites it uses (`docker`, `k3d`, `kubectl`, `helm`,
   `age`).
2. Checks the age key file (`SOPS_AGE_KEY_FILE`, default
   `~/.config/sops/age/keys.txt`): it must exist, be readable, and
   `age-keygen -y` of it must give the recipient in `.sops.yaml`.
   Otherwise the script stops here, before creating anything; it never
   creates a key. See [Secrets](secrets.md#what-bootstrap-does-with-the-key).
3. Creates the k3d cluster with `cluster-create.sh`, or leaves the existing
   one as it is.
4. Applies namespace `sops-secrets-operator` and the Secret `sops-age-key`
   (key `keys.txt`) from the key file, with server-side apply. This Secret
   is the one cluster object that does not come from Git
   ([ADR-0006](../architecture/decisions/0006-secrets-with-sops-and-age.md)).
   The key reaches the API server through a pipe; it is never printed or
   passed as an argument.
5. Installs Argo CD with Helm, **once**: release `argocd` in namespace
   `argocd`, from the upstream `argo-cd` chart
   (`https://argoproj.github.io/argo-helm`), with Orbit's values file
   `gitops/platform/argocd/values.yaml`. The chart version is read from
   `gitops/platform/argocd/application.yaml`, the only place it is written
   ([ADR-0015](../architecture/decisions/0015-upstream-charts-and-images-for-platform-components.md)).
   If the release already exists, the script says so and does not upgrade
   it.
6. Waits until every Argo CD deployment and statefulset has rolled out.
7. Applies the root Application, `gitops/bootstrap/root.yaml`, at the Git
   revision given by `ORBIT_GIT_REVISION` (default `main`).
8. Waits until `root` and `argocd` are `Synced` and `Healthy` at that
   revision, then until every ApplicationSet reports
   `ResourcesUpToDate=True` (its Applications are generated), then until
   every Application in the `argocd` namespace, generated ones included,
   is `Synced` and `Healthy`. This includes `sops-secrets-operator`, which
   is `Healthy` only once the platform check secret is decrypted, so a key
   that cannot decrypt Git's secrets fails here.
9. Prints how to reach the Argo CD UI and read the initial admin password.

Every `kubectl` and `helm` call names the context `k3d-orbit`, so the script
never acts on another cluster.

From then on Argo CD reads the repository and applies it:

```text
root (gitops/bootstrap/root.yaml, applied by bootstrap.sh)
  └─ gitops/platform/  (small Helm chart: one Application per component)
       ├─ argocd       (gitops/platform/argocd/: Argo CD manages itself)
       ├─ gateway-api  (gitops/platform/gateway-api/: Gateway API CRDs)
       ├─ traefik      (gitops/platform/traefik/: the Gateway API implementation)
       ├─ gateway      (gitops/platform/gateway/: the shared Gateway "orbit")
       ├─ sops-secrets-operator  (gitops/platform/sops-secrets-operator/:
       │                          decrypts SopsSecrets; see Secrets)
       ├─ portal-access  (gitops/platform/portal-access/: the portal's
       │                  read-only Role on Argo CD Applications; see
       │                  Applications, "Kubernetes API access")
       ├─ kube-prometheus-stack  (gitops/platform/kube-prometheus-stack/:
       │                          Prometheus and Grafana; only while
       │                          observability.enabled; see Observability)
       ├─ loki         (gitops/platform/loki/: stores the logs; only while
       │                observability.enabled)
       ├─ alloy        (gitops/platform/alloy/: collects the logs; only while
       │                observability.enabled)
       ├─ kyverno      (gitops/platform/kyverno/: refuses workloads that break
       │                a basic rule, and images without Orbit's signature;
       │                only while policy.enabled; see Policies)
       ├─ projects     (gitops/platform/projects/: what each Application may
       │                create, and where; see Projects)
       └─ ApplicationSet apps  (gitops/platform/apps/: one Application per
            │                   gitops/apps/<app>/env/<env>.yaml)
            ├─ hello-orbit-dev   (helm/orbit-app → namespace hello-orbit-dev)
            ├─ orbit-demo-dev    (helm/orbit-app → namespace orbit-demo-dev)
            ├─ orbit-demo-prod   (helm/orbit-app → namespace orbit-demo-prod)
            └─ orbit-portal-dev  (helm/orbit-app → namespace orbit-portal-dev)
```

`gateway-api`, `traefik` and `gateway` make up the routing layer; see
[Gateway](gateway.md). The ApplicationSet deploys the applications; see
[Applications](applications.md). `kyverno` refuses what breaks a
basic rule and images without Orbit's signature, except in the platform's
namespaces; see
[Policies](../operations/policies.md). On a
new cluster they sync in any order, and one that needs another's CRDs tries
again until they exist: see [The order on a new cluster](#the-order-on-a-new-cluster).

`gitops/platform/templates/applications.yaml` renders every
`gitops/platform/<component>/application.yaml` and
`gitops/platform/<component>/applicationset.yaml` through Helm's `tpl`,
filling in the repository URL, the revision and the base domain from
`gitops/platform/values.yaml`. Adding a platform component means adding a
directory with its `application.yaml` and values file, and to
[its project](#projects) what that does not allow yet; the template does
not change. An ApplicationSet's own `{{ ... }}` expressions are escaped in
its file so that `tpl` leaves them for Argo CD (see the comment at the top
of `gitops/platform/apps/applicationset.yaml`).

| Setting | Default | Meaning |
|---|---|---|
| `ORBIT_GIT_REVISION` | `main` | Branch, tag or commit the whole platform is synced from. Letters, digits, `.`, `_`, `/` and `-` only. |
| `SOPS_AGE_KEY_FILE` | `${XDG_CONFIG_HOME:-$HOME/.config}/sops/age/keys.txt` | The age key file. Must match the recipient in `.sops.yaml`. |
| `ORBIT_BOOTSTRAP_TIMEOUT` | `600` | Seconds to wait for Argo CD's install, for the ApplicationSets to be up to date and for the Applications to be `Synced` and `Healthy`. |

### How long it takes

From no cluster to every Application `Synced` and `Healthy`, on the reference host. A new
cluster has no images, so this includes downloading them (1.4 GB with 14 Applications),
and the time depends on the connection.

| | 2026-12-29, 14 Applications | 2026-12-30, 15 Applications with Kyverno, slower downloads | 2026-12-30, after the change below, in two runs |
|---|---|---|---|
| Cluster created, node and `kube-system` ready | 41 s | 41 s | Not in this column: the first run gave up here |
| Age key Secret, `helm install` of Argo CD and rollout | 49 s | 70 s | 92 s |
| Every Application but `kube-prometheus-stack` healthy | 137 s | 5 min 25 s | 4 min 48 s |
| **Everything healthy** | **3 min 55 s** from the start | **14 min 28 s** from the start | **6 min 47 s from the start of the second run** |
| `bootstrap.sh` | Succeeded | **Gave up after its 600 s**, 2 min 33 s too early | First run: gave up after 238 s. Second run: succeeded after 410 s |

**The third column is not a time from no cluster, and the two runs do not add up to one.** It
leaves out the creation of the cluster and the download of the three `kube-system` images, which
the first run started, and the 4 min 52 s between the end of the first run and the start of the
second: see [When the cluster's own images are slow](#when-the-clusters-own-images-are-slow).

Nobody did anything by hand in the first two installations. In the second one the time went
into one Application that waited in vain. What happened:

1. `kube-prometheus-stack` applied Grafana's encrypted account (a SopsSecret) one to three
   seconds before the CRD of that kind existed. `sops-secrets-operator` installs it at the
   same time, and which of the two is first is chance.
2. The Application had the sync option `SkipDryRunOnMissingResource=true`. With it Argo CD
   went on without the object and waited for Grafana, which cannot start without its
   account (`CreateContainerConfigError`, `secret "grafana-admin" not found`). Argo CD
   applies the missing object only when it tries again, and it tries again only after this
   wait has failed.
3. Grafana's Deployment failed after its 10 minutes (`progressDeadlineSeconds`). Then the
   retry created the account, Grafana started, and after it Prometheus.

The option has been removed since. Without it the sync fails at once and tries again after
20 s ([The order on a new cluster](#the-order-on-a-new-cluster)). The third column is the
first new cluster without it:

- **Seven Applications were too early for a CRD. Each failed at once and succeeded at its
  first retry**: `gateway`, `traefik`, `kube-prometheus-stack` and the four generated ones.
  For three of them the SopsSecret kind was missing too: `orbit-demo-dev`, `orbit-demo-prod`
  and `orbit-portal-dev`. Argo CD planned each retry 20 s after the failure and started it
  after 24 to 26 s (its controller's log). No Application needed a second one.
- **Nothing waited for Grafana's account.** It was created 1 s after Grafana's
  Deployment. What the sync waited for was Grafana's image (500 MB, 3 min 13 s).
- **One thing did not occur**: `kube-prometheus-stack` being too early for the SopsSecret kind,
  which caused the long wait in the second column. That CRD was there 9 s before its first
  failure, and only the HTTPRoute kind was missing. **So this run does not prove the fix for the
  case that caused the long wait.** It shows only that this Application recovers when the
  HTTPRoute kind is missing, and that three others recover when both kinds are.

The Applications became healthy in this order. The first two columns count from the start, the
third from the start of the second run:

| Application | 2026-12-29 | 2026-12-30 | 2026-12-30, second run | What it waited for |
|---|---|---|---|---|
| `root`, `portal-access` | 93, 96 s | 121, 124 s | 101, 103 s | |
| `argocd` | 126 s | 172 s | 132 s | Its hook Job |
| `gateway-api` | 130 s | 172 s | 159 s | Its CRDs |
| `sops-secrets-operator` | 127 s | 283 s | 149 s | Its image |
| `alloy` | 158 s | 199 s | 196 s | Its image |
| `gateway`, `hello-orbit-dev`, `orbit-demo-dev`, `orbit-demo-prod` | 184 s | 322 s | 187 s | One retry, then Traefik's and their own image |
| `traefik` | 194 s | 334 s | 199 s | One retry, then its image |
| `orbit-portal-dev` | 197 s | 364 s | 302 s | One retry, then its two images |
| `kyverno` | | 391 s | 316 s | Its images, and then its policies |
| `loki` | 227 s | 436 s | 380 s | Its volume, its image (the first download failed in the second column), its readiness check |
| `kube-prometheus-stack` | 234 s | 868 s | 407 s | Grafana, then Prometheus, which starts only when the rest of the chart is healthy. One retry in the third column |

- **The applications start before the policies**: with Kyverno, their pods were created
  3 min 44 s before its policies existed in the second column, and 3 min in the third, so
  nothing had checked them. See [Policies](../operations/policies.md#on-a-new-cluster).
- The cluster needed 5.6 GiB of disk space with 14 Applications.

### When the cluster's own images are slow

`cluster-create.sh`, which `bootstrap.sh` calls to create the cluster, has a limit of its own,
apart from the 600 s: 180 s for each `kube-system` deployment (`ORBIT_CREATE_TIMEOUT`). A single
slow image is enough to exceed it. On 2026-12-30 `rancher/local-path-provisioner`, 15 MB, took
8 minutes, while the two other images took 10 and 24 s. `bootstrap.sh` ended with
`error: timed out waiting for the condition`, before it had installed Argo CD.

The script gives the same error for every reason why a `kube-system` deployment is not ready. A
slow download is the most likely one, and the only one seen so far. So look at the pods and
their events first:

```sh
kubectl --context k3d-orbit -n kube-system get pods
kubectl --context k3d-orbit -n kube-system get events --sort-by=.lastTimestamp
```

| What you see | What it means | What to do |
|---|---|---|
| `ContainerCreating`, and the pod's last event is `Pulling` | The image is still downloading | Wait. The node goes on by itself, and the cluster need not be deleted |
| `ErrImagePull` or `ImagePullBackOff` | The node cannot get the image: no network, or the registry refuses | The event has the reason. Fix the connection; Kubernetes tries again by itself |
| `CrashLoopBackOff` or `Error` | The container starts and fails | `kubectl --context k3d-orbit -n kube-system logs <pod>` |

When all three pods are `Running` and ready, run `bootstrap.sh` again. It finds the
cluster, does not create it again and goes on with the age key Secret and Argo CD. That is how
the third column above came about. Do wait for the pods: `cluster-create.sh` does not check them
in a cluster that exists already, and Prometheus and Loki get their volumes from
`local-path-provisioner`.

**If the pods never become ready**, although the cause in the events is fixed, delete the cluster
as the last step (`cluster-delete.sh`) and run `bootstrap.sh`. That downloads every image again.
Everything in the cluster is lost: the stored logs and metrics, and Argo CD's admin password. A
cluster that never got as far as Argo CD has none of these. What is in Git and the age key file
on the host stay.

### The order on a new cluster

`root` creates all Applications at once and does not wait for them. An Application whose
objects are of a kind that another one installs can therefore be too early. Its sync then
**fails at once, changes nothing, and is tried again** after 20, 40, 80 and 160 s, and then
every 3 minutes. (`duration: 10s` in the Application does not give a first wait of 10 s:
Argo CD v3.6.4 counts the retry before it computes the wait.) A generated application stops
after 5 retries, about 8 minutes after its first failure, and a platform component after 10,
about 23 minutes. After that Argo CD tries again only with a new commit or a sync by hand:
see [When Argo CD has stopped trying](#when-argo-cd-has-stopped-trying).

| Application | Needs the kind | From |
|---|---|---|
| `kube-prometheus-stack` | SopsSecret, HTTPRoute | `sops-secrets-operator`, `gateway-api` |
| `gateway` | Gateway | `gateway-api` |
| `traefik` | GatewayClass | `gateway-api` |
| The generated applications | HTTPRoute, and SopsSecret if they have secrets | `gateway-api`, `sops-secrets-operator` |

The generated applications' ServiceMonitor is not in the table: the chart leaves it out
while the kind does not exist. `kyverno` and `sops-secrets-operator` use kinds from their
own CRDs. Argo CD finds a CRD that is in the same sync and applies it first, so they need no
retry: on the new cluster of 2026-12-30 both succeeded at the first attempt. Argo CD waits only
3 s for a CRD to be ready, so a failed first attempt stays possible, and the retry recovers.

**Do not set `SkipDryRunOnMissingResource=true`.** With it, the sync goes on without the
object of the missing kind. If the Application has more than one sync wave, Argo CD then
waits until everything else is healthy or has failed before it tries again. If something in
it needs the missing object, both wait until a Deployment gives up. `validate-platform.sh`
refuses the option in `gitops/` and `helm/`.

A trial with throwaway objects on 2026-12-30 showed the difference. Two Applications had the
same content: an object of a kind that did not exist yet, a Deployment that needs it and
gives up after 60 s, and a second wave. The kind was installed after the first attempt of
both. Times from the start of the trial:

| | With the option | Without it |
|---|---|---|
| First attempt | Waited 64 s for the Deployment, then failed (after 73 s) | Failed at once (after 15 s) |
| Object of the missing kind created | After 93 s | After 35 s |
| `Synced` and `Healthy` | After 137 s | After 37 s |

**The applications do not wait for the policies.** This is a known gap, and whether to accept
or to close it is an [open question](../architecture/decisions/README.md#open-questions). See
[Policies](../operations/policies.md#on-a-new-cluster).

## Testing a branch on a live cluster

Argo CD reads the repository from GitHub, so a branch must be pushed before
the cluster can use it. Then point the whole platform at it:

```sh
ORBIT_GIT_REVISION=task/my-change infrastructure/scripts/bootstrap.sh
```

The script changes only the root Application, which passes the revision
to every component and to the ApplicationSet, so the applications are also
deployed from the branch. The files in Git keep `main`.

When the branch is merged (or abandoned), point the cluster back at `main`:

```sh
infrastructure/scripts/bootstrap.sh
```

A cluster left on a deleted branch stops syncing: `root` shows `Unknown`
with a comparison error until it is pointed back at `main`.

## Re-running

Re-running on a bootstrapped cluster changes nothing except the root
Application's revision, and exits 0. The key Secret is unchanged (same
`resourceVersion`) when the key file is the same, and replaced when it is
not; the operator reads the new key on its next decryption, without a
restart. It never upgrades Argo CD.

## Reaching the UI

The UI has no route; reach it through a port-forward:

```sh
kubectl --context k3d-orbit -n argocd port-forward svc/argocd-server 8080:443
```

Then open `https://localhost:8080` (self-signed certificate) and log in as
`admin`. The initial password is in a Secret in the cluster:

```sh
kubectl --context k3d-orbit -n argocd get secret argocd-initial-admin-secret \
  -o jsonpath='{.data.password}' | base64 -d; echo
```

Keep it in the terminal: never commit it or write it to a file. It is
generated per cluster, so it changes after every `cluster-delete.sh`.

**The UI is for looking.** It shows the resource tree, live objects, events and
logs, and it can refresh and sync an Application. It cannot edit, delete or
restart a live object, and shows no live state for a Secret: the server has no
right to do so, and answers `forbidden`. Change the cluster through Git instead.
Which kinds it may read is `server.clusterRoleRules` in
`gitops/platform/argocd/values.yaml`.

Applications themselves are the exception: refresh and sync need the right to
change them, so the UI can also edit and delete them. Do not: Git restores the
Application, but deleting a generated one first removes everything it deployed
([Offboarding](applications.md#offboarding)).

## How Argo CD manages itself

The `argocd` Application combines the upstream `argo-cd` chart at
an exact version, and this repository at the platform's revision, which
provides `gitops/platform/argocd/values.yaml` and the NetworkPolicy in
`gitops/platform/argocd/manifests/`. Its Helm release name is
`argocd`, the same as the bootstrap install, so Argo CD adopts the
installed resources instead of creating new ones; the pods started by the
install keep running.

- **Changing a value**: edit `gitops/platform/argocd/values.yaml` in a pull
  request. After the merge, Argo CD applies it within about 3 minutes (its
  Git polling interval). No command is run.
- **Upgrading Argo CD**: change `targetRevision` of the chart source in
  `gitops/platform/argocd/application.yaml` in a pull request. Never run
  `helm upgrade` against the cluster: Argo CD would revert or fight it,
  and the version in Git would no longer describe the cluster.
- **Drift**: automated sync with self-heal reverts manual changes. For
  example, scaling `argocd-server` to 0 is reverted within seconds.
- Whether deleting a platform Application also deletes what it deployed
  depends on the `resources-finalizer`:
  - `root`, `argocd`, `gateway`, `gateway-api`, `sops-secrets-operator` and
    `traefik` do not have it: what they deployed stays. In particular,
    deleting `argocd` does not remove Argo CD.
  - `alloy`, `kube-prometheus-stack`, `kyverno`, `loki` and `portal-access`
    have it: what they deployed goes with them, except CRDs. For `loki` and
    `kube-prometheus-stack` that includes the volume, so the stored logs or
    metrics are lost.

  The applications' generated Applications have it too; see
  [Applications](applications.md#offboarding).
- The Applications use server-side apply for Argo CD's own resources,
  because its CRDs are too large for client-side apply's
  `last-applied-configuration` annotation.

The chart's Redis secret-init Job is a Helm hook; Argo CD runs it as a
`PreSync` hook before each sync of `argocd`. It only creates the Redis
password Secret if it is missing, so the repeated runs are harmless.

Argo CD holds no credentials: the repository is public and Argo CD only
reads it. CI has no cluster credentials.

Its pods accept only the connections they need
([Network rules](../operations/network.md)). If a mistake there cuts Argo CD off from
its own parts, see
[When Argo CD is cut off](../operations/network.md#when-argo-cd-is-cut-off).

## Projects

An Argo CD project says which repositories an Application may read, which
namespaces it may write to and which kinds it may create. Orbit has three, in
`gitops/platform/projects/`:

| Project | Used by | Allows |
|---|---|---|
| `applications` | Every generated Application | Only what an application needs; see [What an application cannot do](applications.md#what-an-application-cannot-do) |
| `platform` | Every component in `gitops/platform/` | This repository and the components' own; the seven namespaces they use; nine cluster-wide kinds; every namespaced kind |
| `default` | `root` only | This repository, namespace `argocd`, and the kinds Application, ApplicationSet and AppProject |

`default` is Argo CD's own project. It exists before all others and allows
everything, which is how `root` can start on a new cluster; `root` then limits it.
An Application that names no project of its own can deploy nothing.

- **Order**: the projects have sync wave `-1`, so `root` applies them before the
  Applications in them, also on a new cluster.
- **Deletion**: they carry `Prune=false`. If a file is removed or renamed, `root`
  shows the old project as `OutOfSync` and keeps it. Delete a project by hand only
  when no Application is in it.
- Every Application needs a destination namespace, also one that creates only
  cluster-wide resources, such as `gateway-api`: a project refuses an empty one.

**Adding a platform component** may need three entries in `projects/platform.yaml`:
its chart repository, its namespace, and each cluster-wide kind it creates. Run
`validate-platform.sh`: it renders every component and names what is missing, and
also an entry that nothing uses any more. If it calls a namespaced kind
cluster-wide, add the kind to `NAMESPACED_KINDS` in the script.

If the component brings kinds of a new API group, add the group to
`server.clusterRoleRules` in `gitops/platform/argocd/values.yaml` too. Without it
everything still deploys, but the UI cannot show those objects' live state.

### When root is locked out

A mistake in `projects/default.yaml` can make `root` refuse itself. It then shows
`InvalidSpecError`, or its sync fails with `is not permitted in project default`,
and a correction in Git no longer reaches the cluster. Everything that runs keeps
running. The way back:

1. Correct `projects/default.yaml` in Git, through a pull request as usual.
2. Open the project by hand:

   ```sh
   kubectl --context k3d-orbit -n argocd patch appproject default --type merge -p '
   {"spec": {"sourceRepos": ["*"],
             "destinations": [{"server": "*", "namespace": "*"}],
             "clusterResourceWhitelist": [{"group": "*", "kind": "*"}],
             "namespaceResourceWhitelist": null}}'
   ```

`root` then syncs again and applies the corrected file, which limits the project
again. In the other order, `root` would put the mistake back.

Reverting the change that introduced the projects needs the same command. The
revert moves every Application back to `default`, which stays limited because
`root` deletes no project, so they show `InvalidSpecError` and stop syncing until
the project is opened.

## When bootstrap times out

On timeout, the script prints the sync and health status of `root` and
`argocd`, every ApplicationSet that is not up to date with its conditions,
and every Application that is not `Synced` and `Healthy` with its
conditions and last sync operation, then exits non-zero.
Common causes:

| Symptom | Likely cause | Fix |
|---|---|---|
| `ComparisonError` about the values file, or `Unknown` | The revision does not exist on GitHub (branch not pushed, or deleted) | Push the branch, or re-run without `ORBIT_GIT_REVISION` |
| Stops before installing Argo CD: `error: timed out waiting for the condition` after `Waiting for the kube-system deployments` | Most likely an image of `kube-system` is still downloading. Any other reason why its pods are not ready gives the same error | Look at the pods and their events first: see [When the cluster's own images are slow](#when-the-clusters-own-images-are-slow) |
| `argocd` sync fails with `metadata.annotations: Too long` | `ServerSideApply=true` missing from `application.yaml` | Fix it in Git, re-run |
| Duplicate Argo CD resources, or pods recreated on the first sync | `helm.releaseName` differs from the bootstrap release name `argocd` | Fix it in Git, start over |
| A pod `OOMKilled` | Its memory limit is too low | Raise it in `values.yaml` within the component's allocation ([memory baseline](../operations/memory-baseline.md)) |
| Stops before creating the cluster: `The age key file ... does not exist`, `... does not match the recipient in .sops.yaml` or `... holds no valid age identity` | The age key file is missing, another key, or not a key file | See [Secrets](secrets.md#troubleshooting). Never generate a new key to get past it |
| `sops-secrets-operator: Synced Degraded` | A SopsSecret cannot be decrypted (`Decryption error`): the key in the cluster does not match what Git is encrypted to | See [Secrets](secrets.md#troubleshooting) |
| `one or more synchronization tasks are not valid: ... not found` for a kind that another Application installs | That Application has not installed its CRDs yet | While Argo CD still tries: nothing, the next try succeeds once they exist ([The order on a new cluster](#the-order-on-a-new-cluster)). If they do not come, look at the Application that installs the kind. If Argo CD [has stopped trying](#when-argo-cd-has-stopped-trying): a sync by hand once they exist |
| `sops-secrets-operator: OutOfSync`, `no matches for kind "SopsSecret"` | The chart's own CRD was not ready in time: Argo CD waits 3 s for it and then goes on | Nothing: the retry recovers |
| Only `kube-prometheus-stack` is left, `Progressing` | The slowest one: Grafana and then Prometheus, whose images may still be downloading | Look at its pods in `monitoring`. If they are downloading, wait. If Grafana says `secret "grafana-admin" not found`, look at `sops-secrets-operator` |
| `gateway-api: Unknown`, `ComparisonError ... DeadlineExceeded` | The repo server could not clone `kubernetes-sigs/gateway-api` in time (slow connection to GitHub); `traefik`, `gateway` and the applications wait for its CRDs | Wait until GitHub is reachable at normal speed: Argo CD then reads the repository again by itself. When `gateway-api` is `Synced`, sync by hand the Applications that [have stopped trying](#when-argo-cd-has-stopped-trying). Re-running `bootstrap.sh` does not start them again |
| `kube-prometheus-stack`, `traefik`, `gateway` or an application keeps failing because an `HTTPRoute`, `Gateway` or `GatewayClass` is `not found`, or with `failed to discover server resources` | The Gateway API CRDs are missing | Check the `gateway-api` Application; see [Gateway](gateway.md). When it is `Synced`, sync by hand the Applications that [have stopped trying](#when-argo-cd-has-stopped-trying) |
| `InvalidSpecError`, or `... is not permitted in project ...` | The Application needs a repository, namespace or kind that its project does not allow | Add it in Git; see [Projects](#projects). For `root` itself, see [When root is locked out](#when-root-is-locked-out) |
| Every Application `Unknown`, `ComparisonError` with `connection refused` or `i/o timeout` to `argocd-repo-server` or `argocd-redis` | A NetworkPolicy in `argocd` stops Argo CD's own connections. Or, with only `i/o timeout` and Applications that turn `Unknown` one after the other: Redis hangs, although its pod is `1/1` | See [When Argo CD is cut off](../operations/network.md#when-argo-cd-is-cut-off), and for Redis [What to do in the platform](../operations/reliability.md#what-to-do-in-the-platform) |
| ApplicationSet `apps: ResourcesUpToDate=False` or `-` | It cannot read `gitops/apps/` at the revision, or its template fails | Read its conditions; see [Applications](applications.md#troubleshooting) |
| `orbit-demo-dev` or `orbit-demo-prod` not `Synced` and `Healthy` | A manifest error, a missing image, or pods not Ready | See [Applications](applications.md#troubleshooting) |

Fix the cause in Git and re-run `bootstrap.sh`, or start over (below).
Never patch Argo CD's resources by hand: Argo CD reverts them, and the
cluster would no longer match Git.

### When Argo CD has stopped trying

Re-running `bootstrap.sh` applies only `root` again and waits. It starts no new sync of an
Application that has used up its retries. This shows which ones have:

```sh
kubectl --context k3d-orbit -n argocd get applications \
  -o custom-columns='NAME:.metadata.name,SYNC:.status.sync.status,LAST SYNC:.status.operationState.phase,MESSAGE:.status.operationState.message'
```

| Last sync | Message ends with | Meaning |
|---|---|---|
| `Running` | `Retrying attempt #3 at <time>.` | Argo CD tries again at that time (UTC) |
| `Failed` or `Error` | `(retried 5 times).` | It has stopped: 5 for a generated application, 10 for a platform component |

First remove the cause, for example wait until the missing kind exists. If the cause is in
Git, the commit that fixes it also starts the new sync. If it is not, sync each stopped
Application by hand in [the UI](#reaching-the-ui): open it, choose **Sync**, leave the options
as they are and choose **Synchronize**. A sync by hand may not be tried again if it fails, so
look at its result. After a successful one the automatic sync works as before.

Do not start the sync by patching `operation` with `kubectl`: Argo CD takes the sync options,
such as `ServerSideApply=true`, from that field and not from the Application, so a short patch
syncs without them.

### Inspect the Applications

```sh
kubectl --context k3d-orbit -n argocd get applicationsets,applications
kubectl --context k3d-orbit -n argocd describe application argocd
```

## Teardown

```sh
infrastructure/scripts/cluster-delete.sh
```

Deletes the cluster with everything in it, including Argo CD, its admin
password and the Secret `sops-age-key` (the key file on the host is not
touched). `bootstrap.sh` rebuilds the same state from Git.
