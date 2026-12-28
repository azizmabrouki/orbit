# Observability

Every application on Orbit is observable without any configuration of its own
([ADR-0009](../architecture/decisions/0009-observability.md)). So far this
covers metrics; dashboards and logs follow.

| Component | What it does |
|---|---|
| Prometheus | Scrapes and stores the metrics |
| Prometheus Operator | Turns ServiceMonitors into Prometheus's configuration |
| kube-state-metrics | State of the Kubernetes objects: replicas, restarts, requests and limits |
| node-exporter | CPU, memory, disk and network of the node |

They come from the upstream chart `kube-prometheus-stack`, in namespace
`monitoring`, as one Argo CD Application:
[`gitops/platform/kube-prometheus-stack/`](../../gitops/platform/kube-prometheus-stack/).
Alertmanager, its rules and tracing are left out (ADR-0009).

## How an application gets scraped

1. The application serves `/metrics` on its metrics port
   ([ADR-0017](../architecture/decisions/0017-separate-metrics-port.md)).
2. The Golden Path chart gives it a ServiceMonitor, unless its `orbit.yaml`
   sets `metrics.enabled: false`, and a NetworkPolicy that admits only
   namespace `monitoring` to that port.
3. Prometheus takes every ServiceMonitor in every namespace, and scrapes each
   pod every 30 s.

The chart renders a ServiceMonitor only once the cluster has the Prometheus
Operator's CRDs. The first time observability is installed, it appears with the
next comparison of each application by Argo CD, up to about three minutes later
(12 to 144 s when measured). Nothing has to be restarted.

## What is collected

| Job | Source | Active series |
|---|---|---|
| `kubelet` | cAdvisor: CPU, memory, network and disk of every container | 2136 |
| `kube-state-metrics` | Kubernetes objects, without Secrets | 1763 |
| `node-exporter` | The node | 1587 |
| `kube-prometheus-stack-prometheus` | Prometheus and its config-reloader | 1282 |
| `kube-prometheus-stack-operator` | The operator | 572 |
| `orbit-demo` (3 pods) | The application | 315 |
| `coredns` | Cluster DNS | 227 |
| `hello-orbit` (1 pod) | The application | 110 |
| `orbit-portal` (1 pod) | The application | 6 |
| **Total** | | **7998** |

Counted on 2026-12-28 with
`count by (job)({__name__=~".+"})`.

In k3d the node is a container, so node-exporter sees the host's CPU, disks and
kernel. Only the total memory is the node's own: its 6 GiB cap
([ADR-0016](../architecture/decisions/0016-node-memory-cap.md)).

### Why the K3s endpoints are not scraped

K3s runs the API server, the scheduler, the controller manager, kube-proxy and
the kubelet in one process. Each of their endpoints returns the metrics of all
of them: the kubelet's `/metrics` has about 49 000 series, of which 867 are the
kubelet's own. Scraping them would multiply the series by more than six for each
endpoint, to store the same values several times. Of the kubelet, only cAdvisor
is scraped.

## Storage and retention

Prometheus keeps **3 days, and at most 1 GB**, whichever comes first, on a 2Gi
volume of K3s's `local-path` class. That class does not enforce a volume's
size, so the 1 GB limit is what bounds the disk. A restart keeps the data;
switching observability off deletes it.

## Open Prometheus

Prometheus has no login and is not routed through the Gateway. Use a
port-forward:

```sh
kubectl --context k3d-orbit -n monitoring port-forward svc/kube-prometheus-stack-prometheus 9090
```

Then open <http://localhost:9090>. **Status > Target health** lists every
target. Some queries to start with:

```promql
up{namespace="orbit-demo-dev"}
sum by (namespace) (rate(http_requests_total{job="orbit-demo"}[5m]))
sum by (namespace, pod) (container_memory_working_set_bytes{container!=""})
```

## Switch it off

One value in [`gitops/platform/values.yaml`](../../gitops/platform/values.yaml),
changed with a pull request:

```yaml
observability:
  enabled: false
```

Argo CD then removes the Application, its workloads and **the stored metrics**.
The applications keep running, without a restart. Setting it back to `true`
installs everything again, with an empty history. Measured on 2026-12-28: off
in 8 s, on again in 88 s.

What stays runs nothing and costs no memory worth counting:

- The Prometheus Operator's CRDs, and with them each application's
  ServiceMonitor. Argo CD never deletes a CRD when an Application is deleted,
  since that would delete every resource of its kind.
- The Service `kube-prometheus-stack-kubelet` in `kube-system`. The operator
  creates it to find the kubelet, so it is not in Git and Argo CD does not know
  it. Switching on again uses it as it is. To remove it while observability is
  off:

  ```sh
  kubectl --context k3d-orbit -n kube-system delete service kube-prometheus-stack-kubelet
  ```

- The empty namespace `monitoring`.

## Permissions

- Prometheus authenticates to the kubelet with its pod's own token, which
  Kubernetes rotates. There is no long-lived token in a Secret.
- kube-state-metrics has no permission to read Secrets: its collector for them
  is off.
- **Known point:** the Prometheus Operator's ClusterRole can read and change
  every Secret in the cluster. This is the chart's default: the operator
  stores Prometheus's configuration in Secrets, and reads the ones that
  monitors refer to. Narrowing it is left to the security milestone.

## Memory

Every container has a request and a limit; the limits add up to 640 MiB of the
896 MiB that ADR-0013 allocates. Measurements:
[Memory baseline](memory-baseline.md).
