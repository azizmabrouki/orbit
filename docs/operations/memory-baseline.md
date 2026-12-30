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
| 2026-12-04 | Empty cluster + Argo CD, idle, node capped | **1276 MiB** (server 1266 MiB + load balancer 11 MiB) | 1262 Mi | 2560 MiB | 50 % |
| 2026-12-04 | Empty cluster + Argo CD + Traefik, idle | **1432 MiB** (server 1428 MiB + load balancer 3 MiB) | 1428 Mi | 2560 MiB | 56 % |
| 2026-12-06 | Argo CD + Traefik + orbit-demo dev (1 replica) and prod (2 replicas) through the ApplicationSet, idle | **1714 MiB** (server 1703 MiB + load balancer 11 MiB) | 1700 Mi | 2560 MiB | 67 % |
| 2026-12-06 | The previous row + sops-secrets-operator (one SopsSecret), idle | **1479 MiB** (server 1469 MiB + load balancer 10 MiB) | 1466 Mi | 2560 MiB | 58 % |
| 2026-12-28 | The previous row + the portal in dev, 10 Applications, new Argo CD limits, idle | **1573 MiB** (server 1563 MiB + load balancer 10 MiB) | 1559 Mi | 2560 MiB | 61 % |
| 2026-12-28 | The previous row + hello-orbit in dev and Prometheus (kube-prometheus-stack), idle | **2184 MiB** (server 2181 MiB + load balancer 3 MiB) | 2186 Mi | 5120 MiB (everything enabled) | 43 % |
| 2026-12-28 | The previous row + Grafana, idle | **2431 MiB** (server 2427 MiB + load balancer 4 MiB) | 2424 Mi | 5120 MiB (everything enabled) | 47 % |
| 2026-12-29 | The previous row + Loki and Alloy, idle | **3280 MiB** (server 3277 MiB + load balancer 3 MiB) | 3329 Mi | 5120 MiB (everything enabled) | 64 % |
| 2026-12-29 | The same 14 Applications on a new cluster, idle | **3417 MiB** (server 3391 MiB + load balancer 25 MiB) | 3395 Mi | 5120 MiB (everything enabled) | 67 % |
| 2026-12-29 | The previous row + Kyverno, 15 Applications, seven hours old, idle | **2981 MiB** (server 2978 MiB + load balancer 3 MiB) | 2982 Mi | 5120 MiB (everything enabled) | 58 % |
| 2026-12-30 | The same 15 Applications on a new cluster, idle | **3531 MiB** (server 3521 MiB + load balancer 10 MiB) | 3505 Mi | 5120 MiB (everything enabled) | 69 % |
| 2026-12-30 | The same 15 Applications on a second new cluster, idle | **3348 MiB** (server 3337 MiB + load balancer 11 MiB) | 3325 Mi | 5120 MiB (everything enabled) | 65 % |

The 2026-10 rows were measured on the previous development machine (8 GB
RAM) against ADR-0001's 1.5 GiB core budget. They are kept as history and
not re-computed against ADR-0013. Rows are added as components are installed.

From 2026-12-04 the k3d server node is capped at 6 GiB
([ADR-0016](../architecture/decisions/0016-node-memory-cap.md)). The cap is a
ceiling, not a reservation, so it does not change the figures above; but
from that date the node's memory capacity is the cap, not the host's
memory, and the percentages that `docker stats` and `kubectl top nodes`
print are shares of the cap: `docker stats` against the 6 GiB limit,
`kubectl top nodes` against the node's allocatable memory (`5918162Ki`,
the cap as k3d reports it minus the 512Mi hard eviction threshold). The
load balancer is not capped.

## Allocations

ADR-0013 gives each core component a planning allocation. Each is replaced
by a measurement when the component is installed.

| Component | ADR-0013 planning allocation | Latest measurement |
|---|---|---|
| K3s node and k3d load balancer | 640 MiB | 461 MiB (empty cluster, idle, 2026-12-02). 2026-12-30, with 15 Applications: the K3s process alone has 1363 MiB. See [At rest](#at-rest) |
| Applications: orbit-demo (1 replica in dev, 2 in prod) | 384 MiB | 2026-12-06, deployed by Argo CD and routed: 8 Mi for the three pods at idle (`kubectl top pods`), about 5 MiB peak each; requests 192 Mi, limits 384 Mi. See [the 2026-12-06 section](#2026-12-06--argo-cd--traefik--orbit-demo-dev-and-prod-idle) |
| Argo CD | 768 MiB, **896 MiB** since 2026-12-28 | 2026-12-28, with 11 Applications: 259 Mi for its five containers at idle (`kubectl top pods`); 351 Mi with Prometheus installed; memory limits add up to 896 MiB. 2026-12-29, with 14: 418 Mi at idle; 64 MiB of the limits moved from the repo server to the controller. See [Argo CD's memory moved to the controller](#2026-12-29--argo-cds-memory-moved-to-the-controller). During a fresh installation the controller peaked at 415 of 416 MiB: see [A fresh installation](#2026-12-29--a-fresh-installation). 2026-12-30, with 15: 416 Mi at idle, and a peak of the controller of 376 of 416 MiB during the installation. See [A new cluster with Kyverno](#2026-12-30--a-new-cluster-with-kyverno) |
| Traefik | 128 MiB | 2026-12-04: 21 Mi at idle, no routes (`kubectl top pods`); peak 26 MiB; limit 128 MiB; the k3d containers grew by 156 MiB from the previous row. See [Traefik per container](#traefik-per-container) |
| SOPS operator | 64 MiB | 2026-12-06: 18 Mi at idle with one SopsSecret (`kubectl top pods`); peak 21.9 MiB; request 32 Mi, limit 64 MiB. See [the sops-secrets-operator section](#2026-12-06--sops-secrets-operator-idle) |
| Developer portal | 128 MiB | 2026-12-28, dev, 1 replica, read-only: 12 Mi at idle (`kubectl top pods --containers`: `app` 6 Mi, `git-sync` 6 Mi); peak 8 MiB and 20 MiB since the pod started; requests 96 Mi. The limits add up to 192 MiB (`app` 128 Mi, `git-sync` 64 Mi), 64 MiB above the allocation, which was estimated for one container |
| Prometheus, Prometheus Operator, kube-state-metrics, node-exporter | 896 MiB | 2026-12-28, 7980 active series: 139 Mi at idle (`kubectl top pods`); requests 256 Mi; the limits add up to 640 MiB. See [Prometheus](#2026-12-28--prometheus) |
| Grafana | 192 MiB | 2026-12-28: 110 Mi at idle (`kubectl top pods`); 156 MiB while three dashboards refresh; request 96 Mi, limit 192 MiB. See [Grafana](#2026-12-28--grafana). With the Loki plugin, 2026-12-29: 120 Mi and 148 MiB |
| Loki | 384 MiB | 2026-12-29: 98 Mi at idle (`kubectl top pods`); 340 MiB during six large searches at once; request 128 Mi, limit 384 MiB. See [Loki and Alloy](#2026-12-29--loki-and-alloy) |
| Alloy | 256 MiB | 2026-12-29: 66 Mi at idle (`kubectl top pods`); 87 MiB while an application prints 40 MB at once; request 96 Mi, limit 160 MiB. See [Loki and Alloy](#2026-12-29--loki-and-alloy) |
| Kyverno | 512 MiB | 2026-12-29: 105 MiB of own memory after five minutes idle, 127 Mi in `kubectl top pods`; requests 192 Mi; the limits add up to 512 MiB. See [Kyverno](#2026-12-29--kyverno). 2026-12-30, with the signature check: 115 Mi at idle. See [A new cluster with Kyverno](#2026-12-30--a-new-cluster-with-kyverno) |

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

## 2026-12-04 — empty cluster + Argo CD, idle, node capped

**Environment**

- Same machine and tools as the earlier 2026-12-04 measurement.
- Cluster: created fresh by `infrastructure/scripts/bootstrap.sh`
  (`cluster-delete.sh` first) with the server node capped at 6 GiB
  (`options.runtime.serversMemory: 6g`) and the kubelet's hard eviction
  thresholds set to `memory.available<512Mi`, `imagefs.available<5%`,
  `nodefs.available<5%` (ADR-0016). Argo CD as before; it manages only
  itself.
- Docker settings on the server container: memory limit 6442450944 bytes
  (6 GiB), memory-plus-swap limit 12884901888 bytes (12 GiB), so the
  container may use up to 6 GiB of the host's swap beyond the cap. The
  load balancer has neither limit.
- The node reports `6442450Ki` of memory capacity (k3d gives the cap in
  thousands of bytes, which the kubelet reads as KiB, about 147 MiB above
  the real limit) and `5918162Ki` allocatable (capacity minus 512Mi).
- Host swap: a 4 GiB swap file (unused) and a 7.7 GiB zram device
  (5.1 GiB used), before and after the measurement.
- Also running on the host: the desktop session, an IDE and other desktop
  applications; no other containers.

**Host before creating the cluster** (`free -m`, 16:06 UTC)

```
               total        used        free      shared  buff/cache   available
Mem:           15804       12256         441        1140        4653        3547
Swap:          11997        4288        7709
```

**During bootstrap** (16:06:34 to 16:08:34 UTC, `docker stats --no-stream`
sampled about every 5 seconds)

| Container | Peak memory | When |
|---|---|---|
| k3d-orbit-server-0 | **1444 MiB** | 16:08:26, during Argo CD's first sync of itself |
| k3d-orbit-serverlb | 11 MiB | |

The server container's cgroup `memory.peak`, which also counts the page
cache (the images pulled during bootstrap), was 2475 MiB.

**After 5 minutes idle** (16:13 UTC, `root` and `argocd` Synced and Healthy
since 16:08)

`docker stats --no-stream`:

| Container | Memory | CPU |
|---|---|---|
| k3d-orbit-server-0 | 1266 MiB (1.236 GiB of 6 GiB, 20.6 %) | 7.2 % |
| k3d-orbit-serverlb | 10.6 MiB | 0.0 % |
| **Total** | **1276 MiB** | |

`kubectl top nodes`:

| Node | CPU | Memory |
|---|---|---|
| k3d-orbit-server-0 | 109m | 1262 Mi (21 % of allocatable) |

`kubectl top pods -A`:

| Namespace | Pod | CPU | Memory |
|---|---|---|---|
| argocd | argocd-application-controller | 6m | 139 Mi |
| argocd | argocd-applicationset-controller | 1m | 26 Mi |
| argocd | argocd-redis | 3m | 5 Mi |
| argocd | argocd-repo-server | 1m | 34 Mi |
| argocd | argocd-server | 2m | 29 Mi |
| kube-system | coredns | 2m | 16 Mi |
| kube-system | local-path-provisioner | 1m | 10 Mi |
| kube-system | metrics-server | 4m | 25 Mi |

Host `free -m` afterwards:

```
               total        used        free      shared  buff/cache   available
Mem:           15804       11408         743        1057        5131        4396
Swap:          11997        5203        6794
```

**Reading**

- With the node capped, the cluster uses **1276 MiB, 50 % of the 2560 MiB
  core budget**, and 21 % of the cap. The pods use about the same as in
  the uncapped run (284 Mi against 285 Mi); the difference from the
  uncapped total (1155 MiB) is in the K3s server container outside the
  pods, which varies from run to run. A fresh run earlier the same day,
  with the cap but before the eviction threshold was set, measured
  1108 MiB.
- The bootstrap peak (1444 MiB; 1534 MiB in the earlier capped run) is
  higher than in the two uncapped runs (1254 and 1255 MiB) but far below
  the eviction threshold, which starts about 5.6 GiB.
- Nothing was evicted or restarted, the node reported no memory pressure,
  and the container used no swap. Host swap use grew by 915 MiB between
  the two `free -m` readings while host RAM use fell by 848 MiB: the
  host's own applications, not the cluster, whose usage stayed below
  1.3 GiB.

## 2026-12-04 — empty cluster + Argo CD + Traefik, idle

**Environment**

- Same machine and tools as the earlier 2026-12-04 measurements; the node
  is capped as in the previous measurement (ADR-0016).
- Cluster: created fresh by `infrastructure/scripts/bootstrap.sh`
  (`cluster-delete.sh` first). Argo CD installs, from Git, the Gateway API
  CRDs (v1.7.0, standard channel), Traefik v3.8.0 (chart `traefik`
  43.0.0, values `gitops/platform/traefik/values.yaml`) and the shared
  Gateway `orbit`. No HTTPRoute exists yet, so Traefik routes nothing.
- Traefik's memory request was 48 Mi during this run; the request in Git
  (32 Mi) was set from this measurement. Requests do not change usage.
- Also running on the host: the desktop session, an IDE and other desktop
  applications; no other containers.

**Host before creating the cluster** (`free -m`, 17:31 UTC)

```
               total        used        free      shared  buff/cache   available
Mem:           15804       10771        2713        1011        3897        5032
Swap:          11997        5574        6423
```

**During bootstrap** (17:31:24 to 17:36:15 UTC, `docker stats --no-stream`
sampled about every 2 seconds)

| Container | Peak memory | When |
|---|---|---|
| k3d-orbit-server-0 | **1673 MiB** (1.634 GiB) | 17:35:21, while Argo CD synced Traefik |
| k3d-orbit-serverlb | 30 MiB | |

The bootstrap took 4 min 51 s, against about 2 min without Traefik: the
`traefik` Application's first sync ran before the CRDs existed, failed, and
succeeded on its first retry, after the Traefik image was pulled.

**After 5 minutes idle** (17:42 UTC, every Application Synced and Healthy
since 17:36)

`docker stats --no-stream`:

| Container | Memory |
|---|---|
| k3d-orbit-server-0 | 1428 MiB (1.395 GiB of 6 GiB) |
| k3d-orbit-serverlb | 3.4 MiB |
| **Total** | **1432 MiB** |

`kubectl top nodes`:

| Node | CPU | Memory |
|---|---|---|
| k3d-orbit-server-0 | 102m | 1428 Mi (24 % of allocatable) |

`kubectl top pods -A --containers`:

| Namespace | Pod | Container | CPU | Memory |
|---|---|---|---|---|
| argocd | argocd-application-controller | application-controller | 11m | 142 Mi |
| argocd | argocd-applicationset-controller | applicationset-controller | 1m | 26 Mi |
| argocd | argocd-redis | redis | 3m | 8 Mi |
| argocd | argocd-repo-server | repo-server | 2m | 55 Mi |
| argocd | argocd-server | server | 1m | 29 Mi |
| kube-system | coredns | coredns | 3m | 18 Mi |
| kube-system | local-path-provisioner | local-path-provisioner | 1m | 8 Mi |
| kube-system | metrics-server | metrics-server | 7m | 28 Mi |
| kube-system | svclb-traefik | lb-tcp-80 | 0m | 0 Mi |
| traefik | traefik | traefik | 1m | 21 Mi |

Host `free -m` afterwards:

```
               total        used        free      shared  buff/cache   available
Mem:           15804       11947         803        1056        4780        3856
Swap:          11997        4665        7332
```

### Traefik per container

Idle is `kubectl top pods -n traefik --containers` at 17:42 UTC. Peak is
the container's cgroup `memory.peak` since it started (17:36), which
covers its start and the first programming of the Gateway.

| Container | Idle | Peak | Request | Limit | Allocation |
|---|---|---|---|---|---|
| traefik | 21 Mi | 26 MiB | 32 Mi | 128 Mi | 128 MiB |

ServiceLB's `svclb-traefik` pod (`lb-tcp-80`) forwards the node's port 80
to the Service and uses under 1 Mi. It is created by K3s, not by Orbit,
and has no requests or limits.

**Reading**

- With Traefik, the cluster uses **1432 MiB, 56 % of the 2560 MiB core
  budget**, 156 MiB more than the previous row (1276 MiB).
- Traefik itself uses 21 Mi at idle with no routes, well within its
  128 MiB allocation. The request is the idle usage rounded up; the limit
  is the whole allocation, far above the peak, because Traefik's memory
  grows with routes and traffic, which start in the next step of the
  GitOps milestone. The chart sets `GOMEMLIMIT` to 90 % of the limit.
- The rest of the 156 MiB is outside Traefik: Argo CD's repo server
  (55 Mi against 36 Mi, after rendering a second chart), and the K3s
  server container outside the pods (the ten Gateway API CRDs and the
  Traefik image), which varies from run to run by about 100 to 150 MiB.
- The bootstrap peak (1673 MiB) is far below the eviction threshold,
  which starts about 5.6 GiB.
- No container restarted. The server container's swap use was 6.7 MiB.
  Host swap use fell by 909 MiB during the run while host RAM use grew
  by 1176 MiB, which includes the cluster.

## 2026-12-06 — Argo CD + Traefik + orbit-demo dev and prod, idle

**Environment**

- Same machine and tools as the 2026-12-04 measurements; the node is
  capped as before (ADR-0016; server container memory limit 6442450944
  bytes, unchanged).
- Cluster: created fresh by `infrastructure/scripts/bootstrap.sh`
  (`cluster-delete.sh` first) at the task branch. On top of the previous
  row, the ApplicationSet `apps` generates `orbit-demo-dev` and
  `orbit-demo-prod`, which deploy orbit-demo `4fac383` with the Golden
  Path chart 0.3.0: size `small` (64Mi request, 128Mi limit), routing on
  (two HTTPRoutes on the Gateway `orbit`), one NetworkPolicy per
  environment.
- Also running on the host: the desktop session, an IDE and other desktop
  applications; no other containers.

**Host during cluster creation** (`free -m`, 16:35 UTC; the previous
cluster was already deleted)

```
               total        used        free      shared  buff/cache   available
Mem:           15804        9834        2272        1167        5549        5969
Swap:          11997         152       11845
```

**During bootstrap** (16:34:35 to 16:37:15 UTC, `docker stats --no-stream`
sampled about every 3 seconds)

| Container | Peak memory | When |
|---|---|---|
| k3d-orbit-server-0 | **1607 MiB** | 16:36:52, while Argo CD synced the platform and the applications |
| k3d-orbit-serverlb | 12 MiB | |

The bootstrap took 2 min 40 s, against 4 min 51 s for the previous row's
run (that one waited for a retry of the `traefik` sync).

**After 5 minutes idle** (16:48 UTC; every Application Synced and Healthy,
the last change applied at 16:42:30)

`docker stats --no-stream`:

| Container | Memory |
|---|---|
| k3d-orbit-server-0 | 1703 MiB (1.663 GiB of 6 GiB) |
| k3d-orbit-serverlb | 11 MiB |
| **Total** | **1714 MiB** |

`kubectl top nodes`:

| Node | CPU | Memory |
|---|---|---|
| k3d-orbit-server-0 | 68m | 1700 Mi (29 % of allocatable) |

`kubectl top pods -A --containers`:

| Namespace | Pod | Container | CPU | Memory |
|---|---|---|---|---|
| argocd | argocd-application-controller | application-controller | 2m | 157 Mi |
| argocd | argocd-applicationset-controller | applicationset-controller | 1m | 30 Mi |
| argocd | argocd-redis | redis | 2m | 6 Mi |
| argocd | argocd-repo-server | repo-server | 2m | 42 Mi |
| argocd | argocd-server | server | 1m | 28 Mi |
| kube-system | coredns | coredns | 2m | 18 Mi |
| kube-system | local-path-provisioner | local-path-provisioner | 1m | 11 Mi |
| kube-system | metrics-server | metrics-server | 3m | 26 Mi |
| kube-system | svclb-traefik | lb-tcp-80 | 0m | 0 Mi |
| orbit-demo-dev | orbit-demo | app | 1m | 3 Mi |
| orbit-demo-prod | orbit-demo (replica 1) | app | 1m | 3 Mi |
| orbit-demo-prod | orbit-demo (replica 2) | app | 1m | 2 Mi |
| traefik | traefik | traefik | 1m | 21 Mi |

Host `free -m` afterwards:

```
               total        used        free      shared  buff/cache   available
Mem:           15804       11173         406        1163        6139        4630
Swap:          11997        1118       10879
```

### orbit-demo per pod

Peak is the pod's cgroup `memory.peak` since it started, which covers its
start, its probes and the test requests through the Gateway.

| Environment | Pods | Idle | Peak per pod | Request | Limit |
|---|---|---|---|---|---|
| dev | 1 | 3 Mi | 5.0 MiB | 64 Mi | 128 Mi |
| prod | 2 | 3 Mi + 2 Mi | 4.7 and 4.8 MiB | 2 × 64 Mi | 2 × 128 Mi |
| **Total** | **3** | **8 Mi** | | **192 Mi** | **384 Mi** |

**Reading**

- With the applications deployed by Argo CD, the cluster uses
  **1714 MiB, 67 % of the 2560 MiB core budget**, 282 MiB more than the
  previous row (1432 MiB).
- orbit-demo's three pods use 8 Mi at idle, as in the 2026-12-02
  measurement, and their limits add up to exactly the 384 MiB allocation.
- Argo CD's containers use 263 Mi at idle (246 Mi in the first Argo CD
  row): the application controller now tracks two more Applications and
  their resources, and the repo server has rendered the Golden Path chart.
  Its memory limits (672 MiB) are unchanged and within its 768 MiB
  allocation.
- The rest of the increase is in the K3s server container outside the
  pods: two more namespaces and their objects, the orbit-demo image, and
  the run-to-run variation of 100 to 150 MiB seen in the earlier rows.
- The bootstrap peak (1607 MiB) is far below the eviction threshold,
  which starts about 5.6 GiB.
- No container restarted. Host swap use grew by 966 MiB during the run
  while the cluster stayed under 1.7 GiB: the host's own applications.

## 2026-12-06 — sops-secrets-operator, idle

**Environment**

- Same machine and tools as the earlier 2026-12-06 measurement; the node
  is capped as before (ADR-0016; server container memory limit
  6442450944 bytes, unchanged; node capacity `6442450Ki`, allocatable
  `5918162Ki`).
- Cluster: created fresh by `infrastructure/scripts/bootstrap.sh`
  (`cluster-delete.sh` first) at the task branch, 21:01:41 to 21:07:06
  UTC (5 min 25 s; the Gateway API repository clone was slow). On top of
  the previous row: sops-secrets-operator 0.22.5 (chart 0.30.2), one
  replica, decrypting one SopsSecret (`orbit-sops-check`). orbit-demo at
  `2d758b8`.
- Between the bootstrap and the measurement: two bootstrap re-runs and one
  operator pod restart (the wrong-key test in
  [Secrets](../deployment/secrets.md)). The operator pod measured is the
  one started at 21:07:40.
- Also running on the host: the desktop session, an IDE and other desktop
  applications; no other containers.

**Host before creating the cluster** (`free -m`, 21:01 UTC)

```
               total        used        free      shared  buff/cache   available
Mem:           15804        9205        3373        1252        5136        6598
Swap:          11997        2137        9860
```

**After 5 minutes idle** (21:18 UTC; every Application Synced and Healthy,
the last change applied at 21:13:00)

`docker stats --no-stream`:

| Container | Memory |
|---|---|
| k3d-orbit-server-0 | 1469 MiB (1.435 GiB of 6 GiB) |
| k3d-orbit-serverlb | 10 MiB |
| **Total** | **1479 MiB** |

`kubectl top nodes`:

| Node | CPU | Memory |
|---|---|---|
| k3d-orbit-server-0 | 143m | 1466 Mi (25 % of allocatable) |

`kubectl top pods -A`:

| Namespace | Pod | CPU | Memory |
|---|---|---|---|
| argocd | argocd-application-controller | 4m | 145 Mi |
| argocd | argocd-applicationset-controller | 1m | 27 Mi |
| argocd | argocd-redis | 4m | 7 Mi |
| argocd | argocd-repo-server | 1m | 51 Mi |
| argocd | argocd-server | 3m | 28 Mi |
| kube-system | coredns | 4m | 18 Mi |
| kube-system | local-path-provisioner | 1m | 7 Mi |
| kube-system | metrics-server | 5m | 22 Mi |
| kube-system | svclb-traefik | 0m | 0 Mi |
| orbit-demo-dev | orbit-demo | 1m | 3 Mi |
| orbit-demo-prod | orbit-demo (replica 1) | 1m | 3 Mi |
| orbit-demo-prod | orbit-demo (replica 2) | 1m | 3 Mi |
| sops-secrets-operator | sops-secrets-operator | 2m | 18 Mi |
| traefik | traefik | 1m | 21 Mi |

Host `free -m` afterwards:

```
               total        used        free      shared  buff/cache   available
Mem:           15804       10452         472        1241        6775        5351
Swap:          11997        2268        9728
```

### sops-secrets-operator per container

Peak is the container's cgroup `memory.peak` since it started (21:07:40),
which covers a failed decryption, the key change and the successful
decryption.

| Container | Idle | Peak | Request | Limit |
|---|---|---|---|---|
| sops-secrets-operator | 18 Mi | 21.9 MiB | 32 Mi | 64 Mi |

**Reading**

- With the operator, the cluster uses **1479 MiB, 58 % of the 2560 MiB
  core budget**. That is 235 MiB less than the previous row (1714 MiB),
  although one component was added: the difference is the run-to-run
  variation of the K3s server container seen in the earlier rows, larger
  than the operator itself. The operator's own share is its 18 Mi.
- The operator uses 18 Mi at idle and peaked at 21.9 MiB, well within its
  64 MiB allocation. Its request (32 Mi) is above idle and its limit is
  the whole allocation, about three times the peak, for SopsSecrets added
  later.
- The core components' memory limits now add up to 672 MiB (Argo CD)
  + 128 MiB (Traefik) + 64 MiB (the operator) + 384 MiB (orbit-demo).
- No container restarted except the operator pod deleted on purpose for
  the test; host swap use grew by 131 MiB during the run.

## 2026-12-28 — Argo CD memory limits re-measured

Argo CD ran out of memory during the fresh bootstrap of 2026-12-28. Its
limits dated from 2026-12-04, when it managed only itself; it now manages 10
Applications. This section says what the kills cost and how the new limits
were set.

### Where the bootstrap's 573 s went

From the kernel log, the Kubernetes events, Argo CD's logs (including those
of the killed containers) and its operation history. Times are UTC.

| From | To | Seconds | What |
|---|---|---|---|
| 16:34:15 | 16:34:59 | 44 | Cluster created, node ready, age key Secret |
| 16:34:59 | 16:35:43 | 44 | `helm install` of Argo CD, 24 s of it pulling the Argo CD image and 7 s the Redis image |
| 16:35:43 | 16:35:48 | 5 | `root` synced, the other nine Applications created; the repo server is **OOMKilled** while it renders them |
| 16:35:48 | 16:40:42 | 294 | Waiting: `argocd`, `gateway-api`, `sops-secrets-operator` and `traefik` lost their render and stayed `Unknown` until their next comparison (16:37:53, 16:38:21, 16:40:25 and 16:40:41) |
| 16:40:42 | 16:40:49 | 7 | `gateway-api` installs its CRDs; `gateway`, orbit-demo and the portal sync |
| 16:40:49 | 16:43:21 | 152 | Waiting: `traefik`'s third retry failed at 16:40:41, one second before the CRDs existed, so its fourth came after the full 160 s backoff |
| 16:43:21 | 16:43:48 | 27 | Traefik's image (15 s) and rollout; every Application Synced and Healthy |

- **The repo server's kill cost about six minutes.** 446 of the 573 s were
  spent waiting for a timer. Argo CD does not repeat a comparison that
  failed because the repo server went away: it waits for the next periodic
  one (`timeout.reconciliation`, 120 s plus up to 60 s). Everything that
  needs the Gateway API CRDs waited with it. Six minutes is an estimate:
  without the kill, the CRDs would have been there for the retries at
  16:36:07 or 16:36:47.
- **The application controller's kill (16:40:49) cost nothing visible.** It
  was back within a second, and Traefik's backoff, which decided the end
  time, is kept in the Application and was already running.
- **The margin was 115 s, not 27 s.** `ORBIT_BOOTSTRAP_TIMEOUT` (600 s)
  applies to each wait separately. The install used about 44 s of its
  600 s; the wait for the Applications ran from 16:35:43 to 16:43:48,
  485 s of its 600 s.
- What can no longer be known: how each container's memory grew before it
  was killed (nothing sampled it), and why `argocd` and `gateway-api` were
  compared again only after more than four minutes, later than the 180 s
  the settings suggest.

### Method

No rebuild. Redis, the repo server and the application controller were
restarted together, then a hard refresh of all 10 Applications was
requested at once, so every manifest was rendered again with empty caches.
Each container's cgroup was read about 30 times a second. Two figures are
given:

- `memory.peak`, which includes page cache. The kernel gives that back
  under pressure, so it can sit at the limit without a kill;
- the peak of anonymous plus kernel memory, which it cannot give back. This
  is the figure that a limit has to clear.

This differs from a bootstrap: the images are on the node, the cluster is
already full (the controller loads its cache at once instead of growing
it), and the Applications are compared but, apart from `argocd` in the last
run, not synced. The controller therefore works less than in a bootstrap,
where it reached 317 MiB of anonymous memory.

### Cold starts

MiB, anonymous plus kernel memory, `memory.peak` in brackets. The figures
are those of the pods started in that run.

| Run | Repo server | `helm` at once | Application controller |
|---|---|---|---|
| Old values, 1 | 118 (128.0), **OOMKilled** | 4 | 222 (224) |
| Old values, 2 | 104 (128.0) | 3 | 184 (185) |
| New values, 1 | 100 (126) | 2 | 188 (189) |
| New values, 2 | 100 (123) | 2 | 199 (201) |
| New values, 3, with a sync of `argocd` | 99 (123) | 2 | 220 (225) |

With the old values the controller also reached 269 (279) MiB while it
synced `argocd` during the switch to the new ones.

The table covers the long-running containers. The repo server's `copyutil`
init container (limit 32 Mi) was **OOMKilled** once in each of the three runs
with the new values, and once more afterwards: in 4 of the 9 repo server
starts from the bootstrap to 17:13 UTC. It copies the `argocd` binary (253
MiB), which fills its limit with page cache that cannot be dropped until it is
written to disk: 30 of the 32 MiB at each kill, with no anonymous memory.
Whether it is killed depends on the disk. Kubernetes restarts it and the pod
starts, so only the kernel log and the init container's status show it.

### What changed

- `reposerver.parallelism.limit: "2"` (default: no limit). A `helm`
  process took up to 50 MiB in the killed container, and one started for
  every Application. Two at once instead of one, because a render holds
  its place during the Git fetch: cloning `kubernetes-sigs/gateway-api`
  took 9 to 15 s here, and the requests waiting behind it count against
  the controller's 60 s timeout. No render failed; the slowest took 15 s.
- `GOMEMLIMIT=300MiB` on the application controller, 85 % of its limit
  (Argo CD's documentation recommends 80 to 90 %). The cold starts stayed
  below it, so they do not show its effect: it is there for the bootstrap,
  where the heap grew to the limit. The repo server has none: its memory
  goes to its child processes, each of which would get the limit for
  itself.
- Limits: repo server 128 to 192 Mi, application controller 320 to 352 Mi.
  The repo server's request goes from 48 to 64 Mi, since it idles at up to
  51 Mi with 10 Applications.
- `copyutil`'s limit: 32 to 192 Mi, the repo server's own. An init container
  never runs next to the main one, and a pod's effective limit is the larger
  of the init container's and the sum of the long-running containers', so
  this adds nothing to the total below. 10 repo server starts in a row had no
  kill. The copy still fills the limit with page cache (peak 192 MiB), since
  the file is larger; in five of the starts, 48 to 70 MiB of it was waiting
  to be written to disk, and 6 to 7 MiB more was anonymous and kernel memory.
- The other short-lived container, the Redis `secret-init` Job, keeps its
  64 Mi: it peaked at 22 MiB, writes nothing to disk and was never killed.

### Argo CD per container, 10 Applications

Idle is `kubectl top pods` at 17:12 UTC, five minutes after the last run,
and in brackets at 16:55 with the old values, 11 minutes after the
bootstrap. Peak is the highest `memory.peak` of any container with the new
values, page cache included. For the repo server that is higher than in the
cold start table, because it comes from the outgoing pods: at the start of
runs 2 and 3, the pod of the run before rendered once more while it was being
replaced, with about 55 MiB of page cache left from its own run. It reached
171 MiB in run 2, and 103 MiB without page cache in run 3.

| Container | Idle | Peak | Request | Limit |
|---|---|---|---|---|
| application-controller | 143 Mi (147 Mi) | 225 MiB | 160 Mi | 352 Mi |
| repo-server | 43 Mi (50 Mi) | 171 MiB (103 MiB without page cache) | 64 Mi | 192 Mi |
| server | 28 Mi (28 Mi) | 47 MiB | 32 Mi | 96 Mi |
| applicationset-controller | 32 Mi (32 Mi) | 41 MiB | 32 Mi | 64 Mi |
| redis | 6 Mi (7 Mi) | 8 MiB | 8 Mi | 64 Mi |
| **Total** | **252 Mi (264 Mi)** | | **296 Mi** | **768 Mi** |

The long-running containers' limits add up to **768 MiB**, the whole
allocation. Nothing is left: the next increase has to come from another
container's limit or from tuning, or needs a larger allocation (ADR-0013).

Idle usage has not grown. The whole cluster, with the portal in dev and
everything else from the earlier rows, used 1573 MiB at 17:12 UTC (server
1563 MiB + load balancer 10 MiB), 61 % of the core budget; `kubectl top
nodes` showed 1559 Mi.

### Fresh bootstrap with the new limits

The cluster was deleted and created again from `main` (3fd44cd) with
`cluster-delete.sh` and `bootstrap.sh`, 17:34:55 to 17:37:58 UTC. Every
container was sampled from the start.

**183 s instead of 573 s, and no container OOMKilled**, neither in the
kernel log nor in any container's status, init containers and Jobs included.
No container restarted. All 10 Applications were Synced and Healthy, and no
Application went through `Unknown`.

| Phase | Seconds | Its timeout | Left |
|---|---|---|---|
| Cluster created, node and `kube-system` ready | 51 | not `ORBIT_BOOTSTRAP_TIMEOUT` | |
| `helm install` of Argo CD | 69 | 600 | 531 |
| Rollout of Argo CD's workloads | 1 | 600 per workload | 599 |
| Every Application Synced and Healthy | 62 | 600 | 538 |

| Container | Peak, page cache included | Anonymous + kernel | Limit |
|---|---|---|---|
| application-controller | 313 MiB | 300 MiB | 352 Mi |
| repo-server | 184 MiB | 116 MiB | 192 Mi |
| server | 54 MiB | 53 MiB | 96 Mi |
| applicationset-controller | 42 MiB | 41 MiB | 64 Mi |
| redis | 10 MiB | 8 MiB | 64 Mi |
| copyutil (init) | 192 MiB | 6 MiB, plus 100 MiB waiting to be written | 192 Mi |
| secret-init (Job, two runs) | 22 MiB | 21 MiB | 64 Mi |

- **The application controller levelled off at `GOMEMLIMIT` (300 MiB)**, 52 MiB
  below its limit. The cold starts had not reached it; a bootstrap does. It
  is the container with the least room: with more Applications, watch its CPU
  as well as its memory, since a heap held at `GOMEMLIMIT` costs garbage
  collection.
- The repo server ran two `helm` processes at most, with 76 MiB left for page
  cache.
- `copyutil` had 100 MiB waiting to be written, more than in the single
  starts: a bootstrap keeps the disk busy. The old 32 Mi had no room for that.
- The server node peaked at 1902 MiB (without inactive page cache).
- One run on one day: image pulls and the Gateway API clone depend on the
  network, so other bootstraps will take longer or shorter.

## 2026-12-28 — Argo CD, room for a very large chart

The next component is `kube-prometheus-stack`, from the
`prometheus-community` Helm repository. The repo server had 192 MiB and could
not have held it: `helm` alone would have taken 160 MiB of that. This section
says where that memory goes, and why Argo CD's allocation is now 896 MiB.

### Where the memory goes

Peak anonymous memory of each `helm` process, read continuously from
`/proc/<pid>/status` on the host. Helm 4.3.3 there, 4.3.2 in the repo server.

| Step | Without `GOMEMLIMIT` | With `GOMEMLIMIT=100MiB` |
|---|---|---|
| `helm pull` of `kube-prometheus-stack` 96.11.1, HTTP repository (5 runs) | **158 to 165 MiB** | **97 to 101 MiB** |
| `helm template` of it, CRDs included, 5.4 MB of manifests (24 runs) | 66 to 98 MiB | 64 to 96 MiB |
| `helm pull` of `argo-cd` 10.20.4, HTTP repository (4 runs) | 49 to 54 MiB | 50 to 53 MiB |
| `helm pull` of the same `kube-prometheus-stack` from its OCI registry (4 runs) | 18 to 21 MiB | 20 MiB |

- **The download is the expensive step, not the render.** For a chart in an
  HTTP repository, `helm` reads the repository's whole index, every version of
  every chart. The index of `prometheus-community` is 7.1 MB, against 1.8 MB
  for `argo-helm` and 0.6 MB for Traefik's. An OCI registry has no index.
- The repo server keeps a downloaded chart, so the cost comes back only with a
  new pod, a hard refresh or a new chart version.
- Argo CD passes its environment on to `helm`: the `helm` processes that the
  repo server started had `GOMEMLIMIT=100MiB`.

### What changed

- **`GOMEMLIMIT=100MiB` on the repo server.** It had none, because each child
  process gets the limit for itself. That is now the purpose: the largest one
  goes from about 160 to 100 MiB, and takes about 1 s longer (4.2 to 5.3 s).
- **The repo server's limit: 192 to 320 Mi.** That holds the repo server and
  the two `helm` processes it may run at once (`reposerver.parallelism.limit`)
  at 100 MiB each. `copyutil` keeps the same limit as the repo server.
- **Argo CD's allocation: 768 to 896 MiB**, the sum of the long-running
  containers' limits. With it, the core allocations add up to 2240 MiB, or
  2304 MiB with the portal's real limits, of the 2560 MiB ceiling
  ([ADR-0013](../architecture/decisions/0013-16-gb-host-baseline-and-resource-budget.md)).
- The application controller keeps 352 Mi. These cold starts do not ask for
  more; it is measured again when `kube-prometheus-stack` is installed, since
  the controller then has its resources to watch.

### Cold starts

As in [the previous section](#method-1), 11 Applications, about 80 samples a
second. In runs 2 and 3 the chart was also downloaded and rendered in the
repo server's container while Argo CD rendered everything else. This is not
counted by the parallelism limit, so up to three `helm` processes ran at once,
one more than Argo CD starts. MiB, anonymous plus kernel memory, `memory.peak`
in brackets.

| Run | Repo server | `helm` at once | Application controller | Synced and Healthy after |
|---|---|---|---|---|
| 1, the 11 Applications | 95 (138) | 2 | 199 (238) | 28 s |
| 2, with `kube-prometheus-stack` | 144 (183) | 2 | 202 (214) | 29 s |
| 3, with `kube-prometheus-stack` | **155 (189)** | 3 | 202 (212) | 29 s |

No container was OOMKilled, `copyutil` included (up to 295 MiB with page cache
of its 320 Mi, 7 MiB without). Not covered: Argo CD's own handling of the 5.4
MB of manifests, which only happens once the chart is an Application.

### Argo CD per container, 11 Applications

Idle is `kubectl top pods` at 20:52 UTC, five minutes after the last cold start.
Peak is the highest `memory.peak` of the containers in the three runs, page
cache included; `server` and `applicationset-controller` were not restarted, so
theirs goes back to the last bootstrap.

| Container | Idle | Peak | Request | Limit |
|---|---|---|---|---|
| application-controller | 154 Mi | 238 MiB | 160 Mi | 352 Mi |
| repo-server | 43 Mi | 189 MiB (155 MiB without page cache) | 64 Mi | **320 Mi** |
| server | 29 Mi | 55 MiB | 32 Mi | 96 Mi |
| applicationset-controller | 27 Mi | 44 MiB | 32 Mi | 64 Mi |
| redis | 6 Mi | 29 MiB | 8 Mi | 64 Mi |
| **Total** | **259 Mi** | | **296 Mi** | **896 Mi** |

The whole cluster used 1602 MiB (`docker stats`: server 1599 MiB + load
balancer 3 MiB), 63 % of the core budget; `kubectl top nodes` showed 1596 Mi.
A higher limit reserves nothing: idle usage is the same as before.

## 2026-12-28 — Prometheus

`kube-prometheus-stack` 96.11.1, trimmed ([Observability](observability.md)),
on the running cluster with 12 Applications. Each container's cgroup was read
about 80 times a second, as in the sections above.

### Prometheus per container

Idle is `kubectl top pods` at 22:03 UTC, five minutes after the last change.
Peak is anonymous plus kernel memory, over the install, two restarts and the
queries described below.

| Container | Idle | Peak | Request | Limit |
|---|---|---|---|---|
| prometheus | 81 Mi | 293 MiB | 160 Mi | 448 Mi |
| config-reloader | 11 Mi | 13 MiB | 16 Mi | 32 Mi |
| operator | 20 Mi | 21 MiB | 32 Mi | 64 Mi |
| kube-state-metrics | 19 Mi | 19 MiB | 32 Mi | 64 Mi |
| node-exporter | 8 Mi | 10 MiB | 16 Mi | 32 Mi |
| **Total** | **139 Mi** | | **256 Mi** | **640 Mi** |

- **Queries, not collection, are what makes Prometheus grow.** Collecting 7980
  series every 30 s takes about 80 MiB. Ten queries at once, each over every
  series for 10 minutes in steps of 5 s, took 293 MiB; so did, almost (267 MiB),
  an export of all the raw samples of the kubelet and node-exporter. A
  dashboard asks for far less.
- The limits first added up to 832 MiB, with 576 Mi for Prometheus. The
  measurements do not ask for that. 256 MiB of the 896 MiB allocation are left.
- Not measured: a history of several days, and the compaction that Prometheus
  runs every two hours. The room between 293 and 448 MiB is meant for them.

### The whole cluster

2184 MiB at idle, **582 MiB more than before Prometheus** (1602 MiB) and 43 %
of the 5 GiB for everything enabled. Prometheus and its helpers account for 139
MiB of it and Argo CD for 92 MiB. The rest is outside the pods, in K3s and in
page cache: ten more CRDs, more objects to watch, and one more client that
reads cAdvisor.

No container was OOMKilled or restarted, init containers included.

### Argo CD with the chart

| Container | Idle before | Idle with the chart | Peak, install | Peak, cold start | Limit |
|---|---|---|---|---|---|
| application-controller | 154 Mi | 218 to 272 Mi | 300 MiB (325) | 299 MiB (309) | 352 Mi |
| repo-server | 43 Mi | 59 to 88 Mi | 173 MiB (228) | 134 MiB (148) | 320 Mi |

Peaks are anonymous plus kernel memory, `memory.peak` in brackets. The cold
start is the one described above: Synced and Healthy after 42 s, against 28 to
29 s without the chart.

- **The application controller is held at its `GOMEMLIMIT` (300 MiB)**, as in
  the last bootstrap. It is not under pressure there: 37 garbage collections in
  the cold start, 27 ms of pauses in total, and 115 MiB of live heap afterwards.
  Its limit stays.
- **The repo server needs less than its 320 Mi now.** The chart comes from an
  OCI registry, where the download takes 15 MiB instead of the 100 the limit was
  sized for. The peak is two renders of this chart at once.

## 2026-12-28 — Grafana

Grafana 13.4.1 with one data source and two dashboards, on the running cluster
with 12 Applications ([Observability](observability.md)).

The dashboards need a login, so they were loaded from a second Grafana outside
the cluster: the same image, configuration and dashboards, a 192 MiB limit,
anonymous reading, and the cluster's Prometheus. Figures are anonymous plus
kernel memory of its cgroup.

### What fits in 192 MiB

| Configuration | Memory |
|---|---|
| The image's defaults: 15 data source plugins, each its own process | 257 MiB, and OOMKilled at 192 MiB |
| Only the Prometheus plugin, just started | 133 MiB |

The other 14 plugins are off, so the allocation of 192 MiB holds.

`GOMEMLIMIT` was chosen with three browsers open, each on a dashboard that
refreshes every 5 s, six times as often as the dashboards do by themselves:

| `GOMEMLIMIT` | Median | Maximum | CPU |
|---|---|---|---|
| 172 MiB (the chart's 90 %) | 169 MiB | 173 MiB | 50m |
| **144 MiB (75 %)** | **154 MiB** | **156 MiB** | **59m** |
| 125 MiB (65 %) | 136 MiB | 137 MiB | 68m |

The limit applies to Grafana's own process only. The plugin takes 12 MiB on top
of it, and the kernel a few more, so 90 % leaves too little below 192 MiB. A
limit of 256 MiB was tried too and changes nothing: 173 MiB at most.

### The cluster with Grafana

Idle is `kubectl top pods`, five minutes after the last change.

| Container | Idle | While dashboards refresh | Request | Limit |
|---|---|---|---|---|
| grafana | 110 Mi | 156 MiB (measured outside the cluster) | 96 Mi | 192 Mi |
| prometheus | 82 Mi | 106 MiB | 160 Mi | 448 Mi |
| config-reloader | 15 Mi | 14 MiB | 16 Mi | 32 Mi |
| operator | 22 Mi | 25 MiB | 32 Mi | 64 Mi |
| kube-state-metrics | 20 Mi | 25 MiB | 32 Mi | 64 Mi |
| node-exporter | 8 Mi | 12 MiB | 16 Mi | 32 Mi |
| **Total** | **257 Mi** | | **352 Mi** | **832 Mi** |

- The whole node took 2473 MiB while the three dashboards refreshed: queries over
  one hour of data cost Prometheus almost nothing.
- The node varies: ten minutes later, after the test load, it idled at 2618 MiB.
- 2431 MiB at idle is 247 MiB more than without Grafana. Grafana itself is less
  than half of it. About half of the rest is file cache: Traefik had restarted and
  showed 93 Mi, of which 39 MiB are its own memory. The kernel takes the cache
  back when it needs to.
- Prometheus collects 9526 series, 1085 of them from Traefik and Argo CD's application
  controller.
- No container was OOMKilled or restarted.

## 2026-12-29 — Loki and Alloy

Loki 3.7.11 and Alloy 1.23.0 on the running cluster with 14 Applications
([Observability](observability.md)). Idle is `kubectl top pods`, more than five
minutes after the last change. The other columns are anonymous plus kernel memory of
the container's cgroup, sampled several times a second.

| Container | Idle | Burst | Dashboards refresh | Large searches | Request | Limit |
|---|---|---|---|---|---|---|
| loki | 98 Mi | 146 MiB | 129 MiB | 340 MiB | 128 Mi | 384 Mi |
| alloy | 66 Mi | 87 MiB | 66 MiB | 82 MiB | 96 Mi | 160 Mi |
| grafana | 120 Mi | | 148 MiB (measured outside the cluster) | | 96 Mi | 192 Mi |
| prometheus | 89 Mi | | 106 MiB | | 160 Mi | 448 Mi |
| config-reloader | 13 Mi | | 15 MiB | | 16 Mi | 32 Mi |
| operator | 22 Mi | | 22 MiB | | 32 Mi | 64 Mi |
| kube-state-metrics | 24 Mi | | 19 MiB | | 32 Mi | 64 Mi |
| node-exporter | 8 Mi | | 10 MiB | | 16 Mi | 32 Mi |
| **Total** | **440 Mi** | | | | **576 Mi** | **1376 Mi** |

- **Burst:** one pod prints 40 or 60 MB at once, far above what Loki accepts.
- **Dashboards refresh:** three browsers, each on a dashboard that refreshes every
  5 s.
- **Large searches:** six clients search every line of the last three days without a
  pause. They are why Loki keeps its whole allocation: its memory limit for Go is
  85 % of the container's, 326 MiB.
- Alloy's limit is below its allocation. Its own memory limit for Go is 90 % of the
  container's.
- Grafana runs one more process, the Loki plugin, 11 MiB. With `GOMEMLIMIT` at 75 %
  of its limit it reached 169 of 192 MiB, so the share is 65 % now.
- The node took 3394 MiB at most during the burst, and 3196 MiB while the dashboards
  refreshed.
- 3280 MiB is 849 MiB more than the previous row, but Loki and Alloy are the smaller
  part of that. The same cluster without them, a minute after they were removed, took
  2853 MiB. Of the 427 MiB in between, 344 MiB are file cache, which the kernel takes
  back when it needs to.
- While both were installed, Argo CD's application controller reached 306 MiB, and
  346 MiB with file cache, of its 352 MiB limit. It idles at 285 Mi with 14
  Applications. It is the container with the least room left.
- No container was OOMKilled or restarted by itself.

## 2026-12-29 — Argo CD's memory moved to the controller

With 14 Applications the application controller had the least room of all
containers (346 of 352 MiB), and the repo server more than it needs since the
large charts come from OCI registries. 64 MiB went from one to the other. The sum of
Argo CD's limits stays 896 MiB.

| Container | Limit | `GOMEMLIMIT` |
|---|---|---|
| application-controller | 352 to **416 Mi** | 300 to **350 MiB** (84 % of the limit) |
| repo-server | 320 to **256 Mi** | 100 to **80 MiB** (31 %, as before) |
| `copyutil` (init container of the repo server) | 320 to **256 Mi** | |

Measured as in [the earlier cold starts](#cold-starts-1), about 80 samples a second.
In runs 2 and 3, `kube-prometheus-stack` was also downloaded from its HTTP repository,
with the 7.1 MB index, and rendered in the repo server's container: the heaviest case
known, with one `helm` process more than Argo CD starts itself. MiB, anonymous plus
kernel memory, `memory.peak` (with file cache) in brackets.

| Run | Repo server | `helm` at once | Application controller | Synced and Healthy after |
|---|---|---|---|---|
| Cold start 1, the 14 Applications | 137 (156) | 2 | 314 (318) | 27 s |
| Cold start 2, with the heaviest case | 175 (194) | 3 | 315 (316) | 25 s |
| Cold start 3, with the heaviest case | **187 (217)** | 3 | 349 (351) | 28 s |
| Observability switched off | 72 | 1 | 349 (358) | 12 s |
| Observability switched on again | 112 | 2 | **350 (366)** | 51 s |

- **Repo server:** 217 of 256 MiB at most, 15 % left in a case that Argo CD does not
  produce by itself. In the plain cold start 39 % is left.
- **Application controller:** 366 of 416 MiB at most, 12 % left. It uses what
  `GOMEMLIMIT` allows, so the peak follows that value: what matters is the room
  between the two.
  **A fresh installation needs more**: 415 MiB, see
  [the next section](#2026-12-29--a-fresh-installation).
- **`copyutil` reaches its limit**, as it did with 192 MiB: it copies a file of 253
  MiB, and the file cache fills what there is. Its own memory is 7 MiB. The kernel
  takes the cache back as soon as it is written to disk, at most 51 MiB at a time here.
- `helm` needs no more memory with `GOMEMLIMIT=80MiB` than with 100: 94 to 96 MiB for
  the index, 59 to 73 MiB for rendering the chart.
- No container was OOMKilled, or restarted by itself, during the runs or in the ten
  minutes after them.

Idle is `kubectl top pods` six minutes after the last requests, 19 minutes after
observability was back. Peak is the highest `memory.peak` of the runs above, file
cache included; `server` and `applicationset-controller` were not restarted, so theirs
go back to the bootstrap.

| Container | Idle | Peak | Request | Limit |
|---|---|---|---|---|
| application-controller | 280 Mi | 366 MiB | 160 Mi | **416 Mi** |
| repo-server | 62 Mi | 217 MiB | 64 Mi | **256 Mi** |
| server | 30 Mi | 55 MiB | 32 Mi | 96 Mi |
| applicationset-controller | 38 Mi | 45 MiB | 32 Mi | 64 Mi |
| redis | 8 Mi | 29 MiB | 8 Mi | 64 Mi |
| **Total** | **418 Mi** | | **296 Mi** | **896 Mi** |

At that moment the whole cluster took 3116 MiB (`docker stats`: server 3113 MiB + load
balancer 3 MiB), 61 % of the 5 GiB for everything enabled, and the eight observability
containers 459 Mi.

## 2026-12-29 — a fresh installation

The cluster was deleted and created again from `main` (3a1d07c) with
`cluster-delete.sh` and `bootstrap.sh`, 11:41:32 to 11:45:36 UTC, with
observability on. It worked at the first try: the 14 Applications Synced and Healthy
235 s after `bootstrap.sh` started. The times of each step are in
[Bootstrap](../deployment/bootstrap.md#how-long-it-takes).

No container was OOMKilled, in the kernel log or in any container's status, and none
restarted. The disk had 12.3 GiB free at the least, the host 6.1 GiB of memory available.

### Highest use during the installation

`memory.peak` of every container, read 20 s after the end. It includes the file
cache, which the kernel takes back when a container needs the memory.

| Container | Peak | Limit | |
|---|---|---|---|
| application-controller | **415 MiB** | 416 Mi | see below |
| repo-server | 249 MiB | 256 Mi | see below |
| grafana | 192 MiB | 192 Mi | 130 MiB its own, the rest file cache |
| config-reloader | 32 MiB | 32 Mi | 7 MiB its own, the rest file cache |
| applicationset-controller | 44 MiB | 64 Mi | |
| server | 58 MiB | 96 Mi | |
| alloy | 87 MiB | 160 Mi | |
| loki | 81 MiB | 384 Mi | |
| prometheus | 59 MiB | 448 Mi | |

- **The application controller came within 1 MiB of its limit**, 49 MiB more than in
  any run of the section above. It did not touch the limit: the kernel counted no
  attempt to go over it (`max 0` in `memory.events`).
- **How much of the 415 MiB was its own memory is not known.** Only the total was
  recorded during the installation. The peak is 65 MiB above `GOMEMLIMIT` (350 MiB),
  and afterwards only 35 MiB of file cache could be shown: 7 MiB still there, 28 MiB
  taken back by the kernel. When Prometheus made its first measurement, after the
  peak, the controller's own memory was 338 MiB.
- **What an installation does and the runs above did not**: it creates the CRDs. The
  ones of Prometheus stay when observability is switched off, so switching it on again
  did not measure this.
- **The repo server's 249 MiB** were not split either. Afterwards it held 68 MiB of its
  own and 63 MiB of file cache.
- To know whether the controller is safe, the next installation had to be sampled per
  container from the start, own memory and file cache apart. That was done on 2026-12-30:
  see [A new cluster with Kyverno](#2026-12-30--a-new-cluster-with-kyverno).

### Idle

`kubectl top pods`, eleven minutes after the last request and 15 minutes after the
installation. Requests and limits are as before.

| Containers | Idle | Budget |
|---|---|---|
| Observability, 8 containers | **508 Mi** | 2 GiB (25 %) |
| of these: Grafana, Loki, Prometheus, Alloy | 153, 99, 84, 79 Mi | |
| of these: operator, kube-state-metrics, node-exporter, config-reloader | 36, 29, 15, 13 Mi | |
| Argo CD, 5 containers | 419 Mi | 896 MiB |
| of these: controller, repo server | 286, 67 Mi | |
| **The whole cluster** (`docker stats`: server 3391 MiB + load balancer 25 MiB) | **3417 MiB** | 5 GiB (67 %) |

The limits of the observability containers add up to 1376 MiB, so observability stays
within its 2 GiB even if every container reaches its limit.

## 2026-12-29 — many syncs at once

Argo CD's application controller was OOMKilled twice on this day, at 13:49 and 17:34
UTC, each time within seconds of several Applications starting to sync together. A
change of the Golden Path chart does that: it syncs every application in the same
second. Since then fewer syncs run at once and the others wait
(`controller.operation.processors`, default 10). No limit changed: the sum of
Argo CD's limits stays 896 MiB.

This section measured **two at once**, which was enough until Kyverno came the same day.
Now it is **one**: see [Argo CD with Kyverno's CRDs](#argo-cd-with-kyvernos-crds).

### Where the memory goes

One sync of `hello-orbit-dev`, six small objects, with nothing else running:

| | |
|---|---|
| Answers of 1 to 16 MB from the Kubernetes API | 3, together 12 MB |
| Memory allocated in total, most of it freed again | 330 MB |
| Own memory of the controller | 253 to 295 MiB, back to 262 after a second |

The likely cause is the cluster's OpenAPI document, which describes every kind, those of
the CRDs included. Argo CD 3.6 prepares a new `kubectl` client whenever it works on a
sync, and each client loads and parses the document again to validate the objects. So
the memory grows with the number of syncs at once and with the CRDs in the cluster, not
with the size of the application.

That the large answers are this document is concluded from Argo CD's source code and
from the size, not seen directly: the document has 5.8 MB in the binary format, and the
answers about 4 MB each. The effect of the setting on the burst is measured.

The controller has two other settings of this kind, and both keep their default:

- `controller.kubectl.parallelism.limit` (20) counts the `apply` calls. A sync loads
  the document before that, and keeps it between the calls.
- `controller.status.processors` (20) counts comparisons, which use the one copy that
  the controller holds anyway.

This too is from the source code; the two were not measured one by one.

### The burst

A hard refresh of all 14 Applications and a full sync of the 13 besides `root`, sent
within one second. This is more than a change of the revision causes, which syncs only
what differs. The controller's cgroup was read about six times a second. MiB, own
(anonymous plus kernel) memory, with file cache in brackets.

| Run | At once | Start | Peak | Result |
|---|---|---|---|---|
| Before | 10 | 202 (223) | 390 (414) | **OOMKilled twice** in 14 s; after 50 s, 9 of 13 syncs still hung |
| After, 1 | 2 | 169 (170) | 350 (364) | All done after 25 s |
| After, 2 | 2 | 276 (291) | 350 (370) | All done after 26 s |
| After, 3 | 2 | 278 (293) | 350 (368) | All done after 28 s |

- **The peak is now `GOMEMLIMIT` (350 MiB)**: with two syncs at once, Go's garbage
  collector can free enough in time. With ten, what is in use at one moment is more
  than the limit, and there is nothing to free.
- 46 MiB are left to the limit of 416 at the highest total. A component with many or
  large CRDs makes the document larger, so measure this burst again after adding one.
  Kyverno was the first, and two at once were then too many.
- A kill leaves its mark: a sync that it interrupts can stay `Running` for minutes, and
  the Application `OutOfSync`. A refresh resumes it:

  ```sh
  kubectl --context k3d-orbit -n argocd annotate application <name> \
    argocd.argoproj.io/refresh=normal
  ```

- A new cluster, where the controller also creates the CRDs, was measured later:
  [A new cluster with Kyverno](#2026-12-30--a-new-cluster-with-kyverno).

## 2026-12-29 — Kyverno

Kyverno 1.20.0 with the admission and the reports controller, five policies that report,
and 41 objects to check ([Policies](policies.md)). Limits: 384 MiB for the admission
controller and 128 MiB for the reports controller, together the whole budget of 512 MiB.

MiB, own (anonymous plus kernel) memory, with file cache in brackets:

| | Admission controller | Reports controller | Together |
|---|---|---|---|
| Highest in the 45 s after the start | 51 (133) | 49 (96) | 100 (229) |
| Five minutes idle | 54 (135) | 51 (97) | 105 (232) |
| Highest while 13 to 14 Applications sync | 57 (138) | 54 (98) | 111 (236) |

Most of the difference is file cache, which the kernel takes back when memory is short.

**With the rules enforced**, the same day: five more policies and the five native ones
generated from them. Kyverno's two pods use as much as before (57 and 50 Mi in `kubectl top
pods`), since the API server applies the native policies. The k3s server was at 2.93 GiB
before and 3.09 GiB after the tests. A full sync of all 15
Applications at once: Argo CD's controller at 349 MiB (368 with file cache) at most, no kill,
done after 55 s.

**With the signature policy**, the same day: the reports controller also asks the registry
and Sigstore about the images of five pods. In `kubectl top pods`, the admission controller
was at 56 Mi before and 60 Mi after six minutes with the policy, the reports controller at
52 and 55 Mi. Own memory was 61 and 52 MiB. The peak since the pods started, first
signature checks and file cache included, was 69 and 68 MiB. No limit changed.

The reports are small, about 40 objects, and Argo CD's controller does not keep them: its
default `resource.exclusions` leave out their kinds.

### Argo CD with Kyverno's CRDs

The cluster's OpenAPI document grows from about 4.9 to 6.5 MB of JSON. Orbit used one of
the policy kinds then (two since the signature policy), about an eighth of the addition. But Kyverno 1.20 watches nearly all the
others too and, by its source code, stops at its start if one is missing. So only the CRDs
of the old policy kinds are left out.

Two syncs at once are then too many. The [burst](#the-burst) as before, and the same with
all 15 Applications: a hard refresh of each and a full sync of the 14 besides `root`,
`kyverno` included. MiB, own memory, with file cache in brackets:

| Syncs at once | Burst | Start | Peak | Result |
|---|---|---|---|---|
| 2 | Without a sync of `kyverno`, 1 | 180 (194) | 350 (370) | No kill; all done after more than 70 s, since two syncs from before were still open |
| 2 | Without a sync of `kyverno`, 2 | 292 (299) | 350 (371) | All done after 39 s |
| 2 | Without a sync of `kyverno`, 3 | 274 (294) | 349 (371) | All done after 37 s |
| 2 | All 15 | 324 (343) | 411 (415) | **OOMKilled** after 40 s; two syncs finished only after a refresh |
| **1** | All 15, 1 | 268 (284) | 350 (368) | All done after 74 s |
| **1** | All 15, 2 | 289 (307) | 350 (371) | All done after 74 s |
| **1** | All 15, 3 | 299 (318) | 350 (372) | All done after 51 s |

So `controller.operation.processors` is `"1"`, and no limit changed.

- The price is time. A sync keeps its place while Argo CD fetches from Git and renders, so
  a slow connection now delays every other sync. One of a small application took 34 s that
  way.
- A sync that waits for something to become healthy gives its place up. While Kyverno's
  images could not be pulled for minutes, other Applications still synced.
- A new cluster also syncs everything, and creates the CRDs while it does. That was
  measured the next day, in the section below.

## 2026-12-30 — a new cluster with Kyverno

The first installation from nothing with everything of Milestone 7: the network rules,
Kyverno with its policies, the signature check, and one sync at a time. 15 Applications.
[How long it takes](../deployment/bootstrap.md#how-long-it-takes) has the times.

### Highest use during this installation

Read from the containers' cgroups about every two seconds, 467 times, from the start until
one minute after everything was healthy. MiB. Own memory is anonymous plus kernel memory;
the file cache is what the container held at that moment. The peak is the kernel's and
includes file cache.

| Container | Highest own memory | File cache then | Peak | Limit |
|---|---|---|---|---|
| Argo CD's controller | 350 | 7 | 376 | 416 |
| Argo CD's repo server | 181 | 73 | 255 | 256 |
| Grafana | 133 | 58 | 191 | 192 |
| Kyverno's admission controller | 63 | 0 | 65 | 384 |
| Argo CD's server | 59 | 0 | 59 | 96 |
| Kyverno's reports controller | 49 | 2 | 54 | 128 |

- **Nothing was killed and no container restarted.**
- **The controller stays within its limit.** It stops at `GOMEMLIMIT` (350 MiB) again, now
  with the CRDs created during the installation, and 40 MiB are left to the limit at its
  peak. This answers the question that [the installation before](#2026-12-29--a-fresh-installation)
  left open.
- **The repo server and Grafana reach their limits, but not with their own memory**: nearly a
  third of it is file cache, which the kernel takes back. No container was held at its limit
  (`memory.events`, `max` 0).
- **The node** had 3043 MiB of own memory at most, and 5937 MiB with file cache, out of
  6 GiB. The host had 6837 MiB available at the lowest.

### At rest

At 00:37 UTC, 35 minutes after the cluster was created and more than five minutes after the
last test. One small trial pod (3 Mi) was still there, and Kyverno's admission controller had
been restarted twice by the tests before.

| Part | Idle | Budget ([ADR-0013](../architecture/decisions/0013-16-gb-host-baseline-and-resource-budget.md)) |
|---|---|---|
| Observability, the namespace `monitoring` | 465 Mi | 2048 MiB |
| Kyverno, both controllers | 115 Mi | 512 MiB |
| Core: everything else | **2951 MiB** | **2560 MiB** |
| **Everything** | **3531 MiB** (server 3521 MiB + load balancer 10 MiB) | 5120 MiB |

Observability and Kyverno are the sums of `kubectl top pods`. The core is what is left of
`docker stats`, so the page cache of the whole node is in it.

- **The total is within its budget, at 69 %. The core is 391 MiB over its own share.** That is
  not new and not from Kyverno: calculated the same way, the new cluster of 2026-12-29 had
  2909 MiB without Kyverno (3417 less 508).
- **K3s is the reason.** Its process alone has 1363 MiB of anonymous memory, against a
  planning allocation of 640 MiB for the node, which was measured on an empty cluster. Of the
  3521 MiB, 642 MiB are active file cache, which the kernel can take back.
- **Argo CD uses 416 Mi**, 285 of them its controller. The allocation is 896 MiB.
- **What Milestone 7 added** is Kyverno's 115 Mi, and what K3s needs for its CRDs, policies
  and reports. The second part cannot be told apart from the normal variation: 114 MiB more
  than the new cluster without Kyverno, while the older cluster with Kyverno had 3322 MiB
  half an hour before it was deleted, and 2981 MiB in the measurement of 2026-12-29.

## 2026-12-30 — a second new cluster, at rest

The cluster was deleted and created again to prove the
[order on a new cluster](../deployment/bootstrap.md#the-order-on-a-new-cluster), with the same 15
Applications. Measured at 12:19:32 UTC, 22 minutes after the cluster was created, 7 minutes
after everything was healthy and more than five after the last change.

| Part | Idle | The first new cluster, same day | Budget |
|---|---|---|---|
| Observability, the namespace `monitoring` | 430 Mi | 465 Mi | 2048 MiB |
| Kyverno, both controllers | 125 Mi | 115 Mi | 512 MiB |
| Core: everything else | **2793 MiB** | 2951 MiB | **2560 MiB** |
| **Everything** | **3348 MiB** (server 3337 MiB + load balancer 11 MiB) | 3531 MiB | 5120 MiB |

Calculated in the same way as [the first one](#2026-12-30--a-new-cluster-with-kyverno).

- **The same picture**: the total is within its budget, at 65 %, and the core is over its own
  share, by 233 MiB instead of 391. Of the 183 MiB between the two totals, 91 are active file
  cache (551 MiB here, 642 there). This cluster was also younger when it was measured.
- **K3s** has 1338 MiB of anonymous memory in its process (1363 there). Argo CD uses 385 Mi,
  261 of them its controller.
- **The node reached its cap of 6 GiB during the installation.** The kernel counted a peak of
  6146 MiB and 15,901 times at the limit (`memory.events`, `max`). It took file cache back:
  nothing was killed (`oom_kill` 0), no container restarted and no pod was evicted. At rest the
  node had 2779 MiB of own memory (anonymous and kernel). How much it had at the peak was not
  measured this time.
- The host had 7601 MiB available at the lowest.
