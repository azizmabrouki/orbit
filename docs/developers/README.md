# Developer guide: from an image to prod

This guide is for the developer of an application that runs on Orbit. It
follows one application from its container image to prod, and back. You do
not need to know Kubernetes, Helm or Argo CD.

1. [What Orbit does and what you bring](#1-what-orbit-does-and-what-you-bring)
2. [Prepare your container](#2-prepare-your-container)
3. [Publish an image](#3-publish-an-image)
4. [Add the application](#4-add-the-application)
5. [See it run](#5-see-it-run)
6. [Configuration and secrets](#6-configuration-and-secrets)
7. [Deploy every change to dev](#7-deploy-every-change-to-dev)
8. [Promote to prod](#8-promote-to-prod)
9. [Roll back](#9-roll-back)
10. [Remove the application](#10-remove-the-application)
11. [It does not work](#11-it-does-not-work)

In the commands, `shop` is an example: replace it with your application's
name. `hello-orbit` is a real application, added from the portal in
[pull request #60](https://github.com/azizmabrouki/orbit/pull/60). The
outputs shown for it, and for `orbit-demo`, were recorded on 2026-12-28 and
2026-12-29.

Run the commands from the root of a clone of this repository. Orbit runs on
one machine and answers only there, so the portal, the applications and
`kubectl` work on that machine.

## 1. What Orbit does and what you bring

You bring the code of an HTTP server with a `Dockerfile`, and two short YAML
files. Orbit's workflow builds and signs the image: the cluster refuses one
that was built elsewhere. The portal can write the YAML files for you.

| You | Orbit |
|---|---|
| The code and its `Dockerfile` | Runs the image, restarts it when it fails, replaces it without downtime |
| `orbit.yaml`: name, team, image, port, size | Service, hostname, network rules, security settings, memory limits |
| `env/dev.yaml`, `env/prod.yaml`: the image tag and what differs per environment | One isolated namespace per environment, always equal to what Git says |
| Pull requests | Checks on each one, deployment after the merge |

Every change is a pull request to this repository, and somebody with write
access merges it. After the merge, Argo CD applies it within about
3 minutes. Nobody deploys with a command.

What Orbit does not offer today:

- storage that survives a restart, databases or scheduled jobs;
- private images: the cluster pulls without credentials;
- calls between applications: the network rules refuse them.

What it does offer without any work: a
[dashboard](../operations/observability.md#open-grafana) with the health, traffic,
CPU, memory and [logs](../operations/observability.md#read-the-logs) of your
application in each environment. Logs are kept for three days. Metrics that you
serve as described below are collected too. The portal shows the most important
numbers on your application's card.

## 2. Prepare your container

| Your container must | Why |
|---|---|
| Listen for HTTP on the port in `PORT` | Orbit sets it from `service.port`, 8080 by default |
| Answer 200 on `GET /healthz` while the process works | Otherwise it is restarted |
| Answer 200 on `GET /readyz` when it can serve requests | Until then it gets no traffic, and the previous version keeps serving |
| Serve `GET /metrics` on the port in `METRICS_PORT`, never on `PORT` | Metrics stay out of reach of the application's hostname |
| Run as a non-root user, given as a number in the `Dockerfile` (`USER 65532:65532`) | Orbit refuses root, and cannot check a name |
| Write files only to `/tmp`, at most 64 MiB | Everything else is read-only |
| Write JSON logs to stdout, one object per line | Orbit stores each line, and you can search its fields |
| Stop within 30 seconds of SIGTERM, and within 5 seconds after a failed liveness probe | After that it is killed, with the requests in progress |

> **Never log a secret.** Everything that your application prints is stored for
> three days, exactly as printed, and everyone who signs in to Grafana can read it.
> That includes tokens in a URL or a header, passwords in an error message, and
> your users' personal data. A secret that was printed is no longer secret:
> replace it.

The complete contract is in the
[chart README](../../helm/orbit-app/README.md#what-the-workload-must-do).
[`apps/orbit-demo`](../../apps/orbit-demo/README.md) is a small service that
follows all of it: copy what you need.

Check your image before you publish it. This runs it with the same
restrictions as the cluster, here with orbit-demo's image:

```sh
image=ghcr.io/azizmabrouki/orbit-demo:65f57a8
docker pull -q "$image"
docker image inspect --format '{{.Config.User}}' "$image"

docker run -d --name orbit-check --read-only --tmpfs /tmp:size=64m \
  --cap-drop=ALL --security-opt no-new-privileges --memory=128m \
  -e PORT=8080 -e METRICS_PORT=9090 \
  -p 127.0.0.1:8080:8080 -p 127.0.0.1:9090:9090 "$image"
sleep 2
for url in localhost:8080/healthz localhost:8080/readyz \
  localhost:9090/metrics localhost:8080/metrics; do
  curl -s -o /dev/null -w "%{http_code} $url\n" "$url"
done

docker logs orbit-check
docker stop -t 30 orbit-check
docker inspect --format 'exit code {{.State.ExitCode}}' orbit-check
docker rm orbit-check
```

What to look for:

```text
65532:65532
200 localhost:8080/healthz
200 localhost:8080/readyz
200 localhost:9090/metrics
404 localhost:8080/metrics
exit code 0
```

- The user is a number and not 0. Empty means root.
- The last address must not answer 200.
- Exit code 137 means the container did not stop in time and was killed.

`--memory=128m` is the limit of the size `small`. If your application needs
more, choose a larger [size](../../helm/orbit-app/README.md#sizes).

## 3. Publish an image

Three rules:

- **Orbit's image workflow builds and signs it**, from `main` of this repository. The
  cluster refuses every other image
  ([Policies](../operations/policies.md#image-signatures)).
- **The tag is the Git commit the image was built from**: 7 to 40 lowercase
  hexadecimal characters. `latest` and `v1.2` are refused.
- **The image is public.** GHCR creates a new package as private: change its
  visibility in the package's settings after the first push.

So your code has to be in this repository, in `apps/<app>/`. Do
[step 7](#7-deploy-every-change-to-dev) first, then come back to step 4 with the
tag that the workflow published.

An image that you push yourself, from your computer or from another repository, has
no such signature. It passes CI, but its pods do not start.

Check that the image can be pulled without signing in, as the cluster does:

```sh
DOCKER_CONFIG=$(mktemp -d) docker manifest inspect \
  ghcr.io/azizmabrouki/orbit-demo:65f57a8 >/dev/null && echo public
```

```text
public
```

## 4. Add the application

### From the portal

Open <http://orbit-portal.dev.localhost/> and choose **Create application**.

![The portal's create form, filled in for hello-orbit: team platform, image ghcr.io/azizmabrouki/orbit-demo, tag 30aad4c, port 8080, size small, reachable from outside the cluster](../images/portal-create-form.png)

(The screenshot is from before images were signed. Its tag, `30aad4c`, is refused now:
use `65f57a8` or newer.)

1. Fill in the form. Select **Reachable from outside the cluster** if the
   application needs a hostname.
2. Choose **Open pull request**. A value that breaks a rule is explained next
   to its field, and nothing is sent to GitHub.
3. Follow the link to the pull request. Its checks take about a minute; `required` is
   the one that has to pass.
4. Have it merged.

The form covers the first version in dev. For `env`, secrets, several
replicas or prod, change the files afterwards, as below. The portal does not
check that the image exists, that it is signed, or that it follows step 2.

### By hand

The portal writes the files you would write yourself. These are the ones of
`hello-orbit`:

```yaml
# gitops/apps/hello-orbit/orbit.yaml
name: hello-orbit
team: platform
image:
  repository: ghcr.io/azizmabrouki/orbit-demo
route:
  enabled: true
```

```yaml
# gitops/apps/hello-orbit/env/dev.yaml
image:
  tag: "65f57a8"
```

The directory and `name` must be the same. Keep the quotes around the tag:
without them, a tag such as `1234567` is a number and is refused. All the
values, with their rules and defaults, are in the
[chart README](../../helm/orbit-app/README.md#set-by-developers).

Orbit runs only workloads that follow its [basic rules](../operations/policies.md#the-rules).
The chart takes care of all but one: the image has to come from
`ghcr.io/azizmabrouki/`. The job `policy` checks it in your pull request. It does
not check the [signature](#3-publish-an-image): only the cluster does.

Check the files before you open the pull request. This needs only Helm, and
CI runs the same script:

```sh
infrastructure/scripts/validate-apps.sh
```

```text
  [ok]   hello-orbit/dev
```

## 5. See it run

After the merge, `hello-orbit` was deployed in 1 min 24 s. Allow about
3 minutes.

**In the portal**, reload the page. The application's card shows, for each
environment, the tag Git asks for and the live status:

- `Synced · Healthy`: it runs.
- `Status unavailable`: Argo CD has not created it yet, or the portal cannot
  read the status.
- Anything else: see [It does not work](#11-it-does-not-work).

Below it are the numbers of the last 2 minutes: ready replicas, requests per
second, the share of 5xx answers, the 95th percentile of the latency, and memory
against its limit. They refresh by themselves every 30 seconds, and the first ones
can take a minute. **No traffic** means that nobody called the application in that
time, and **No route** that you asked for no hostname. **Open dashboard** leads to
the same numbers over time, and to the logs.

**In the browser**, open `http://<app>.dev.localhost/`, if you asked for a
hostname:

```sh
curl -s http://hello-orbit.dev.localhost/
```

```text
{"service":"orbit-demo","message":"Hello from Orbit","version":"65f57a8","hostname":"hello-orbit-b47ff8498-z9pmt","secret_configured":false}
```

(`hello-orbit` runs orbit-demo's image, so it answers with that name.) If the
name does not resolve, see
[Local setup](../deployment/local-setup.md#hostnames-under-localhost).

**In a terminal**, look at the pods and the logs. The namespace is
`<app>-<env>`:

```sh
kubectl --context k3d-orbit -n hello-orbit-dev get pods
kubectl --context k3d-orbit -n hello-orbit-dev logs deploy/hello-orbit --tail=1
```

```text
NAME                          READY   STATUS    RESTARTS   AGE
hello-orbit-b47ff8498-z9pmt   1/1     Running   0          16m
{"time":"2026-12-29T22:38:45.692357079Z","level":"INFO","msg":"request","method":"GET","path":"/","route":"/","status":200,"duration_ms":0.021}
```

## 6. Configuration and secrets

**Configuration** is environment variables, under `env`. Write a value in
`orbit.yaml` when it is the same everywhere, and in `env/<env>.yaml` when it
differs. The environment's file wins. Values are strings, so quote numbers
and `true`:

```yaml
# gitops/apps/shop/env/dev.yaml
image:
  tag: "65f57a8"
env:
  LOG_LEVEL: debug
  PAGE_SIZE: "20"
```

Merging the change restarts the application with the new values.

**Secrets** never go under `env`: this repository is public. A secret has its
name in `orbit.yaml` and its encrypted value in one file per environment,
`secrets/<env>.enc.yaml`. Your application reads it as an environment
variable:

```yaml
# gitops/apps/shop/orbit.yaml
secrets:
  keys: [DEMO_TOKEN]
```

| To | You need | Follow |
|---|---|---|
| Add the first secrets | `sops`; encrypting uses the public key in this repository | [Adding a secret](../deployment/secrets.md#adding-a-secret) |
| Change a value, or add one to an existing file | The platform's private key: ask the maintainer | [Rotating a value](../deployment/secrets.md#rotating-a-value) |
| Remove one | The same | [Removing a secret](../deployment/secrets.md#removing-a-secret) |

Every environment that exists needs its own file with every declared name.
CI fails when one is missing.

## 7. Deploy every change to dev

With an image workflow, each merged change to your code is built, scanned,
published, signed and deployed to dev without further steps. It is for code in this
repository. An application created from the portal has none until you add it.

In one pull request, add:

1. your code and its `Dockerfile`, in `apps/<app>/`;
2. the workflow, a copy of orbit-demo's with your application's name:

   ```sh
   app=shop
   sed "s/orbit-demo/$app/g" .github/workflows/orbit-demo.yaml \
     > ".github/workflows/$app.yaml"
   ```

3. if it is written in Go, its name in the `go` job's matrix in
   `.github/workflows/ci.yaml`, so that its tests run. CI fails without it:

   ```yaml
   app: [orbit-demo, orbit-portal, shop]
   ```

After the merge, the workflow publishes
`ghcr.io/azizmabrouki/<app>:<first 7 characters of the commit>`. The first
time, the package has to be made public
([step 3](#3-publish-an-image)): ask the maintainer. Then:

- **The application is not on Orbit yet:** add it now
  ([step 4](#4-add-the-application)) with that image and tag. Until it has an
  `env/dev.yaml`, the workflow deploys nothing.
- **It is already on Orbit:** `image.repository` in `orbit.yaml` must be
  `ghcr.io/azizmabrouki/<app>`, because the workflow changes only the tag. CI
  fails when it is another one, so change it in the same pull request as the
  workflow. The version that runs keeps serving until the new image is
  published, public and set in `env/dev.yaml`.

  An application that is in prod too needs one more step. `image.repository` is
  one value for both environments, while `env/prod.yaml` keeps its old tag, which
  does not exist under the new name. So prod's new pods are refused from the merge
  on, the old ones keep serving, and Argo CD does not report prod as healthy.
  Promote the application ([step 8](#8-promote-to-prod)) as soon as dev runs the
  new image. Until then, no other change to prod takes effect either. This is
  expected, not tried: no application has moved to its own workflow while in prod.

From then on, each build opens a pull request that sets the new tag in
`env/dev.yaml` and merges itself once the checks pass. For orbit-demo, a code
change was running in dev 5 min 12 s after its merge.

- The build stops, and dev keeps its version, when the scan finds a critical
  vulnerability that has a fix. Update the dependency or the base image.
- The run on `main` also stops, and dev keeps its version, when the image cannot
  be signed, for example because the signing service is down. Use **Re-run
  failed jobs**, not all jobs, within a day
  ([When signing fails](../deployment/ci.md#when-signing-fails)).
- The image workflow does not run your tests. The `ci` workflow does, for the
  Go applications in its matrix. For another language, ask the maintainer to
  add a job: nothing checks that one exists.

Details: [Image pipeline](../deployment/ci.md#image-pipeline).

## 8. Promote to prod

Prod runs an image that already runs in dev. A promotion copies its tag;
nothing is built again. Before you start, check that dev works on that tag:
open it, do not only read its status.

**The first time**, prod does not exist yet. Add it by hand, in a pull
request:

```yaml
# gitops/apps/shop/env/prod.yaml
image:
  tag: "65f57a8"   # the tag in env/dev.yaml
replicas: 2
```

Add what differs in prod under `env`, and `secrets/prod.enc.yaml` if the
application has secrets. Merging creates the environment, at
`http://<app>.prod.localhost/`.

**After that**, use the portal. When dev and prod have different tags, the
application's card has **Promote to prod**:

1. Choose it. The card shows the tag prod has and the tag it will get, and
   warns you when dev is not `Synced · Healthy`.
2. Choose **Open pull request**, and follow the link.
3. Read the changes between the two tags, linked in the pull request when the
   code is in this repository.
4. Have it merged. The merge is the approval.

This is what the portal opened for orbit-demo
([pull request #65](https://github.com/azizmabrouki/orbit/pull/65)). Prod
answered with the new version 2 min 8 s after the merge:

![Merged pull request #65, opened by the portal: "chore(orbit-demo): promote 30aad4c to prod", with prod's tag now, 4fac383, and after merging, 30aad4c](../images/promotion-pr-merged.png)

A promotion copies only the tag. If the new version needs a new `env` value
or secret in prod, merge that first.

## 9. Roll back

**Prod:** open the merged promotion pull request, press **Revert**, and have
the pull request that GitHub creates merged. Prod returns to the previous
tag, whose image is still in the registry. Dev does not change. For
orbit-demo this took 3 min 38 s from the merge.

- Revert the **last** promotion. To go back further, set the tag you want in
  `env/prod.yaml` with a pull request.
- A tag from before images were signed cannot come back: the cluster refuses
  its new pods, and the current version keeps running. The first signed tag of
  orbit-demo and orbit-portal is `65f57a8`. The promotion of orbit-demo to that
  tag cannot be reverted: the tag before it is not signed.
- Do not revert the pull request that first added `env/prod.yaml`: that
  removes prod.
- The portal then offers the promotion again, because dev still has the newer
  tag. Fix dev first.

**Dev:** revert the change to the code. The workflow builds and deploys the
result. Without a workflow, set the previous tag in `env/dev.yaml` with a
pull request.

The complete runbook is in
[Applications](../deployment/applications.md#promote-to-prod-and-roll-back).

## 10. Remove the application

Removing the files removes what they deployed. In a pull request, delete:

- `gitops/apps/<app>/env/<env>.yaml`, and `secrets/<env>.enc.yaml` if there
  is one, to remove one environment; or
- `gitops/apps/<app>/` to remove the application everywhere, with
  `.github/workflows/<app>.yaml` and `apps/<app>/` if they exist.

After the merge, Argo CD deletes the workload. The empty namespace and the
published images stay:
[Offboarding](../deployment/applications.md#offboarding) says how to delete
the namespace.

## 11. It does not work

While a new version fails to start, the previous one keeps serving. So an
application can answer and still have a problem: check the version, not only
the page.

Look in this order, and stop at the first thing that is wrong:

1. The pull request: are its checks green, and is it merged?
2. The portal's card: does it show the tag you expect, and which status? Are all
   replicas ready, and are there 5xx answers?
3. The pods, then the reason they give, then the logs:

   ```sh
   kubectl --context k3d-orbit -n shop-dev get pods
   kubectl --context k3d-orbit -n shop-dev get events \
     --field-selector type=Warning --sort-by=.lastTimestamp
   kubectl --context k3d-orbit -n shop-dev logs deploy/shop
   kubectl --context k3d-orbit -n shop-dev logs deploy/shop --previous
   ```

   The last command shows the logs of the container before its restart. Older
   ones, and those of pods that are gone, are on the
   [Application dashboard](../operations/observability.md#read-the-logs) for three
   days.

### In the portal

| You see | Why | What to do |
|---|---|---|
| A message in place of **Create application** | The portal has no access to GitHub, now or at all | Reload later, or write the files [by hand](#by-hand) |
| The application, its branch or its pull request already exists | The name is taken, or an earlier pull request was closed without merging | Choose another name, or delete the branch `portal/create-app/<app>` |
| A promotion is already open | One promotion at a time for each application | Use the open one. If it was closed without merging, delete the branch `portal/promote/<app>` |
| `Signals unavailable` | The portal gets no numbers from Prometheus. Your application is not affected | Wait: they come back by themselves. If not, see [Signals in the portal](../operations/observability.md#signals-in-the-portal) |
| No **Promote to prod** | Both environments have the same tag, or there is no prod yet | For the first prod, see [step 8](#8-promote-to-prod) |

### In the pull request

| You see | Why | What to do |
|---|---|---|
| `chart` fails: `additional properties 'replica' not allowed` | A key the contract does not have, here a typo of `replicas` | Correct the key |
| `chart` fails: `at '/image/tag': got number, want string` | The tag has no quotes | Write `tag: "1234567"` |
| `chart` fails: `declares secrets but has no secrets/dev.enc.yaml` | A secret has a name but no value in that environment | [Add the file](../deployment/secrets.md#adding-a-secret) |
| `chart` fails: `not in the go job's matrix, so its tests do not run` | A Go application in `apps/` that `ci.yaml` does not name | Add its name to the line in the message ([step 7](#7-deploy-every-change-to-dev)) |
| `chart` fails: `image.repository is not the image shop.yaml publishes` | `orbit.yaml` or `env/<env>.yaml` names another repository than the application's image workflow | Change the file and line given in the message |
| `chart` fails: `cannot read` the matrix, the application or `image.repository` | The line is missing, or not in the form the check reads | Write it as the message shows |
| `policy` fails: `the cluster would refuse this` | The application breaks one of Orbit's basic rules, most likely with an image from another registry | Do what the message says; see [When a workload is refused](../operations/policies.md#when-a-workload-is-refused) |
| `secrets` fails | A value is not encrypted, or a file has the wrong name or place | Read the message. If a real secret was pushed in plain text, replace it: it is public now |
| The build of your image fails at the scan | A critical vulnerability that has a fix | Update the dependency or the base image |

### In the cluster

| The pod says | Why | What to do |
|---|---|---|
| There is no pod and no namespace | Argo CD has not seen the merge yet | Wait about 3 minutes |
| There is a namespace and no pod, and Argo CD says `denied request` | The cluster refused the workload: it breaks a basic rule | [When a workload is refused](../operations/policies.md#when-a-workload-is-refused) |
| There is a namespace and no new pod, and Argo CD says `Synced` and `Progressing`, or `Degraded` after 10 minutes | The cluster refused the pod: the tag does not exist, the image is private, or Orbit's workflow did not sign it | The event tells which one: [When the signature is refused](../operations/policies.md#when-the-signature-is-refused). Check the image as in [step 3](#3-publish-an-image) |
| `ImagePullBackOff` | The image was there when the pod was created, and the node cannot pull it now: no network, or it was deleted or made private | Check the network and the image |
| `CreateContainerConfigError`, `image will run as root` or `non-numeric user` | The image does not name a numeric user | `USER 65532:65532` in the `Dockerfile`, then a new image |
| `CreateContainerConfigError`, `secret "shop-secrets" not found` | The secret is not decrypted yet, or its file is wrong | Wait a minute, then see [Checking it in the cluster](../deployment/secrets.md#checking-it-in-the-cluster) |
| `CrashLoopBackOff` | The application stops by itself | Read the logs, with `--previous`: often a missing variable, or a file written outside `/tmp` |
| `OOMKilled`, or `StartError` with `cannot start a stopped process` | It needs more memory than its size allows; with `StartError`, more than it has to start | A larger `resources.size` |
| `Running`, `0/1` ready, `Readiness probe failed` | `/readyz` does not answer 200 on `PORT` | Compare the path and the port with [step 2](#2-prepare-your-container) |
| It restarts again and again, `Liveness probe failed` | `/healthz` does not answer 200 on `PORT` | The same |
| `1/1` ready, but its hostname answers `404 page not found` | It has no hostname | `route.enabled: true` in `orbit.yaml` |

What your users notice in each of these failures, and how long the platform needs:
[Reliability](../operations/reliability.md). More cases, for the platform's side:
[Applications](../deployment/applications.md#troubleshooting),
[Secrets](../deployment/secrets.md#troubleshooting),
[Gateway](../deployment/gateway.md#what-returns-404-and-why).
