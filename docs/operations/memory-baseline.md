# Memory baseline

Orbit has an explicit resource budget
([ADR-0013](../architecture/decisions/0013-16-gb-host-baseline-and-resource-budget.md),
amending [ADR-0001](../architecture/decisions/0001-local-first-zero-cost-runtime.md)):

| Scope | Budget |
|---|---|
| Core platform | at most **2.5 GiB** (2560 MiB) |
| Observability (metrics and logs) | at most **2 GiB** |
| Policy enforcement (Kyverno) | at most **0.5 GiB** |
| Everything enabled | at most **5 GiB** |

The reference host has 16 GB of RAM, with at least 6 GiB available to
containers. Measurements are compared with the budget, not with the memory
that happens to be free on the machine that took them
([ADR-0012](../architecture/decisions/0012-native-linux-development-environment.md)).

## Budget table

| Date | State | k3d containers (`docker stats`) | Node (`kubectl top nodes`) | Core budget | Share of core budget |
|---|---|---|---|---|---|
| 2026-10-01 | Empty cluster, idle (previous 8 GB machine) | **494 MiB** (server 480 MiB + load balancer 14 MiB) | 490 MiB | 1536 MiB (ADR-0001) | 32 % |
| 2026-10-03 | Empty cluster + orbit-demo (dev, 1 replica), idle (previous 8 GB machine) | **513 MiB** (server 500 MiB + load balancer 13 MiB) | 501 MiB | 1536 MiB (ADR-0001) | 33 % |
| 2026-12-02 | Empty cluster, idle | **461 MiB** (server 451 MiB + load balancer 10 MiB) | 451 MiB | 2560 MiB | 18 % |
| 2026-12-02 | Empty cluster + orbit-demo dev (1 replica), idle | **497 MiB** (server 487 MiB + load balancer 10 MiB) | 486 MiB | 2560 MiB | 19 % |
| 2026-12-02 | Empty cluster + orbit-demo dev (1 replica) + prod (2 replicas), idle | **528 MiB** (server 518 MiB + load balancer 10 MiB) | 521 MiB | 2560 MiB | 21 % |
| 2026-12-04 | Empty cluster + Argo CD, idle | **1155 MiB** (server 1144 MiB + load balancer 11 MiB) | 1137 MiB | 2560 MiB | 45 % |

The 2026-10 rows were measured on the previous development machine (8 GB
RAM) against ADR-0001's 1.5 GiB core budget. They are kept as history and
not re-computed against ADR-0013. Rows are added as components are installed.

## Allocations

ADR-0013 gives each core component a planning allocation. Each is replaced
by a measurement when the component is installed.

| Component | ADR-0013 planning allocation | Latest measurement |
|---|---|---|
| K3s node and k3d load balancer | 640 MiB | 461 MiB (empty cluster, idle, 2026-12-02) |
| Applications: orbit-demo (1 replica in dev, 2 in prod) | 384 MiB | 8 Mi for the three pods (`kubectl top pods`); the k3d containers grew by 67 MiB from the empty cluster (2026-12-02) |
| Argo CD | 768 MiB | 2026-12-04: 246 Mi for its five containers at idle (`kubectl top pods`); memory limits add up to 672 MiB; the k3d containers grew by 694 MiB from the empty cluster. See [the per-container table](#argo-cd-per-container) |
| Traefik | 128 MiB | Not installed yet |
| SOPS operator | 64 MiB | Not installed yet |
| Developer portal | 128 MiB | Not installed yet |

## Method

1. Record host `free -m` before creating the cluster.
2. Create the cluster with `infrastructure/scripts/cluster-create.sh`.
3. Let it idle for 5 minutes.
4. Record `docker stats --no-stream` for every k3d container (server and load
   balancer), `kubectl top nodes` and `kubectl top pods -A`.
5. Record host `free -m` again, and check that swap use did not grow.

The budget figure is the sum of the k3d containers' memory usage from
`docker stats`, since that is what the cluster costs the host.

## 2026-10-01 — empty cluster, idle (previous 8 GB machine)

**Environment**

- Machine: laptop, Intel i5-13420H (12 threads), 7.7 GB RAM (6.9 GiB usable),
  Ubuntu 26.04.1 LTS, kernel 7.0.0-38-generic, Docker Engine 29.8.2 (no VM).
- Tools: k3d v5.9.0, K3s v1.36.5+k3s1 (`rancher/k3s:v1.36.5-k3s1`),
  kubectl 1.35.9.
- Cluster: as defined in `infrastructure/k3d/orbit.yaml` (1 server, bundled
  Traefik disabled, nothing installed on top).
- Also running on the host: the desktop session, an IDE and other desktop
  applications; no other containers.

**Host before creating the cluster** (`free -m`, 22:29)

```
               total        used        free      shared  buff/cache   available
Mem:            7091        5203         222         601        2494        1887
Swap:           4095        2914        1181
```

**After 5 minutes idle** (22:40)

`docker stats --no-stream`:

| Container | Memory | CPU |
|---|---|---|
| k3d-orbit-server-0 | 480 MiB | 10.4 % |
| k3d-orbit-serverlb | 14.3 MiB | 0.0 % |
| **Total** | **494 MiB** | |

`kubectl top nodes`:

| Node | CPU | Memory |
|---|---|---|
| k3d-orbit-server-0 | 94m | 490 Mi |

`kubectl top pods -A`:

| Namespace | Pod | CPU | Memory |
|---|---|---|---|
| kube-system | coredns | 4m | 16 Mi |
| kube-system | local-path-provisioner | 1m | 15 Mi |
| kube-system | metrics-server | 11m | 27 Mi |

Host `free -m` afterwards:

```
               total        used        free      shared  buff/cache   available
Mem:            7091        5557         218         914        2522        1534
Swap:           4095        4095           0
```

**Reading**

- The empty cluster uses about **494 MiB, roughly a third of the 1.5 GiB core
  budget**, leaving about 1 GiB for the core platform components (Argo CD,
  Traefik, the secrets operator and the workloads).
- Almost all of it is the K3s server process itself (API server, controller
  manager, scheduler, kubelet, containerd and the embedded datastore). The
  three system pods together use under 60 Mi.
- Host memory is not representative: with the desktop applications open, the
  host was already using swap before the cluster existed and swap was full
  afterwards. This does not affect the comparison with the budget, but
  closing other applications before later measurements gives more stable
  numbers.

## 2026-10-03 — empty cluster + orbit-demo (dev, 1 replica), idle (previous 8 GB machine)

**Environment**

- Same machine and tools as the first measurement, plus Helm 4.3.0.
- Cluster: created fresh with `infrastructure/scripts/cluster-create.sh`.
- Workload: orbit-demo `7fe862e`, installed once with the Golden Path chart
  (`helm/orbit-app`) into `orbit-demo-dev` from
  `gitops/apps/orbit-demo/orbit.yaml` and `env/dev.yaml`, size `small`
  (64Mi request, 128Mi limit), routing off. Nothing else installed.
- Also running on the host: the desktop session, an IDE and other desktop
  applications; no other containers.

**Host before creating the cluster** (`free -m`, 12:44)

```
               total        used        free      shared  buff/cache   available
Mem:            7091        4000         734         563        3216        3091
Swap:           4095        2671        1424
```

**After 5 minutes idle** (12:51, the orbit-demo pod Ready since 12:45)

`docker stats --no-stream`:

| Container | Memory | CPU |
|---|---|---|
| k3d-orbit-server-0 | 500.1 MiB | 9.5 % |
| k3d-orbit-serverlb | 13.3 MiB | 0.0 % |
| **Total** | **513 MiB** | |

`kubectl top nodes`:

| Node | CPU | Memory |
|---|---|---|
| k3d-orbit-server-0 | 108m | 501 Mi |

`kubectl top pods -A`:

| Namespace | Pod | CPU | Memory |
|---|---|---|---|
| kube-system | coredns | 4m | 24 Mi |
| kube-system | local-path-provisioner | 1m | 16 Mi |
| kube-system | metrics-server | 8m | 22 Mi |
| orbit-demo-dev | orbit-demo | 1m | 4 Mi |

Host `free -m` afterwards:

```
               total        used        free      shared  buff/cache   available
Mem:            7091        4381         412         680        3278        2709
Swap:           4095        2542        1553
```

**Reading**

- With orbit-demo running, the cluster uses about **513 MiB, a third of the
  1.5 GiB core budget**.
- orbit-demo itself uses **4 Mi**, far below its `small` request (64Mi).
  The difference from the empty-cluster row (+19 MiB) is mostly the K3s
  server's own run-to-run variation, not the workload: a repeat
  empty-cluster measurement on 2026-10-01 gave 537 MiB.
- For budgeting, an application costs what its size reserves rather than
  what it uses at idle: a `small` application reserves 64Mi and may grow to
  128Mi.

## 2026-12-02 — 16 GB reference host

The three states below were measured one after another on one cluster:
created fresh, measured empty, then orbit-demo dev installed and measured,
then orbit-demo prod installed and measured. Each state idled for 5 minutes
before the measurement.

**Environment**

- Machine: laptop, Intel i5-10300H (8 threads), 16 GB RAM (15.4 GiB usable),
  11.7 GiB swap, Ubuntu 26.04.1 LTS, kernel 7.0.0-44-generic, Docker Engine
  29.10.1 (no VM).
- Tools: k3d v5.9.0, K3s v1.36.5+k3s1 (`rancher/k3s:v1.36.5-k3s1`),
  kubectl 1.35.11, Helm 4.3.2.
- Cluster: as defined in `infrastructure/k3d/orbit.yaml` (1 server, bundled
  Traefik disabled). The k3d containers have no memory limit.
- Workload (states 2 and 3): orbit-demo `7fe862e`, installed with the Golden
  Path chart (`helm/orbit-app`) from `gitops/apps/orbit-demo/orbit.yaml` and
  `env/dev.yaml` or `env/prod.yaml`, size `small` (64Mi request, 128Mi limit),
  routing off.
- Also running on the host: the desktop session, an IDE and another desktop
  application; no other containers.

**Host before creating the cluster** (`free -m`, 10:56)

```
               total        used        free      shared  buff/cache   available
Mem:           15804        7124        3267         593        6997        8679
Swap:          11997        2213        9784
```

### State 1 — empty cluster, idle

Cluster ready at 10:57; measured at 11:02.

`docker stats --no-stream`:

| Container | Memory | CPU |
|---|---|---|
| k3d-orbit-server-0 | 451.4 MiB | 13.3 % |
| k3d-orbit-serverlb | 10.0 MiB | 0.0 % |
| **Total** | **461 MiB** | |

`kubectl top nodes`:

| Node | CPU | Memory |
|---|---|---|
| k3d-orbit-server-0 | 103m | 451 Mi |

`kubectl top pods -A`:

| Namespace | Pod | CPU | Memory |
|---|---|---|---|
| kube-system | coredns | 4m | 14 Mi |
| kube-system | local-path-provisioner | 1m | 7 Mi |
| kube-system | metrics-server | 7m | 20 Mi |

Host `free -m` afterwards:

```
               total        used        free      shared  buff/cache   available
Mem:           15804        7434        2664         572        7272        8369
Swap:          11997        2074        9923
```

**Reading**

- The empty cluster uses **461 MiB, 18 % of the 2560 MiB core budget**, and
  is within its 640 MiB planning allocation (K3s node and k3d load balancer).
- The three system pods together use 41 Mi; the rest is the K3s server
  process.

### State 2 — + orbit-demo dev (1 replica), idle

orbit-demo dev Ready at 11:02; measured at 11:07.

`docker stats --no-stream`:

| Container | Memory | CPU |
|---|---|---|
| k3d-orbit-server-0 | 486.7 MiB | 8.0 % |
| k3d-orbit-serverlb | 10.1 MiB | 0.0 % |
| **Total** | **497 MiB** | |

`kubectl top nodes`:

| Node | CPU | Memory |
|---|---|---|
| k3d-orbit-server-0 | 110m | 486 Mi |

`kubectl top pods -A`:

| Namespace | Pod | CPU | Memory |
|---|---|---|---|
| kube-system | coredns | 4m | 14 Mi |
| kube-system | local-path-provisioner | 1m | 8 Mi |
| kube-system | metrics-server | 10m | 22 Mi |
| orbit-demo-dev | orbit-demo | 1m | 3 Mi |

Host `free -m` afterwards:

```
               total        used        free      shared  buff/cache   available
Mem:           15804        7449        2618         576        7309        8355
Swap:          11997        2074        9923
```

**Reading**

- With orbit-demo dev running, the cluster uses **497 MiB, 19 % of the core
  budget**, 36 MiB more than the empty cluster.
- The orbit-demo pod itself uses 3 Mi; the rest of the increase is in the
  K3s server container, outside the pod.

### State 3 — + orbit-demo prod (2 replicas), idle

orbit-demo prod Ready at 11:07; measured at 11:12. This is the application
set that ADR-0013 allocates 384 MiB for.

`docker stats --no-stream`:

| Container | Memory | CPU |
|---|---|---|
| k3d-orbit-server-0 | 518.4 MiB | 7.2 % |
| k3d-orbit-serverlb | 10.1 MiB | 0.0 % |
| **Total** | **528 MiB** | |

`kubectl top nodes`:

| Node | CPU | Memory |
|---|---|---|
| k3d-orbit-server-0 | 114m | 521 Mi |

`kubectl top pods -A`:

| Namespace | Pod | CPU | Memory |
|---|---|---|---|
| kube-system | coredns | 4m | 14 Mi |
| kube-system | local-path-provisioner | 1m | 7 Mi |
| kube-system | metrics-server | 7m | 23 Mi |
| orbit-demo-dev | orbit-demo | 1m | 3 Mi |
| orbit-demo-prod | orbit-demo (replica 1) | 1m | 2 Mi |
| orbit-demo-prod | orbit-demo (replica 2) | 1m | 3 Mi |

Host `free -m` afterwards:

```
               total        used        free      shared  buff/cache   available
Mem:           15804        7514        2545         581        7321        8289
Swap:          11997        2059        9938
```

**Reading**

- With all three orbit-demo replicas running, the cluster uses **528 MiB,
  21 % of the 2560 MiB core budget**, 67 MiB more than the empty cluster.
- The three orbit-demo pods use 8 Mi together, far below the 384 MiB
  allocated for them (their memory limits). Their requests reserve 192 Mi.
- No measurement exceeds its ADR-0013 allocation.
- The host did not come under memory pressure: swap use did not grow during
  the measurements (2213 MiB before, 2059 MiB after).

## 2026-12-04 — empty cluster + Argo CD, idle

**Environment**

- Same machine and tools as 2026-12-02 (kubectl 1.35.11, Helm 4.3.2).
- Cluster: created fresh by `infrastructure/scripts/bootstrap.sh`
  (`cluster-delete.sh` first), which installed Argo CD v3.6.4 (chart
  `argo-cd` 10.20.4, values `gitops/platform/argocd/values.yaml`) and the
  root Application. Argo CD manages only itself; nothing else is installed.
- Also running on the host: the desktop session, an IDE and other desktop
  applications; no other containers. The host was under memory pressure
  before the cluster existed (5.3 GiB of swap in use).

**Host before creating the cluster** (`free -m`, 15:22 UTC)

```
               total        used        free      shared  buff/cache   available
Mem:           15804       11785         725        1199        4995        4018
Swap:          11997        5304        6693
```

**During bootstrap** (15:22:21 to 15:24:28 UTC, `docker stats --no-stream`
sampled about every 3 seconds)

| Container | Peak memory | When |
|---|---|---|
| k3d-orbit-server-0 | **1255 MiB** | 15:24:11, during Argo CD's first sync of itself |
| k3d-orbit-serverlb | 12 MiB | |

An earlier fresh bootstrap the same day, with the initial values, peaked
at 1254 MiB at the same stage.

**After 5 minutes idle** (15:29 UTC, `root` and `argocd` Synced and Healthy
since 15:24)

`docker stats --no-stream`:

| Container | Memory | CPU |
|---|---|---|
| k3d-orbit-server-0 | 1144 MiB | 12.7 % |
| k3d-orbit-serverlb | 11.2 MiB | 0.0 % |
| **Total** | **1155 MiB** | |

`kubectl top nodes`:

| Node | CPU | Memory |
|---|---|---|
| k3d-orbit-server-0 | 123m | 1137 Mi |

`kubectl top pods -A`:

| Namespace | Pod | CPU | Memory |
|---|---|---|---|
| argocd | argocd-application-controller | 5m | 149 Mi |
| argocd | argocd-applicationset-controller | 1m | 26 Mi |
| argocd | argocd-redis | 3m | 6 Mi |
| argocd | argocd-repo-server | 1m | 36 Mi |
| argocd | argocd-server | 2m | 29 Mi |
| kube-system | coredns | 3m | 13 Mi |
| kube-system | local-path-provisioner | 1m | 7 Mi |
| kube-system | metrics-server | 8m | 19 Mi |

Host `free -m` afterwards:

```
               total        used        free      shared  buff/cache   available
Mem:           15804       11476         665        1070        5257        4328
Swap:          11997        5211        6786
```

### Argo CD per container

Idle is `kubectl top pods -n argocd --containers` at 15:29 UTC (and, in
brackets, an earlier fresh bootstrap the same day). Peak is the
container's cgroup `memory.peak` since it started, which covers the
bootstrap and the first sync.

| Container | Idle | Peak | Request | Limit |
|---|---|---|---|---|
| application-controller | 149 Mi (93 Mi) | 262 Mi | 160 Mi | 320 Mi |
| repo-server | 36 Mi (30 Mi) | 94 Mi | 48 Mi | 128 Mi |
| server | 29 Mi (29 Mi) | 52 Mi | 32 Mi | 96 Mi |
| applicationset-controller | 26 Mi (27 Mi) | 36 Mi | 32 Mi | 64 Mi |
| redis | 6 Mi (5 Mi) | 7 Mi | 8 Mi | 64 Mi |
| **Total** | **246 Mi** | | **280 Mi** | **672 Mi** |

Two short-lived containers also have requests and limits but are not
counted in the total: the repo server's `copyutil` init container
(16 Mi / 32 Mi) and the Redis secret-init Job (32 Mi / 64 Mi), which runs
before each sync of Argo CD.

**Reading**

- With Argo CD running, the cluster uses **1155 MiB, 45 % of the 2560 MiB
  core budget**, 694 MiB more than the empty cluster (461 MiB). That is
  within Argo CD's 768 MiB allocation.
- Argo CD's own containers use 246 Mi at idle. The rest of the increase is
  outside the pods, in the K3s server container: the API server and
  datastore holding Argo CD's custom resources and serving its watches,
  and containerd holding its images.
- Requests are the highest idle usage measured, rounded up. Limits are at
  least twice the request and above the measured peak: the application
  controller peaks at about 1.75 times its idle usage while it builds its
  cluster cache and syncs, and the repo server at about 2.6 times while it
  renders the `argo-cd` chart. The limits add up to 672 MiB, within the
  768 MiB allocation.
- The server container peaked at 1255 MiB during bootstrap, 111 MiB above
  its idle usage.
- No container restarted; swap use did not grow during the measurement
  (5304 MiB before, 5211 MiB after).

