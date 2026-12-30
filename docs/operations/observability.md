# Observability

Every application on Orbit is observable without any configuration of its own
([ADR-0009](../architecture/decisions/0009-observability.md)): its metrics, its
logs, and a dashboard that shows both.

| Component | What it does |
|---|---|
| Prometheus | Scrapes and stores the metrics |
| Prometheus Operator | Turns ServiceMonitors into Prometheus's configuration |
| kube-state-metrics | State of the Kubernetes objects: replicas, restarts, requests and limits |
| node-exporter | CPU, memory, disk and network of the node |
| Alloy | Reads the logs of every container on the node and sends them to Loki |
| Loki | Stores the logs and searches them |
| Grafana | Shows the metrics and the logs as dashboards |

All of them run in namespace `monitoring`, as three Argo CD Applications:

| Application | Upstream chart |
|---|---|
| [`kube-prometheus-stack`](../../gitops/platform/kube-prometheus-stack/): everything but the logs | `kube-prometheus-stack`, from the Prometheus community |
| [`loki`](../../gitops/platform/loki/) | `loki`, from the **Grafana community**. Grafana Labs' own Loki chart is now for its enterprise product, and sends users of the open source version to this one ([ADR-0015](../architecture/decisions/0015-upstream-charts-and-images-for-platform-components.md)) |
| [`alloy`](../../gitops/platform/alloy/) | `alloy`, from Grafana Labs |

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

![The Application dashboard for orbit-demo in prod: status Healthy, 2 replicas wanted, up and ready, no restarts, an empty panel Last stop, image tag 65f57a8; almost 4 requests per second, no 5xx answers, latency of 0.6 ms (p50) and 2.0 ms (p95); CPU and memory of both pods, far below the limit of 128 MiB; and the newest log lines, one for each request](../images/grafana-application.png)

| Dashboard | Shows |
|---|---|
| **Application** | For one application in one environment: status, replicas, restarts, why the last container ended (**Last stop**, for example `OOMKilled`), deployed image tag; requests per second, share of 5xx answers, latency; CPU, and memory against its limit; its logs |
| **Platform** | Node memory against its 6 GiB cap, disk space left, memory by namespace, sync and health of every Argo CD Application, whether Argo CD's application controller is up (if not, the sync and health shown can be old), requests and errors at the Gateway, size of Prometheus |

The Application dashboard needs nothing from the application. Its list holds
every Deployment `<app>` in a namespace `<app>-<env>`, so a new application is in
it as soon as it is deployed. The traffic panels use Traefik's measurements, not
the application's:

- **"No data"** in them means that the application has no route, or that nobody
  has called it.
- When **no replica is ready**, Traefik answers `503` itself. The panels count
  requests per route, not per pod that answered, so these errors are there too,
  next to a Status of "Down". They are fast, and the latency then says nothing
  about the application.

### Read the logs

The **Logs** panel, at the bottom of the Application dashboard, shows the newest
300 lines of the chosen application and environment, from all its containers and
pods. Type in **Search logs** at the top to keep only the lines that contain that
text; upper and lower case count. Choose the period at the top right.

A line is there about a second after the application prints it. The lines of a
container that crashed, and of a pod that has been replaced, stay there too:
`kubectl logs` forgets them with the pod.

For any other search, open **Explore** in Grafana's menu and choose the data source
**Loki**:

| Search | Finds |
|---|---|
| `{application="orbit-demo", environment="prod"} \| json \| status >= 400` | The requests that failed: `json` makes a field of every key in the line |
| `{application="orbit-demo", environment="prod"} \| pod="<pod>"` | One pod |
| `{namespace="argocd"}` | A platform component |

Every line has the labels `namespace`, `application` (the pod's label
`app.kubernetes.io/name`), `environment` (applications only) and `container`. The
name of the pod is stored with the line, not as a label: Loki keeps a separate
stream for every combination of labels, and pod names never end.

### Signals in the portal

The [portal](../../apps/orbit-portal/README.md#signals) shows five numbers of the
Application dashboard on each application's card, and links to it. It asks
Prometheus itself, with the same definitions. **They are written twice**: in the
dashboard's JSON and in
[`signals.go`](../../apps/orbit-portal/signals.go). Change both together.

When the page says "Signals unavailable", the portal's log has the reason:

```sh
kubectl --context k3d-orbit -n orbit-portal-dev logs deploy/orbit-portal -c app | grep signals
```

- `signals disabled`: `PROMETHEUS_URL` is not set in
  `gitops/apps/orbit-portal/env/<env>.yaml`.
- `signals unavailable`, with a timeout or a refused connection: Prometheus is not
  running, observability is [switched off](#switch-it-off), or the NetworkPolicy
  does not let the portal in.

A failure of a few seconds can leave no trace in these numbers:
[Reliability](reliability.md#what-shows-it) says what was seen for each kind of failure.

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
   that its `uid` is unique and that every panel uses one of the two provisioned
   data sources.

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
| `kubelet` | cAdvisor: CPU, memory, network and disk of every container | 2471 |
| `kube-state-metrics` | Kubernetes objects, without Secrets | 2040 |
| `node-exporter` | The node | 1701 |
| `kube-prometheus-stack-prometheus` | Prometheus and its config-reloader | 1433 |
| `argocd-application-controller` | State of every Argo CD Application | 772 |
| `kube-prometheus-stack-operator` | The operator | 572 |
| `orbit-demo` (3 pods) | The application | 330 |
| `coredns` | Cluster DNS | 227 |
| `traefik` | Requests and latency, for the Gateway and for each route | 216 |
| `hello-orbit` (1 pod) | The application | 110 |
| `alloy` | Lines sent, dropped and retried | 13 |
| `loki` | Lines received and refused | 7 |
| `orbit-portal` (1 pod) | The application | 6 |
| **Total** | | **9898** |

Counted on 2026-12-29, before Kyverno was installed, with
`count by (job)({__name__=~".+"})`. The job `kyverno`, its two controllers, is therefore not
in the table or the total: it had 1156 series on 2026-12-30. Loki's number grows with the reasons for which
it has refused lines, and Traefik's with the kinds of requests it has seen: 18
series for each route and status code. Traefik's numbers per service are off,
because nothing reads them. They would be 18 more for each application, environment
and status code.

The PodMonitors for Traefik, Argo CD, Loki, Alloy and Kyverno are in
`kube-prometheus-stack`, not in their own charts: Traefik and Argo CD must install
with observability off, and Loki, Alloy and Kyverno before the Operator's CRDs exist.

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

### Metrics

Prometheus keeps **3 days, and at most 1 GB**, whichever comes first, on a 2Gi
volume of K3s's `local-path` class. That class does not enforce a volume's
size, so the 1 GB limit is what bounds the disk. A restart keeps the data;
switching observability off deletes it.

### Logs

Loki keeps every line for **3 days**, on a 2Gi volume of the same class. After
that its compactor, which runs every 10 minutes, deletes it from the disk about
two hours later. As with the metrics, a restart keeps the data and switching
observability off deletes it.

Loki has no limit by size on a file system, and `local-path` does not enforce the
volume's. What bounds the disk is how fast Loki accepts lines, 0.05 MB/s on
average (`ingestion_rate_mb`):

| | Lines in 3 days | On disk, compressed |
|---|---|---|
| At that limit without a pause | 13.6 GB | 0.6 to 1.8 GB |
| Measured on 2026-12-29, Orbit idle | 106 MB (35 MB a day) | about 25 MB (8 MB a day) |

The first row uses what real logs of Orbit compress to in full blocks: 7.6 times
for Grafana's, 13.5 for orbit-demo's, 22 for Argo CD's. At idle the blocks are small
and compress 4.8 times. Text that does not compress, such as random data, could fill
the 13.6 GB and more than the volume.

### When lines are lost

Alloy reads the files that the kubelet writes for each container on the node, and
remembers every few seconds how far it has come. So a restart loses nothing: Alloy
goes on where it stopped, and while Loki is away the lines wait in the files. After
a hard kill it reads the last seconds again, and Loki stores a line that it already
has only once. With
20 lines per second and a restart or a hard kill of either of them, none was lost
and none was stored twice.

Lines are lost in these cases:

- **An application prints far too much.** Each namespace may send 50 lines per
  second, and up to 20 000 at once after a quiet time. Alloy drops the rest, so
  that one noisy application loses its own lines and not everybody's. This shows
  which one, in Prometheus:

  ```promql
  sum by (label_value) (increase(loki_process_dropped_lines_by_label_total[1h])) > 0
  ```

- **All of them together print too much**, or one prints lines of much more than
  1 KB at that rate. Loki then refuses what exceeds its limit, Alloy sends it
  again, and every application's lines arrive later. They are lost only if the
  kubelet deletes the file first: it keeps 50 MiB for each container.
  `loki_discarded_samples_total` with `reason="rate_limited"` rises meanwhile. It
  counts every attempt, so it is higher than the number of lines.
- **The lines are old when Alloy first finds them.** Loki refuses a line that is
  more than an hour older than the newest one of its stream. On the first
  installation, with 25 528 lines waiting on the node, that was 3.

## Open Prometheus, Loki or Alloy

Prometheus has no login. It is not routed through the Gateway, and a
NetworkPolicy lets only three connect to it: Grafana, Prometheus itself, and the
portal's pods in `orbit-portal-dev` and `orbit-portal-prod`
([ADR-0022](../architecture/decisions/0022-application-signals-in-the-portal.md)).
An application cannot add itself, because the rule is platform configuration. Use a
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

Loki and Alloy have no login either. Loki accepts connections only from Alloy,
Grafana and Prometheus, and Alloy only from Prometheus. The whole list is in
[Network rules](network.md). Alloy's page shows what it
reads and sends:

```sh
kubectl --context k3d-orbit -n monitoring port-forward ds/alloy 12345
```

## Switch it off

One value in [`gitops/platform/values.yaml`](../../gitops/platform/values.yaml),
changed with a pull request:

```yaml
observability:
  enabled: false
```

Argo CD then removes the three Applications, their workloads and **the stored
metrics and logs**. The applications keep running, without a restart. Setting it
back to `true` installs everything again, with an empty history. Measured on
2026-12-29: off in 12 s, on again in 51 s. Meanwhile the portal works as before,
says "Signals unavailable", and its links to the dashboards lead nowhere.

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
- On the node, `/var/lib/alloy`: a few KB that say how far each log file was read.
  Switched on again, Alloy goes on from there. It collects what was printed in the
  meantime, as far as the kubelet still has it, but not the lines that were deleted
  with Loki's volume.

## Permissions

- Grafana has no permission in Kubernetes, and no token in its pod. Its port
  accepts connections only from Traefik.
- Prometheus authenticates to the kubelet with its pod's own token, which
  Kubernetes rotates. There is no long-lived token in a Secret.
- kube-state-metrics has no permission to read Secrets: its collector for them
  is off.
- **Alloy runs as root**, as the only component that Orbit installs. The log files
  on the node belong to root, and nobody else may read them. The other way, asking
  the Kubernetes API for the logs, would lose the last lines of a container that
  crashed or was replaced. Everything else that root could do is taken away: no
  capabilities, no privilege escalation, a read-only file system, and only two
  directories of the node, `/var/log/pods` read-only and `/var/lib/alloy`.
- In Kubernetes, Alloy may only get, list and watch pods, to know which file
  belongs to which application. The chart's own role would let it read every Secret
  and ConfigMap, so it is off and
  [`manifests/rbac.yaml`](../../gitops/platform/alloy/manifests/rbac.yaml) replaces
  it. Loki has no permission and no token.
- **Whoever signs in to Grafana reads the logs of every application and of the
  platform.** Alloy removes nothing from them, so a secret that an application
  prints is readable there for three days.
- **Known point:** the Prometheus Operator's ClusterRole can read and change
  every Secret in the cluster. This is the chart's default: the operator
  stores Prometheus's configuration in Secrets, and reads the ones that
  monitors refer to. The chart has no setting to limit this
  ([Who can read Secrets](../deployment/secrets.md#who-can-read-secrets-and-why)).

## Memory

Every container has a request and a limit. Grafana's limit is its allocation in
ADR-0013, 192 MiB, and so is Loki's, 384 MiB, which it needs for searches. Alloy's
is 160 MiB of its 256 MiB. The others add up to 640 MiB of their 896 MiB.
Measurements: [Memory baseline](memory-baseline.md).

Grafana starts one process for each data source plugin that comes with its image,
used or not. All of them together took 257 MiB; with those for Prometheus and Loki
alone it is about half. The others are listed in `disable_plugins` in the component's
[`values.yaml`](../../gitops/platform/kube-prometheus-stack/values.yaml): take
one out before adding a data source of its type.
