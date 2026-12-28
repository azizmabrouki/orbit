# Observability

Every application on Orbit is observable without any configuration of its own
([ADR-0009](../architecture/decisions/0009-observability.md)). So far this
covers metrics and dashboards; logs follow.

| Component | What it does |
|---|---|
| Prometheus | Scrapes and stores the metrics |
| Prometheus Operator | Turns ServiceMonitors into Prometheus's configuration |
| kube-state-metrics | State of the Kubernetes objects: replicas, restarts, requests and limits |
| node-exporter | CPU, memory, disk and network of the node |
| Grafana | Shows the metrics as dashboards |

They come from the upstream chart `kube-prometheus-stack`, in namespace
`monitoring`, as one Argo CD Application:
[`gitops/platform/kube-prometheus-stack/`](../../gitops/platform/kube-prometheus-stack/).
Alertmanager, its rules and tracing are left out (ADR-0009).

## Open Grafana

Open <http://grafana.localhost> and sign in. It starts on the **Application**
dashboard: pick an application and an environment.

There is one account, `admin`. Its password was generated straight into an
encrypted file, so only somebody with access to the cluster, or with the age
key, can read it. This prints it in your terminal:

```sh
kubectl --context k3d-orbit -n monitoring get secret grafana-admin \
  -o jsonpath='{.data.admin-password}' | base64 -d; echo
```

Grafana answers only to a signed-in user: anonymous access, sign-up, basic
authentication and public links are off. The address is plain HTTP and works on
this machine only
([ADR-0021](../architecture/decisions/0021-portal-write-access.md)). Before it is
published anywhere else it needs TLS, because the password would cross the
network readable by anyone on the way.

### Replace the password

1. Run this from the repository root. It needs only the public key, and nobody
   sees the new password:

   ```sh
   file=gitops/platform/kube-prometheus-stack/manifests/grafana-admin.enc.yaml
   encrypted=$({
     sed -n '/^#/p' "$file"
     cat <<EOF
   apiVersion: isindir.github.com/v1alpha3
   kind: SopsSecret
   metadata:
     name: grafana-admin
     namespace: monitoring
   spec:
     secretTemplates:
       - name: grafana-admin
         stringData:
           admin-user: admin
   EOF
     printf '        admin-password: "%s"\n' "$(openssl rand -hex 32)"
   } | sops encrypt --filename-override "$file") &&
     printf '%s\n' "$encrypted" >"$file" || echo "failed: $file not changed" >&2
   ```

2. Open a pull request with the file, and merge it.
3. Once Argo CD has applied it, restart Grafana, which reads the password only
   when it starts:

   ```sh
   kubectl --context k3d-orbit -n monitoring delete pod -l app.kubernetes.io/name=grafana
   ```

## The dashboards

| Dashboard | Shows |
|---|---|
| **Application** | For one application in one environment: status, replicas, restarts, deployed image tag; requests per second, share of 5xx answers, latency; CPU, and memory against its limit |
| **Platform** | Node memory against its 6 GiB cap, disk space left, memory by namespace, sync and health of every Argo CD Application, requests and errors at the Gateway, size of Prometheus |

The Application dashboard needs nothing from the application. Its list holds
every Deployment `<app>` in a namespace `<app>-<env>`, so a new application is in
it as soon as it is deployed. The traffic panels use Traefik's measurements, not
the application's:

- **"No data"** in them means that the application has no route, or that nobody
  has called it.
- When **no replica is ready**, Traefik answers `503` itself and does not count
  the answer for the application. Status then says "Down", and the errors are on
  the Platform dashboard.

### Change a dashboard

The dashboards are JSON files in
[`manifests/dashboards/`](../../gitops/platform/kube-prometheus-stack/manifests/dashboards/).
Grafana loads them read-only, so what you change in the browser is never saved
there:

1. Open the dashboard, choose **Edit** and change it.
2. Choose **Export**. Under **Advanced options**, set the model to **Classic**
   (the files here are in that format) and leave **Share dashboard with another
   instance** off: it replaces the data source with a placeholder.
3. Replace the file with it, and open a pull request. CI checks that it is valid,
   that its `uid` is unique and that every panel uses the provisioned data
   source.

After the merge, Grafana shows the new version within about a minute of Argo CD
applying it, without a restart. A new dashboard also needs a line in
[`manifests/kustomization.yaml`](../../gitops/platform/kube-prometheus-stack/manifests/kustomization.yaml).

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
| `kubelet` | cAdvisor: CPU, memory, network and disk of every container | 2307 |
| `kube-state-metrics` | Kubernetes objects, without Secrets | 1868 |
| `node-exporter` | The node | 1625 |
| `kube-prometheus-stack-prometheus` | Prometheus and its config-reloader | 1396 |
| `argocd-application-controller` | State of every Argo CD Application | 761 |
| `kube-prometheus-stack-operator` | The operator | 572 |
| `orbit-demo` (3 pods) | The application | 330 |
| `traefik` | Requests and latency, for the Gateway and for each route | 324 |
| `coredns` | Cluster DNS | 227 |
| `hello-orbit` (1 pod) | The application | 110 |
| `orbit-portal` (1 pod) | The application | 6 |
| **Total** | | **9526** |

Counted on 2026-12-28 with
`count by (job)({__name__=~".+"})`.

The PodMonitors for Traefik and Argo CD are in this component, not in their own
charts, so that both still install with observability off.

In k3d the node is a container, so node-exporter sees the host's CPU, disks and
kernel. Only the total memory is the node's own: its 6 GiB cap
([ADR-0016](../architecture/decisions/0016-node-memory-cap.md)). What the node
uses of it comes from cAdvisor instead: `container_memory_working_set_bytes` with
`id="/"` for the whole node and `id="/k3s"` for K3s itself.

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

Prometheus has no login. It is not routed through the Gateway, and a
NetworkPolicy lets only Grafana and Prometheus itself connect to it. Use a
port-forward, which does not go through the pod network:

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

- Grafana has no permission in Kubernetes, and no token in its pod. Its port
  accepts connections only from Traefik.
- Prometheus authenticates to the kubelet with its pod's own token, which
  Kubernetes rotates. There is no long-lived token in a Secret.
- kube-state-metrics has no permission to read Secrets: its collector for them
  is off.
- **Known point:** the Prometheus Operator's ClusterRole can read and change
  every Secret in the cluster. This is the chart's default: the operator
  stores Prometheus's configuration in Secrets, and reads the ones that
  monitors refer to. Narrowing it is left to the security milestone.

## Memory

Every container has a request and a limit. Grafana's limit is its allocation in
ADR-0013, 192 MiB. The others add up to 640 MiB of their 896 MiB. Measurements:
[Memory baseline](memory-baseline.md).

Grafana starts one process for each data source plugin that comes with its image,
used or not. All of them together took 257 MiB; with Prometheus alone it is about
half. The others are listed in `disable_plugins` in the component's
[`values.yaml`](../../gitops/platform/kube-prometheus-stack/values.yaml): take
one out before adding a data source of its type.
