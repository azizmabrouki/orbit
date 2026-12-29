# Network rules

Which pod may connect to which. The rules are NetworkPolicies, enforced by K3s's
own controller
([ADR-0001](../architecture/decisions/0001-local-first-zero-cost-runtime.md)).
They cover incoming connections only: every pod may still connect out.

In the namespaces `argocd`, `traefik`, `sops-secrets-operator`, `monitoring` and
`kyverno`, and in every application's namespace, a rule named `default-deny-ingress`
refuses everything, and the rules beside it let in only what is needed.

## Who may connect to what

| Pods | Reached from | Port | Rule |
|---|---|---|---|
| Traefik | Anywhere: it is the front door | `web` (8000) | [`traefik/manifests/`](../../gitops/platform/traefik/manifests/networkpolicies.yaml) |
| Traefik | Prometheus | `metrics` (9100) | The same file |
| sops-secrets-operator | Nobody | | [`sops-secrets-operator/manifests/`](../../gitops/platform/sops-secrets-operator/manifests/networkpolicy.yaml) |
| Argo CD's server and ApplicationSet controller | Nobody; the UI is used [through a port-forward](../deployment/bootstrap.md#reaching-the-ui) | | [`argocd/manifests/`](../../gitops/platform/argocd/manifests/networkpolicy.yaml) |
| Argo CD's Redis | Argo CD's server, controller and repo server | `redis` (6379) | The chart, switched on in [`argocd/values.yaml`](../../gitops/platform/argocd/values.yaml) |
| Argo CD's repo server | Argo CD's server, controller and ApplicationSet controller | `repo-server` (8081) | The chart |
| Argo CD's controller and repo server | Every pod in `monitoring` | `metrics` (8082, 8084) | The chart |
| Prometheus | Itself; Grafana; the portal's pods ([ADR-0022](../architecture/decisions/0022-application-signals-in-the-portal.md)) | `http-web` (9090); its own pod on every port | [`kube-prometheus-stack/manifests/`](../../gitops/platform/kube-prometheus-stack/manifests/networkpolicies.yaml) |
| Grafana | Every pod in `traefik` | `grafana` (3000) | The same file |
| kube-state-metrics, Prometheus Operator | Prometheus | `http` (8080) | The same file |
| Loki | Alloy, Grafana, Prometheus | `http-metrics` (3100) | [`loki/manifests/`](../../gitops/platform/loki/manifests/networkpolicy.yaml) |
| Alloy | Prometheus | `http-metrics` (12345) | [`alloy/manifests/`](../../gitops/platform/alloy/manifests/networkpolicy.yaml) |
| Kyverno's admission and reports controllers | Prometheus | `metrics-port`, `metrics` (8000) | [`kyverno/manifests/`](../../gitops/platform/kyverno/manifests/networkpolicies.yaml) |
| An application's pods | Every pod in `traefik`, if it has a route | The application port | The Golden Path chart ([Applications](../deployment/applications.md#networkpolicy)) |
| An application's pods | Every pod in `monitoring`, if it has metrics | The metrics port | The Golden Path chart |
| Any other pod in an application's namespace | Nobody | | The Golden Path chart, `default-deny-ingress` |

Since anyone may connect to Traefik, any pod can also open every published hostname
through it, like a browser on the host.

### What the rules do not cover

- **Outgoing connections.** Any pod can connect to the Internet and to everything
  that no rule protects.
- **node-exporter** uses the node's network and not one of its own, so no
  NetworkPolicy applies to it. Any pod can read the node's metrics on port 9100.
- **`kube-system` and `default`** have no rules. They belong to K3s: CoreDNS must
  answer every pod, and ServiceLB's pod there carries the web traffic to Traefik.
- **Connections from the node itself.** No rule stops them, and the platform depends
  on it: the kubelet's probes, `kubectl port-forward`, and the Kubernetes API's own
  connections to a pod, such as Kyverno's webhook. So whoever may use port-forward
  reaches every port.

## Adding a rule

A new platform component starts with nobody allowed in, if its namespace has the
default deny. Give a new namespace one too, in the component's `manifests/`
directory. Use the chart's own rule where it is narrow enough, and a rule in
`manifests/` where it is not. To name a pod in another namespace, put
`namespaceSelector` and `podSelector` in the same item of `from`: as two items, each
of them lets in more than intended.

A rule acts on new connections. One that is already open stays open, so a mistake may
show only after minutes, or when a pod restarts.

## Checking

From a throwaway pod in `kube-system`: no rule here lets that namespace in, and it is one
where a pod with a public image may start ([Policies](policies.md#where-they-apply)).
`wget` must fail for the first address and answer for the second:

```sh
kubectl --context k3d-orbit -n kube-system run np-test --rm -i --restart=Never \
  --image=busybox:1.37 -- sh -c '
    wget -T 3 -qO- --no-check-certificate https://argocd-server.argocd/healthz
    wget -T 3 -qO- --header "Host: orbit-demo.dev.localhost" http://traefik.traefik'
```

Every rule in the cluster:

```sh
kubectl --context k3d-orbit get networkpolicies --all-namespaces
```

That Prometheus still reaches everything it reads: **Status > Target health**
([Observability](observability.md#open-prometheus-loki-or-alloy)).

## When Argo CD is cut off

A mistake in the rules of `argocd` can stop its controller from reaching its Redis or
its repo server. Applications then show `Unknown` with a `ComparisonError` that says
`connection refused` or `i/o timeout`, and a correction in Git no longer reaches the
cluster. Everything that runs keeps running. The way back:

1. Correct the rules in Git, through a pull request as usual, or revert the change.
2. Add a rule that lets everything in, by hand:

   ```sh
   kubectl --context k3d-orbit -n argocd apply -f - <<'EOF'
   apiVersion: networking.k8s.io/v1
   kind: NetworkPolicy
   metadata:
     name: allow-all-ingress
   spec:
     podSelector: {}
     ingress:
       - {}
   EOF
   ```

   Argo CD works again and reads the correction within about three minutes. To not
   wait:

   ```sh
   kubectl --context k3d-orbit -n argocd annotate application argocd \
     argocd.argoproj.io/refresh=hard --overwrite
   ```

3. When `argocd` is `Synced` at the corrected commit, remove the rule. Argo CD does
   not do it, because the rule is not in Git. Until then, every pod in the cluster can
   connect to Argo CD.

   ```sh
   kubectl --context k3d-orbit -n argocd delete networkpolicy allow-all-ingress
   ```

Do not delete the wrong rules instead. Argo CD puts them back at once, from the commit
it read last, and is cut off again before it has seen the correction.
