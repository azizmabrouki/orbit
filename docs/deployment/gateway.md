# Gateway

Traffic from the host reaches applications in the cluster through the
Kubernetes Gateway API
([ADR-0005](../architecture/decisions/0005-gateway-api-with-traefik.md)).
The platform owns one shared Gateway; Traefik implements it. Applications
attach routes to the Gateway and never configure Traefik directly.

## Traffic path

```text
host 127.0.0.1:80
  → k3d load balancer (container k3d-orbit-serverlb, port 80)
  → ServiceLB (pod svclb-traefik-* in kube-system)
  → Service traefik/traefik (LoadBalancer, port 80)
  → Traefik pod, entry point "web" (container port 8000)
  → Gateway orbit-system/orbit, listener "web"
  → HTTPRoutes attached to it, matched by hostname (<app>.<env>.<baseDomain>)
  → the application's Service
```

Hostnames are `<app>.<env>.<baseDomain>`. The base domain is set once, in
`gitops/platform/values.yaml`; locally it is `localhost`. Hostnames under
`localhost` resolve to the host itself on most systems, so
`http://<app>.<env>.localhost` needs no DNS or `/etc/hosts` entry. There is
no TLS yet (deferred by ADR-0005): only plain HTTP on port 80.

Traefik accepts connections on its `web` entry point from anywhere, and on its metrics
port only from Prometheus ([Network rules](../operations/network.md)).

The host publishes port 80 on `127.0.0.1` only, so applications answer on
this machine and not from the rest of the network
([ADR-0021](../architecture/decisions/0021-portal-write-access.md)).

## Components

Three platform components, each a directory under `gitops/platform/`
managed by Argo CD ([Bootstrap](bootstrap.md)):

| Application | Directory | What it installs |
|---|---|---|
| `gateway-api` | `gitops/platform/gateway-api/` | The Gateway API CRDs, standard channel, from the Gateway API project's repository at an exact release tag (`config/crd/standard`). |
| `traefik` | `gitops/platform/traefik/` | Traefik from its upstream chart at an exact version, in namespace `traefik`, with the GatewayClass `traefik`. |
| `gateway` | `gitops/platform/gateway/` | The namespace `orbit-system` and the Gateway `orbit` (plain manifests in `manifests/`). |

The versions are written once, in each `application.yaml`; a pull request
that changes one upgrades the component
([ADR-0015](../architecture/decisions/0015-upstream-charts-and-images-for-platform-components.md)).

`gateway-api` never prunes: removing a CRD from Git must not delete it from
the cluster, because deleting a CRD deletes every Gateway and route of that
kind. Removing the CRDs is a deliberate manual step.

## The shared Gateway

| Field | Value |
|---|---|
| Name and namespace | `orbit` in `orbit-system` |
| GatewayClass | `traefik` (controller `traefik.io/gateway-controller`) |
| Listener | `web`: HTTP, port 8000 (Traefik's `web` entry point), no hostname |
| Routes allowed from | every namespace (`allowedRoutes.namespaces.from: All`) |

The listener has no hostname, so it accepts any host; each route carries
its own hostnames. Routes are accepted from every namespace because each
application environment has its own namespace; restricting this belongs to
the security work, not to the routing layer.

The listener port is the port Traefik listens on inside its pod (8000), not
the Service port (80). With Traefik, a listener port must match one of its
entry points; any other port is rejected.

The Gateway is a platform manifest, not created by the Traefik chart (the
chart's own Gateway is turned off). Replacing Traefik with another Gateway
API implementation would change the GatewayClass, not the Gateway or the
routes.

## Attaching an application

An application attaches an `HTTPRoute` to the Gateway by name and
namespace. Golden Path workloads get it from the `orbit-app` chart
(`helm/orbit-app/templates/httproute.yaml`) when `route.enabled` is true,
which renders:

```yaml
spec:
  parentRefs:
    - name: orbit
      namespace: orbit-system
  hostnames:
    - "<app>.<env>.<baseDomain>"
```

Developers do not write routes themselves: Argo CD deploys each
application and environment from `gitops/apps/`, and the chart's
NetworkPolicy admits only Traefik to the application port. See
[Applications](applications.md).

One platform component has a route too: Grafana, at `grafana.<baseDomain>`, from
its own chart. It is the only one with a login of its own, and it is plain HTTP
on this machine only: see [Observability](../operations/observability.md#open-grafana).

## Standard resources only

Orbit uses only standard-channel Gateway API resources (`GatewayClass`,
`Gateway`, `HTTPRoute`, and the other kinds in the standard install).
Traefik-specific resources (`IngressRoute`, `Middleware`, `TraefikService`
and the rest of `traefik.io` and `hub.traefik.io`) are not installed and
not used:

- the chart's own CRDs are skipped (`skipCrds` on the `traefik`
  Application);
- Traefik's Kubernetes CRD and Ingress providers are off, so it reads only
  Gateway API resources;
- the Gateway API CRDs come from the Gateway API project, not from the
  Traefik chart.

This keeps routes portable to any Gateway API implementation. The standard
install also adds the Gateway API project's `safe-upgrades`
ValidatingAdmissionPolicy, which refuses experimental-channel or older
Gateway API CRDs on top of the installed ones.

Traefik's dashboard is off and its API has no route, so neither is
reachable. Only the `web` entry point is exposed on the Service; the
`websecure` entry point is turned off until TLS is added. Traefik's
metrics entry point (9100), which Prometheus scrapes, and its health endpoint
(`/ping` on 8080) stay inside the pod network. Traefik's check for new releases is off
(`global.checkNewVersion: false`): versions are pinned in Git and upgraded
by pull request, and the platform makes no unrequested outbound calls.

## Checking it

```sh
kubectl --context k3d-orbit -n argocd get applications gateway-api traefik gateway
kubectl --context k3d-orbit get gatewayclass traefik
kubectl --context k3d-orbit get gateway -A
kubectl --context k3d-orbit -n orbit-system get gateway orbit \
  -o jsonpath='{range .status.conditions[*]}{.type}={.status} {.reason}{"\n"}{end}'
```

A working Gateway reports `Accepted=True` and `Programmed=True`, and its
`ADDRESS` is the external IP of the `traefik` Service. The GatewayClass
reports `Accepted=True`. Each listener also has conditions, and an
`attachedRoutes` count:

```sh
kubectl --context k3d-orbit -n orbit-system get gateway orbit \
  -o jsonpath='{range .status.listeners[*]}{.name}: {.attachedRoutes} route(s){"\n"}{end}'
```

From the host:

```sh
curl -s -o /dev/null -w '%{http_code}\n' http://localhost/
curl -s -o /dev/null -w '%{http_code}\n' http://anything.dev.localhost/
```

## What returns 404, and why

Traefik answers every request on port 80. When no route matches the
request's host and path, it returns its own `404 page not found`. That
happens when:

- no HTTPRoute matches (`http://anything.dev.localhost/` above);
- the hostname has no route (`http://localhost/`, or a typo in
  `<app>.<env>.<baseDomain>`);
- the path is not served by the application, such as `/metrics`, which is
  only on the metrics port and never routed;
- the route exists but is not attached: check the route's
  `status.parents[*].conditions` for `Accepted=False` (wrong Gateway name
  or namespace, for example).

A `404` therefore means Traefik is reachable. A refused connection means
it is not: see the table below.

## Troubleshooting

| Symptom | Likely cause |
|---|---|
| `traefik` or `gateway` sync fails: `one or more synchronization tasks are not valid`, with `GatewayClass` or `Gateway` `not found` | The Gateway API CRDs are not installed yet. Both Applications retry for about 23 minutes; if they do not recover, check the `gateway-api` Application. After that, see [When Argo CD has stopped trying](bootstrap.md#when-argo-cd-has-stopped-trying). |
| Gateway `Accepted=False`, listener reason `UnsupportedValue` or `PortUnavailable` | The listener port does not match a Traefik entry point (8000 for `web`). |
| Gateway `Programmed=False` or no `ADDRESS` | The `traefik` Service has no external IP: check the `svclb-traefik-*` pods in `kube-system`. |
| `curl http://localhost` refused | The Service has no external IP, or host port 80 is taken by another process. |
| An application answers on this machine but not from another device | Intended: port 80 is published on `127.0.0.1` only. |
| Traefik logs errors about `IngressRoute` or `Middleware` | The Kubernetes CRD provider is enabled while its CRDs are skipped: it must stay off. |
| Gateway API CRDs `OutOfSync` on annotations | `ServerSideApply=true` missing from `gitops/platform/gateway-api/application.yaml`. |
