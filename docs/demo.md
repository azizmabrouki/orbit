# Demo: Orbit in 12 minutes

This walkthrough starts a cluster on your laptop, shows the two
environments of the sample application, opens Argo CD, follows a promotion
and a rollback, adds an application from the developer portal, looks at how
an application is doing, and breaks it. The outputs below were recorded on
2026-12-28 and 2026-12-29, those of step 8 and the screenshot of the Application
dashboard on 2026-12-30; commit SHAs, pod names and tags will differ on your
machine.

Most of them show the image `30aad4c`, from before Orbit signed its images. The
cluster refuses it now
([Policies](operations/policies.md#image-signatures)). Where you enter a tag
yourself, use `65f57a8` or newer.

Run every command from the root of a clone of this repository.

## 1. Prerequisites

- A Linux host with 16 GB of RAM and Docker Engine, and the tools in
  [Local setup](deployment/local-setup.md#prerequisites). Check them:

  ```sh
  infrastructure/scripts/check-prereqs.sh
  ```

  ```text
  Checking Orbit prerequisites:
    [ok]   docker        29.10.2 (daemon reachable)
    [ok]   k3d           5.9.0 (>= 5.9.0)
    [ok]   kubectl       1.35.12 (>= 1.35.0)
    [ok]   go            1.27.1 (>= 1.27.0)
    [ok]   helm          4.3.3 (>= 4.0.0)
    [ok]   helm-unittest 1.2.0 (>= 1.2.0)
    [ok]   age           1.4.0 (>= 1.4.0)
    [ok]   sops          3.13.3 (>= 3.12.0)
  All prerequisites satisfied.
  ```

- Node.js 26, only to run the portal outside the cluster (end of step 6).
- The platform's age key, in `~/.config/sops/age/keys.txt`. Only the
  repository owner holds the key that decrypts the secrets in this
  repository. In a fork, create your own key and re-encrypt the platform
  check secret, as [Secrets](deployment/secrets.md#the-age-key) describes.
  `bootstrap.sh` stops before creating anything if the key does not match
  `.sops.yaml`.
- Host port 80 free.

## 2. Bootstrap (5 minutes or more)

```sh
infrastructure/scripts/bootstrap.sh
```

The script creates the k3d cluster, injects the age key, installs Argo CD
once, applies the root Application, and waits until every Application is
`Synced` and `Healthy`. See [Bootstrap](deployment/bootstrap.md) for each
step and for what to do on a timeout. The time depends on the connection: on 2026-12-30, with
slower downloads, Argo CD and everything it installs took 7 minutes on a cluster that existed
already ([How long it takes](deployment/bootstrap.md#how-long-it-takes)). If the script stops
while it waits for the `kube-system` deployments, an image is most likely still downloading:
[look at the pods first, then run it again](deployment/bootstrap.md#when-the-clusters-own-images-are-slow).

Then list what Argo CD manages:

```sh
kubectl --context k3d-orbit -n argocd get applicationsets,applications
```

```text
NAME                              AGE
applicationset.argoproj.io/apps   8h

NAME                                            SYNC STATUS   HEALTH STATUS
application.argoproj.io/alloy                   Synced        Healthy
application.argoproj.io/argocd                  Synced        Healthy
application.argoproj.io/gateway                 Synced        Healthy
application.argoproj.io/gateway-api             Synced        Healthy
application.argoproj.io/hello-orbit-dev         Synced        Healthy
application.argoproj.io/kube-prometheus-stack   Synced        Healthy
application.argoproj.io/kyverno                 Synced        Healthy
application.argoproj.io/loki                    Synced        Healthy
application.argoproj.io/orbit-demo-dev          Synced        Healthy
application.argoproj.io/orbit-demo-prod         Synced        Healthy
application.argoproj.io/orbit-portal-dev        Synced        Healthy
application.argoproj.io/portal-access           Synced        Healthy
application.argoproj.io/root                    Synced        Healthy
application.argoproj.io/sops-secrets-operator   Synced        Healthy
application.argoproj.io/traefik                 Synced        Healthy
```

The ApplicationSet `apps` generates one Application per file in
`gitops/apps/<app>/env/`: `hello-orbit-dev`, `orbit-demo-dev`,
`orbit-demo-prod` and `orbit-portal-dev`.

## 3. See both environments

Each environment answers on its own hostname through Traefik and the
Gateway API. Its response carries the image tag it runs:

```sh
curl -s -w ' %{http_code}\n' http://orbit-demo.dev.localhost/
curl -s -w ' %{http_code}\n' http://orbit-demo.prod.localhost/
```

```text
{"service":"orbit-demo","message":"Hello from dev","version":"30aad4c","hostname":"orbit-demo-55bbb7f5cd-8q8ss","secret_configured":true}
 200
{"service":"orbit-demo","message":"Hello from prod","version":"30aad4c","hostname":"orbit-demo-864c9ddbd8-pk6s5","secret_configured":true}
 200
```

Both run the same image: `30aad4c` was promoted to prod shortly before (step
5). `secret_configured` says that the application received its secret, which
is encrypted in Git
([Application secrets](deployment/secrets.md#application-secrets)). If
`curl` does not resolve `*.localhost`, see
[Local setup](deployment/local-setup.md#hostnames-under-localhost).

## 4. Open Argo CD

The UI has no route; forward a port:

```sh
kubectl --context k3d-orbit -n argocd port-forward svc/argocd-server 8080:443
```

Open `https://localhost:8080` (self-signed certificate) and sign in as
`admin`. In another terminal, read the initial password:

```sh
kubectl --context k3d-orbit -n argocd get secret argocd-initial-admin-secret \
  -o jsonpath='{.data.password}' | base64 -d; echo
```

Keep the password in the terminal; do not write it to a file. Open
`orbit-demo-prod` to see its tree: Service, ServiceAccount, Deployment,
HTTPRoute, two NetworkPolicies and SopsSecret, all synced from Git. This is the
tree after an earlier promotion, before the application had a secret and a second
NetworkPolicy:

![Argo CD application tree of orbit-demo-prod: Healthy, Synced to main at commit 062e082, with two running pods of the new ReplicaSet](images/argocd-prod-synced.png)

Stop the port-forward
with Ctrl+C before running the portal locally in step 6, which uses port
8080 too.

## 5. Promote and roll back

Promotion and rollback are pull requests; merging is the approval, and
nobody runs a command against the cluster. The steps are in the
[runbook](deployment/applications.md#promote-to-prod-and-roll-back); this
is what they looked like on 2026-12-28.

**Dev deployment.** A code change merged to `main` built the image
`2d75f2c`, and CI opened a pull request setting that tag in
`env/dev.yaml`. It merged itself once the required check passed:

![Pull request #34, "chore(orbit-demo): deploy 2d75f2c to dev", opened by the CI GitHub App, auto-merged after 7 checks passed](images/dev-tag-pr-auto-merged.png)

**Promotion.** On orbit-demo's card in the portal, **Promote to prod** opened
pull request #65. It changes one line, `image.tag` in
`gitops/apps/orbit-demo/env/prod.yaml`, from `4fac383` to `30aad4c`, the tag
dev already ran. Nothing was rebuilt:

![Merged pull request #65, opened by the portal: "chore(orbit-demo): promote 30aad4c to prod", with prod's tag now, 4fac383, and after merging, 30aad4c](images/promotion-pr-merged.png)

After the merge, Argo CD synced prod on its next poll:

```text
Promotion PR 65 merged: 2026-12-28T19:15:35Z (ac451ec)
Application orbit-demo-prod: last sync finished 2026-12-28T19:17:40Z at ac451ec, Synced, Healthy

$ curl http://orbit-demo.prod.localhost/
{"service":"orbit-demo","message":"Hello from prod","version":"30aad4c","hostname":"orbit-demo-864c9ddbd8-pk6s5","secret_configured":true}
```

**Rollback.** An earlier promotion that day, pull request #35, had given prod
the tag `2d75f2c`. Pull request #36 is GitHub's Revert of it. It put
`4fac383` back in `env/prod.yaml`; that image was still in the registry,
and dev was not touched:

![Merged pull request #36, "Revert chore(orbit-demo): promote 2d75f2c to prod", which takes prod from 2d75f2c back to 4fac383](images/rollback-pr-merged.png)

```text
Revert PR 36 merged: 2026-12-28T12:08:57Z (13de122)
Application orbit-demo-prod: last sync finished 2026-12-28T12:12:25Z at 13de122, Synced, Healthy

$ curl http://orbit-demo.prod.localhost/
{"service":"orbit-demo","message":"Hello from prod","version":"4fac383","hostname":"orbit-demo-799975cbfd-8sszk"}
```

From merge to the new version answering on the prod hostname, #65 took
2 min 8 s and the rollback, #36, 3 min 38 s. The difference is where each
merge fell in Argo CD's Git polling interval of about 3 minutes. While #65
was rolled out, 57 requests were sent to prod, about 2 s apart: none failed.

To check prod yourself after a merge, once Argo CD has polled Git:

```sh
kubectl --context k3d-orbit -n argocd get application orbit-demo-prod
kubectl --context k3d-orbit -n argocd get application orbit-demo-prod \
  -o jsonpath='{.status.sync.revisions[0]}{"\n"}'
```

```text
NAME              SYNC STATUS   HEALTH STATUS
orbit-demo-prod   Synced        Healthy
ac451ec5cc8d3115da522a44fcfb8c4b876cedce
```

The revision is the commit Argo CD deployed. Until its next poll it still
reports `Synced` for the previous commit, so check the revision or the
`version` in the response as well as the status.

## 6. Add an application from the portal

The developer portal runs in the cluster. Open
<http://orbit-portal.dev.localhost/>:

![Orbit portal page with a "Create application" button and three cards, hello-orbit, orbit-demo and orbit-portal, each with its image tags and, for every environment it has, "Synced · Healthy", ready replicas, requests per second, share of 5xx answers, p95 latency, memory and a link to its dashboard](images/portal-catalogue.png)

Each card shows the tags Git asks for, the live status Argo CD reports, and how
the application is doing (step 7).

**Create application** opens a form for a new application in dev. This is how
`hello-orbit` was added, from an image that was already published:

![The create form filled in: name hello-orbit, team platform, image ghcr.io/azizmabrouki/orbit-demo, tag 30aad4c, port 8080, size small, reachable from outside the cluster](images/portal-create-form.png)

To try it, enter the tag `65f57a8` instead of the one in the picture, which is not
signed.

**Open pull request** opens a real pull request in the Orbit repository, so
send the form only for an application you want to add. The portal never
merges. It needs its own GitHub App: in a fork,
[set one up](deployment/portal-github-app.md) first. Without it, a line on
the page replaces the button.

For `hello-orbit`, the portal opened
[pull request #60](https://github.com/azizmabrouki/orbit/pull/60) with two
files, `orbit.yaml` and `env/dev.yaml`. CI checked them, and after the merge
Argo CD deployed the application:

```text
Pull request 60 opened by the portal: 2026-12-28T18:08:07Z
Pull request 60 merged: 2026-12-28T18:14:39Z (3d23dd6)
Application hello-orbit-dev: first sync finished 2026-12-28T18:16:03Z

$ curl http://hello-orbit.dev.localhost/
{"service":"orbit-demo","message":"Hello from Orbit","version":"30aad4c","hostname":"hello-orbit-57bb58c6d7-k66r2","secret_configured":false}
```

The response says `orbit-demo` because `hello-orbit` runs that image. From
merge to deployed: 1 min 24 s, and nobody ran a command against the cluster.

When dev and prod have different tags, the application's card also has
**Promote to prod**, which opens a promotion pull request as in step 5. The
[developer guide](developers/README.md) follows an application through all
of this.

**Without a cluster**, the portal can read the manifests of your checkout.
With nvm, select Node.js 26 first, in the same shell:

```sh
cd apps/orbit-portal/web && nvm install && cd -
infrastructure/scripts/portal-run.sh
```

Open <http://127.0.0.1:8080>. Run this way, the portal shows no live status and
no signals, and cannot create applications. The catalogue is also available as JSON:

```sh
curl -s http://127.0.0.1:8080/api/apps; echo
```

```text
{"apps":[{"name":"hello-orbit","team":"platform","tags":{"dev":"30aad4c"}},{"name":"orbit-demo","team":"platform","tags":{"dev":"30aad4c","prod":"30aad4c"}},{"name":"orbit-portal","team":"platform","tags":{"dev":"3f488eb"}}]}
```

Stop it with Ctrl+C. See [orbit-portal](../apps/orbit-portal/README.md).

## 7. See how an application is doing

Prometheus, Loki and Grafana watch every application from its first deployment. The
application needs no configuration for it.

**In the portal.** Send orbit-demo in prod two requests a second, for two minutes:

```sh
for i in $(seq 240); do
  curl -s -o /dev/null http://orbit-demo.prod.localhost/; sleep 0.5
done
```

Then look at its card: it refreshes by itself every 30 seconds.

```text
Ready        2 of 2
Requests     1.9 req/s
5xx          0 %
p95 latency  2.3 ms
Memory       10 of 128 MiB
```

The requests are an average over the last 2 minutes, counted by Traefik on the
application's route.

**On the dashboard.** Choose **Open dashboard** on the card and
[sign in to Grafana](operations/observability.md#open-grafana). It opens on the same
application and environment, with the same numbers over time. The picture was taken
during almost 4 requests a second:

![The Application dashboard for orbit-demo in prod: status Healthy, 2 replicas wanted, up and ready, no restarts, an empty panel Last stop, image tag 65f57a8; almost 4 requests per second, no 5xx answers, latency, CPU and memory of both pods, and the newest log lines](images/grafana-application.png)

**The log of one request.** Ask for a page that does not exist:

```sh
curl -s -w '%{http_code}\n' http://orbit-demo.prod.localhost/find-me-4711
```

```text
{"error":"not found"}
404
```

Type `find-me-4711` in **Search logs**, at the top of the dashboard. Of the lines
of both pods, one is left:

```text
{"time":"2026-12-29T02:06:22.349683694Z","level":"INFO","msg":"request","method":"GET","path":"/find-me-4711","route":"unmatched","status":404,"duration_ms":0.013}
```

**Switch it off.** On a laptop with little memory, one value in
`gitops/platform/values.yaml` removes all of it, by pull request like any change:

```yaml
observability:
  enabled: false
```

Argo CD took 12 s to remove the three Applications `kube-prometheus-stack`, `loki`
and `alloy`, **with the metrics and logs they had stored**, and 51 s to bring them
back, empty, after the value was `true` again. Both times are from the moment Argo
CD read the change, which takes up to 3 minutes after a merge. In between, the
applications answered as before, and the portal's page said "Signals unavailable".
See [Switch it off](operations/observability.md#switch-it-off).

## 8. Break it

About two minutes, in dev only. The commands are those of
[Repeat it](operations/reliability.md#repeat-it). Send requests in one terminal:

```sh
while sleep 0.2; do
  echo "$(date +%T.%N) $(curl -s -o /dev/null -m 3 -w '%{http_code}' http://orbit-demo.dev.localhost/)"
done
```

Watch the pods in a second one:

```sh
kubectl --context k3d-orbit -n orbit-demo-dev get pods -w
```

In a third one, delete orbit-demo's only pod in dev:

```sh
kubectl --context k3d-orbit -n orbit-demo-dev delete pod -l app.kubernetes.io/name=orbit-demo --wait=false
```

```text
pod "orbit-demo-85f6975f68-2xdhm" deleted from orbit-demo-dev namespace
```

The second terminal shows the old pod go and a new one become ready. Some
repeated lines are left out here:

```text
NAME                          READY   STATUS    RESTARTS   AGE
orbit-demo-85f6975f68-2xdhm   1/1     Running   0          2m8s
orbit-demo-85f6975f68-2xdhm   1/1     Terminating   0          2m13s
orbit-demo-85f6975f68-86rzc   0/1     Pending       0          0s
orbit-demo-85f6975f68-86rzc   0/1     ContainerCreating   0          0s
orbit-demo-85f6975f68-86rzc   0/1     Running             0          1s
orbit-demo-85f6975f68-86rzc   1/1     Running             0          1s
orbit-demo-85f6975f68-2xdhm   0/1     Completed           0          2m18s
```

The first terminal shows the outage. These are the lines around its two ends:

```text
20:15:50.802488346 200
20:15:51.019603690 503
...
20:15:54.831461542 503
20:15:55.041923912 200
```

In this run, 18 requests failed, all with `503`, and 4.2 s passed between the two
good answers around them. Stop both terminals with Ctrl+C. Nothing was started by
hand, and Git was not changed: Kubernetes keeps the number of pods that the
Deployment asks for. With two replicas, as in prod, deleting one pod
[failed no request](operations/reliability.md#results-for-an-application). What happens
when a process hangs, the internet is gone or the node stops is in
[Reliability](operations/reliability.md).

To see what the cluster refuses, and that it still does so with Kyverno stopped, follow
[Demo: what the cluster refuses](demo-security.md). It takes about two minutes.

The cluster is disposable: [Local setup](deployment/local-setup.md#creating-and-deleting-the-cluster)
explains how to delete it, and `bootstrap.sh` rebuilds it from Git and the
age key.
