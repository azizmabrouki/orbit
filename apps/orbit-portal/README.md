# orbit-portal

orbit-portal is Orbit's developer portal
([ADR-0007](../../docs/architecture/decisions/0007-developer-portal.md)): a
React frontend served by a small Go backend. It shows whether each application
in `gitops/apps/` is well, in dev and in prod, and opens the pull requests that
add an application ([Creating an application](#creating-an-application)) or
promote one ([Promoting to prod](#promoting-to-prod)). The portal has no
sign-in.

It puts together three things, each of which may be missing:

- **What Git asks for**: the team, the image tags of dev and prod, and whether
  the two are the same.
- **What is running**: each environment's Argo CD sync status, health status
  and synced commit, read from the Argo CD `Application` resources through the
  Kubernetes API
  ([ADR-0020](../../docs/architecture/decisions/0020-deployed-portal-data-sources.md)).
  Only the portal that runs in the cluster has it ([Live status](#live-status)).
- **How it is doing**: replicas, requests, errors, latency and memory, read from
  Prometheus, with a link to the Grafana dashboard ([Signals](#signals)).

What cannot be read is shown as unknown, never as healthy and never as 0.
[`GET /api/status`](#status) alone decides what needs attention.

## Pages

| Address | Page |
|---|---|
| `/` | A sentence on the whole platform, a counter for each status, and a card for each application and environment. A card with a problem or a warning comes first and says why |
| `/apps/<app>/<env>/overview` | One application in `dev` or `prod`: its status, four numbers of now, the link to Grafana, the image tag and **Promote to prod** |
| `/create` | The form for a new application |
| `/apps/<app>/promote` | The question before a promotion |

The side menu (from 900 px; a bottom bar below that) also holds **Data
sources**, which says whether Git, Argo CD and Prometheus answer, and
**Appearance**: the theme (System, Light or Dark) and **Movement**, which the
browser remembers. Nothing moves when the system asks for reduced motion.
The pages ask the portal again every 30 s while they are visible. When it stops
answering they keep the last answer and say from when it is.

## Run it

From the repository root, with Go and Node.js installed
([Local setup](../../docs/deployment/local-setup.md)); no cluster is needed:

```sh
infrastructure/scripts/portal-run.sh
```

If the installation stops with `EBADENGINE`, Node.js is not version 26. With
nvm, run `nvm install` in `apps/orbit-portal/web/`.

Then open <http://127.0.0.1:8080>. The page reads the manifests of this
checkout each time it loads.

| Variable | Default | Meaning |
|---|---|---|
| `BIND_ADDRESS` | `127.0.0.1` | Address both servers listen on. Only this machine can connect by default; the cluster sets `0.0.0.0` |
| `PORT` | `8080` | Port of the page, the API, `/healthz` and `/readyz` |
| `METRICS_PORT` | `9090` | Port of `/metrics`, never the same as `PORT` ([ADR-0017](../../docs/architecture/decisions/0017-separate-metrics-port.md)) |
| `ORBIT_REPO_DIR` | this checkout | Repository to read the applications from. In the cluster, the git-sync copy the chart's `gitSync` opt-in provides |
| `WEB_DIR` | `web/dist` (`/web` in the image) | Built frontend to serve; the script does not need it set |
| `PORTAL_HOST` | none | Host name the portal is served at, without scheme or port. The loopback names always work: see [Who can send requests](#who-can-send-requests) |
| `PROMETHEUS_URL` | none | Address of Prometheus, `http` or `https`, without credentials. Without it there are no [signals](#signals) |
| `GRAFANA_URL` | none | Address of Grafana as the browser reaches it, with the same rules. Without it there is no "Open in Grafana" |
| `GITHUB_APP_CLIENT_ID` | none | Client ID of the portal's GitHub App. Set all three `GITHUB_*` variables or none: see [GitHub access](#github-access) |
| `GITHUB_APP_PRIVATE_KEY` | none | The app's RSA private key, in PEM. **Secret** |
| `GITHUB_REPOSITORY` | none | The Orbit repository, `owner/name` |

To work on the frontend with live reload, run the backend and Vite in two
terminals, then open the address Vite prints:

```sh
cd apps/orbit-portal && go run .
cd apps/orbit-portal/web && npm ci --ignore-scripts && npm run dev
```

## Endpoints

| Request | Response |
|---|---|
| `GET /` and the other [page addresses](#page-addresses) | The page |
| `GET /api/apps` | 200 `{"apps":[{"name":…,"team":…,"tags":{"dev":…,"prod":…},"status":{"dev":{"sync":…,"health":…,"revision":…}}}]}`; 500 `{"error":…}` if `gitops/apps/` cannot be read |
| `GET /api/signals` | 200 `{"status":…,"grafana":…,"time":…,"apps":{"<app>":{"<env>":{…}}}}`: `status` is `not configured`, `ready` or `unavailable`, and only `ready` has `time` and `apps` ([Signals](#signals)); 500 as above |
| `GET /api/status` | 200 `{"sources":{"git":…,"argocd":…,"prometheus":…},"apps":{"<app>":{"error":…,"envs":{"<env>":{"status":…,"reasons":[…],"unchecked":[…]}}}}}` ([Status](#status)) |
| `POST /api/apps` | Opens the pull request that adds an application: 201 `{"number":…,"url":…}` ([Creating an application](#creating-an-application)) |
| `POST /api/apps/{name}/promote` | Opens the pull request that copies dev's tag to prod: 201 `{"number":…,"url":…}` ([Promoting to prod](#promoting-to-prod)) |
| `GET /api/self-service` | 200 `{"status":…}`: `not configured`, `ready` or `unavailable` ([GitHub access](#github-access)) |
| Any other address under `/api/` | 404 `{"error":"unknown address"}`; 405 `{"error":"method not allowed"}` for one of the above with another method |
| `GET /healthz` | 200 `{"status":"ok"}` while the process runs |
| `GET /readyz` | 200 `{"status":"ready"}`; 503 if `gitops/apps/` cannot be read, as in the cluster until git-sync's first clone exists. Later failures of git-sync do not matter: the last copy stays. 503 also from SIGTERM on ([Shutdown](#shutdown)) |
| `GET /metrics`, on `METRICS_PORT` | 200, the Prometheus text format: `orbit_portal_build_info{version=…} 1` only, for now |

- An application is a directory in `gitops/apps/` with an `orbit.yaml` or an
  `env/*.yaml` file. Its name is the directory's name, as for its Argo CD
  Applications
  ([Applications](../../docs/deployment/applications.md)).
- `tags` has one entry per file in `env/`. An environment without a file has
  no entry, and no card on the home page. The pages show only dev and prod
  ([ADR-0004](../../docs/architecture/decisions/0004-environments-and-promotion.md)).
- An application whose files cannot be read has an `error`, which the page
  shows on that application. The others are not affected.
- The backend reads only the fields the page shows. The chart's
  `values.schema.json` stays the contract, checked in CI.
- `status` has one entry per environment in `tags` whose Argo CD
  Application, `<app>-<env>`, exists. It is absent when the live status is
  unavailable, and the pages then say that the status is unknown.

## Page addresses

`index.html` answers all of them ([`pages.go`](pages.go)):

| Address | Status |
|---|---|
| `/`, `/create`, `/apps/<app>/promote`, `/apps/<app>/rollback` | 200 |
| `/apps/<app>/<env>/<tab>`: `dev` or `prod`, and `overview`, `metrics`, `logs`, `deployments` or `configuration` | 200 |
| Any other address outside `/api/` and `/assets/` | 404, so that the portal can show its own error page |

- The server does not check that `<app>` exists: the page says so.
- The frontend reads the address itself
  ([`web/src/shell/router.tsx`](web/src/shell/router.tsx)) and has no page yet
  for `rollback` or for the `metrics`, `logs`, `deployments` and
  `configuration` tabs: they show the "does not exist" page, although the
  server answers 200.
- `index.html` is sent with `Cache-Control: no-cache`, because it names the
  assets of the deployed version. Files in `/assets/` have a hash of their
  content in their name and are kept for a year (`immutable`). One that does
  not exist is a plain 404.

## Security headers

Every answer on the application port (`PORT`) has them, errors included.
The metrics port does not serve browsers and does not send them.

| Header | Value |
|---|---|
| `Content-Security-Policy` | Scripts, styles, images and requests from the portal only; no inline script or style; no frame around the portal |
| `X-Content-Type-Options` | `nosniff` |
| `Referrer-Policy` | `no-referrer` |

So the frontend cannot use an inline `<script>`, a `style` attribute in HTML
or a `data:` image. Vite's development server does not send these headers:
check such a change with `portal-run.sh`.

## Status

`GET /api/status` gives each environment one status. The first rule that
applies wins ([`health.go`](health.go), which also holds the two limits):

| `status` | Rule | Code in `reasons` |
|---|---|---|
| `unknown` | Argo CD's status cannot be read | `argo cd unreadable` |
| | Argo CD has no such Application | `no application` |
| `problem` | Health is Degraded, or Missing | `degraded`, `missing` |
| | Fewer replicas ready than wanted, while not Progressing | `replicas`, with `ready` and `wanted` |
| | 1 % or more of the answers of the last 2 minutes are 5xx | `errors`, with `errorShare` (0 to 1) |
| `warning` | Suspended | `suspended` |
| | OutOfSync | `out of sync` |
| | Memory at 90 % of the limit or more | `memory`, with `memory` as in `/api/signals` |
| `deploying` | Progressing | `progressing` |
| `healthy` | Synced and Healthy | none |
| `unknown` | Anything else: Argo CD cannot tell the sync or the health status | `argo cd unknown` |

- `reasons` holds every rule of that status that applies, not those of a lower
  one. They are codes and numbers: the page makes the sentences.
- `unchecked` names the rules whose numbers are not known: `replicas`,
  `errors` or `memory`. Without Prometheus it holds all three, only Argo CD's
  rules apply, and `healthy` means no more than that. An application without
  a route or without traffic has no errors to know about, so `errors` is not
  in it.
- An application whose files cannot be read has an `error`, as in
  `GET /api/apps`. Reading stops at the first bad file, so `envs` lacks that
  environment and those after it, and is empty when `orbit.yaml` is the bad
  one. Such an application is never healthy as a whole, whatever `envs` says.
- Each source is `ready`, `not configured` or `unavailable`. Without Git the
  answer has no `apps`. The status code is always 200.
- `ready` means that the portal can read the source: for Git the local copy,
  for Argo CD its Applications, for Prometheus the measurements. For Git and
  Argo CD it does not mean that the data is fresh: when git-sync or Argo CD's
  controller stops, the last known state is still served.
- It asks Prometheus nothing more: it uses the same measurements as
  [`/api/signals`](#signals), for up to 10 s.

## Live status

The portal reads the live status only when it finds itself in a pod with a
service account token: `KUBERNETES_SERVICE_HOST` and
`KUBERNETES_SERVICE_PORT` set, and `token` and `ca.crt` in
`/var/run/secrets/kubernetes.io/serviceaccount/` (the chart's
`kubernetesApi` opt-in mounts them). Otherwise it logs `live status
disabled` with the reason, once, at startup.

On each `GET /api/apps` and `GET /api/status` it lists
`/apis/argoproj.io/v1alpha1/namespaces/argocd/applications` with the token
(read from its file each time, as the kubelet rotates it), trusting only
the cluster CA, with a 5 s timeout. It keeps, per Application,
`status.sync.status`, `status.health.status` and the synced revision
(`status.sync.revision`, or the first of `status.sync.revisions`: the
chart's source). It uses the standard library, not client-go: one GET on
one resource does not need it. The token is never logged; an error names
only the HTTP status. Any failure logs `live status unavailable` and
serves the catalogue without `status`; `GET /api/status` then says
`unavailable` for Argo CD.

The permission is a platform change, not the portal's: a read-only Role in
`argocd` and a RoleBinding for the portal's service account, in
`gitops/platform/portal-access/`
([Applications](../../docs/deployment/applications.md#kubernetes-api-access)).

## Signals

Five numbers for each application and environment, read from Prometheus
([ADR-0022](../../docs/architecture/decisions/0022-application-signals-in-the-portal.md))
with the definitions of the
[Application dashboard](../../docs/operations/observability.md#the-dashboards):

| On the application's page | In `GET /api/signals` | Meaning |
|---|---|---|
| In the sentences on status | `ready`, `wanted` | Replicas that receive traffic, of those the Deployment asks for |
| Requests | `requestsPerSecond` | On the application's route, over the last 2 minutes, as Traefik counts them |
| Server errors (5xx) | `errorShare`, 0 to 1 | Share of these requests answered with a 5xx |
| Response time | `p95Seconds` | 95 % of them were answered within this time |
| Memory | `memory`: `container`, `usedBytes`, `limitBytes` | The container nearest to its own limit; the page names it unless it is `app` |

What is not known is absent, and never 0. `traffic` says why there are no
requests, errors or latency:

| `traffic` | On the page | Meaning |
|---|---|---|
| `measured` | The three numbers | |
| `none` | No traffic | No request in the last 2 minutes |
| `no route` | No route | `route.enabled` is not `true` in Git, so no request can arrive from outside |
| `unknown` | Unknown | Prometheus does not reach Traefik |

- **Nothing from a request enters a query.** `GET /api/signals` ignores its
  parameters. The portal sends eight fixed queries, each for all applications at
  once, and keeps what matches the catalogue. More applications mean no more
  queries.
- **The catalogue does not wait for Prometheus.** The page loads the signals on
  their own, and `GET /api/apps`, `/healthz` and `/readyz` do not use them.
- The eight queries are about the same moment. They have 3 s together, and each
  answer at most 1 MiB. If one fails, all the signals are `unavailable`: half of
  them would mislead.
- An answer, or a failure, serves every request for 10 s. Each failure is logged
  once as `signals unavailable`, with the reason. The browser gets no reason.
- The page reads the signals again every 30 s while it is visible, and at once
  when it is shown again. When they are unavailable it says so, takes the old
  numbers away, and goes on trying.

To try it on this machine, with the cluster running, open a port-forward and start
the portal in a second terminal:

```sh
kubectl --context k3d-orbit -n monitoring port-forward svc/kube-prometheus-stack-prometheus 19090:9090
PROMETHEUS_URL=http://127.0.0.1:19090 GRAFANA_URL=http://grafana.localhost infrastructure/scripts/portal-run.sh
```

## GitHub access

With the three `GITHUB_*` variables, the portal can obtain a token for the
Orbit repository as its own GitHub App
([ADR-0021](../../docs/architecture/decisions/0021-portal-write-access.md)).
It uses the token to open two kinds of pull request:
[creating an application](#creating-an-application) and
[promoting one to prod](#promoting-to-prod).
`GET /api/self-service` reports whether the portal can get one.

- None of the variables set: read-only, `not configured`. Some of them set, a
  key that does not parse or a malformed repository name: the portal does not
  start, and the error names the variable, never its value.
- The token is limited to that repository and to contents and pull requests
  write. It is requested on first use, kept in memory and replaced 5 minutes
  before it expires. Each request to GitHub has a 5 s timeout. After a
  failure, GitHub is not asked again for 30 s.
- GitHub being unreachable changes only `/api/self-service`, to
  `unavailable`: `/healthz`, `/readyz` and the catalogue do not depend on it.
- The key, the JWT and the token are never logged or returned. An error from
  GitHub is reported by its HTTP status only.
- It uses the standard library: one RS256 signature and two requests for a
  token, seven more to create an application, ten to promote one.

Creating the app, encrypting its key, rotation and suspension:
[GitHub App for the portal](../../docs/deployment/portal-github-app.md).

## Creating an application

**Create application**, in the menu, opens the form for a new application in
dev. Sending it opens a pull request and shows its link. The form is there only
when `GET /api/self-service` says `ready`; otherwise a line says why it is not.
The form does not repeat the rules: the server checks the values, and each of
its errors is shown next to its field.

The form uses `POST /api/apps`. The portal only creates a branch and opens the
pull request: it never merges, never enables auto-merge and never writes to
`main` (ADR-0021). A person merges.

```sh
curl -s http://127.0.0.1:8080/api/apps -H 'Content-Type: application/json' \
  -d '{"name":"shop","team":"web","image":"ghcr.io/<owner>/shop","tag":"30aad4c","port":3000,"size":"medium","route":true}'
```

| Field | Rule | Default |
|---|---|---|
| `name` | Lowercase letters, digits and `-`, starting with a letter, not ending with `-`, at most 40 characters | required |
| `team` | The same, at most 63 characters | required |
| `image` | Lowercase repository with its registry, without a tag | required |
| `tag` | Commit SHA: 7 to 40 lowercase hexadecimal characters | required |
| `port` | 1024 to 65535, except 9090, the chart's metrics port | `8080` |
| `size` | `small`, `medium` or `large` | `small` |
| `route` | `true` for a route at `<name>.dev.<baseDomain>` | `false` |

The contract is the chart's `values.schema.json`. The rules are repeated in
`create.go`, and `TestRulesMatchTheChart` fails when they, or the defaults,
differ from the chart. Everything else the chart offers (`env`, secrets,
`gitSync`, `kubernetesApi`, prod) stays a hand-written pull request. A created
application has no image workflow either
([Applications](../../docs/deployment/applications.md#from-the-portal)).

The pull request has one commit, on the branch `portal/create-app/<name>` made
from the current `main` as GitHub reports it, with
`gitops/apps/<name>/orbit.yaml` and `gitops/apps/<name>/env/dev.yaml`. Values
equal to the chart's defaults are left out. The portal does not check that the
image exists or is public, and the pull request says so.

| Answer | When |
|---|---|
| 201 `{"number":…,"url":…}` | The pull request is open |
| 400 `{"error":…,"fields":{"<field>":…}}` | Some fields are not valid, with a message for each; without `fields`, the body is not the expected JSON object |
| 409 `{"error":…}`, with `branch` and `url` when known | The application is on `main`, or its branch or pull request exists. Nothing is overwritten |
| 413, 415 `{"error":…}` | The body is larger than 4 KiB, or not `application/json` |
| 502 `{"error":…}` | GitHub refused a request or did not answer. With `branch`, the branch was, or may have been, created without a pull request: open one from it, or delete it |
| 503 `{"error":…,"status":…}` | Self-service is `not configured` or `unavailable` |

An answer takes at most 25 s. GitHub's own error messages are never passed on;
the portal's log has the step that failed and the HTTP status.

After a pull request is closed without merging, delete its branch: until then
the same name answers 409.

## Promoting to prod

**Promote to prod**, on an application's page, opens the pull request that
copies the image tag of `env/dev.yaml` to `env/prod.yaml`
([ADR-0004](../../docs/architecture/decisions/0004-environments-and-promotion.md)).
Merging it is the approval, and it is a person's decision: the portal only
creates the branch and the pull request, as for an application.

The button works when `GET /api/self-service` says `ready` and dev and prod
both have a tag, and not the same one; otherwise it says why it does not.
Before anything is sent, the next page shows
the tag prod has and the tag it will get, with a warning when dev is not Synced
and Healthy or its status is unknown. The status can be a few minutes behind
Git, so it does not prove that dev already runs the tag. If dev has a newer tag
by then, the page shows that one and asks again.

The button uses `POST /api/apps/{name}/promote`:

```sh
curl -s http://127.0.0.1:8080/api/apps/orbit-demo/promote \
  -H 'Content-Type: application/json' -d '{"tag":"30aad4c"}'
```

`tag` is the dev tag the user saw. If dev has another one by now, nothing is
promoted and the answer has the new tag.

- Both files are read from GitHub, at the head of `main`, not from the
  portal's own copy.
- Only the value of `image.tag` changes, and it is written in quotes. Every
  other byte stays, comments included. A file where that is not possible, for
  example because the tag has a YAML anchor, is refused.
- The branch is `portal/promote/<name>`, so each application has one open
  promotion at a time.
- The pull request has both tags, a link to the changes between them when both
  are commits of this repository, dev's live status at that moment, or
  "unknown", and how to roll back. The status does not stop a promotion: the
  reviewer decides.

| Answer | When |
|---|---|
| 201 `{"number":…,"url":…}` | The pull request is open |
| 400 `{"error":…,"fields":{"<field>":…}}` | The name or the tag is not valid; without `fields`, the body is not the expected JSON object |
| 404 `{"error":…}` | The application is not on `main` |
| 409 `{"error":…}`, with `branch` and `url` when known | A promotion is open, or its branch exists; the application has no `env/dev.yaml` or no `env/prod.yaml`; prod already has the tag; a file is not as expected. With `tag`, dev now has that tag instead |
| 413, 415, 502, 503 | As for [creating an application](#creating-an-application) |

The first `env/prod.yaml` of an application is a hand-written pull request.
GitHub deletes the branch when the pull request is merged. After closing one
without merging, delete the branch: until then the next promotion answers 409.

## Who can send requests

The portal has no sign-in, so two checks around every route keep a page open
in the user's browser from acting through it:

- **`Host`**: a request whose `Host` is neither `PORTAL_HOST` nor `localhost`,
  `127.0.0.1` or `[::1]` is refused with 421. The port is not compared. This
  stops DNS rebinding, where another site's name is made to resolve to this
  machine: for the browser that is the same origin, but `Host` still holds the
  other name. `/healthz` and `/readyz` answer any `Host`, because the kubelet
  probes the pod by its IP address.
- **Origin**: every request that is not `GET`, `HEAD` or `OPTIONS` is refused
  with 403 when a browser sends it from another origin (Go's
  `http.CrossOriginProtection`). A `GET` handler must therefore never change
  anything.

In the cluster, `PORTAL_HOST` is set in
`gitops/apps/orbit-portal/env/<env>.yaml` to the hostname of that
environment's route. Without it the page answers 421 there. No other
application needs it.

## Container image

`Dockerfile`, build context `apps/orbit-portal/`: the frontend is built with
Node.js 26, the backend with Go 1.27, and both are copied into
`distroless/static-debian13:nonroot`, run as UID 65532 (each base image
pinned by digest). The image is about 19 MB.

```sh
docker build --build-arg VERSION=$(git rev-parse --short HEAD) -t orbit-portal:local apps/orbit-portal
docker run --rm --read-only -e BIND_ADDRESS=0.0.0.0 -e ORBIT_REPO_DIR=/repo \
  -v "$PWD:/repo:ro" -p 127.0.0.1:8080:8080 orbit-portal:local
```

Measured 2026-12-28 with that command and 50 requests: about 6 MiB of
memory, peak 8 MiB.

## Shutdown

On SIGTERM or Ctrl-C:

1. `/readyz` answers 503.
2. For 5 s the portal keeps serving, so Kubernetes can remove the pod from its
   endpoints before it stops listening. It closes each application connection
   after its request, so clients reconnect to a pod that is still ready.
3. It stops listening. Requests still in flight get up to 10 s to finish.

A second signal ends the process at once. If a server fails, the portal stops
without the 5 s. Both values are fixed, and stay within the 30 s the chart
gives a pod. After a failed liveness probe the chart gives only 5 s, so
Kubernetes kills the portal before requests in flight get their 10 s.

## Test it

```sh
cd apps/orbit-portal && go test -race ./...
cd apps/orbit-portal/web && npm test
```
