# Orbit as built

What runs today, on one laptop. The [architecture overview](../overview.md)
shows the target design.

```mermaid
---
config:
  layout: dagre
---
flowchart TB
  dev([Developer])

  subgraph github [GitHub]
    repo[(Repository<br/>main protected:<br/>pull request + required check)]
    ci[ci workflow<br/>Go · portal · chart · shell · secrets · policies]
    image[image workflow<br/>build · Trivy scan · SBOM,<br/>cosign signature]
    app[CI's GitHub App<br/>dev-tag pull request,<br/>auto-merged]
    ghcr[(GHCR<br/>images tagged by commit SHA)]
  end

  subgraph host [Laptop]
    bootstrap[bootstrap.sh<br/>creates the cluster,<br/>injects the age key]

    subgraph cluster [k3d cluster · K3s · 6 GiB cap]
      argo[Argo CD<br/>manages itself,<br/>app of apps]
      appset[ApplicationSet<br/>one Application per<br/>app and environment]
      sops[sops-secrets-operator<br/>SopsSecret to Secret]
      policy[Policies · Kyverno<br/>refuse workloads that break<br/>a basic rule, and images<br/>without Orbit's signature]
      traefik[Traefik<br/>Gateway API]

      subgraph apps [Applications · one namespace per environment, closed by network rules]
        portal[orbit-portal · dev<br/>catalogue, signals,<br/>create, promote]
        demo[orbit-demo · dev, prod]
        hello[hello-orbit · dev]
      end

      subgraph obs [Observability · can be switched off]
        prom[Prometheus<br/>metrics, kept 3 days]
        alloy[Alloy<br/>reads the logs of<br/>every container]
        loki[Loki<br/>logs, kept 3 days]
        grafana[Grafana<br/>dashboards, login required]
      end
    end
  end

  dev -->|pull requests by hand,<br/>merges| repo
  dev -->|browser,<br/>127.0.0.1:80 only| traefik
  repo -->|every pull request| ci
  repo -->|change under apps/| image
  image -->|image and signature| ghcr
  image --> app
  app -->|env/dev.yaml tag| repo

  bootstrap --> argo
  repo -->|polled every ~3 min| argo
  argo --> appset
  argo --> sops
  argo --> policy
  argo --> traefik
  argo --> obs
  appset --> apps
  sops -->|application secrets| apps
  ghcr -->|pull| apps
  ghcr -.->|signature| policy
  policy -->|check every pod| apps
  traefik -->|app.env.localhost| apps
  traefik -->|grafana.localhost| grafana

  repo -->|manifests,<br/>git-sync every ~60 s| portal
  argo -.->|sync and health status,<br/>read-only| portal
  portal -->|pull requests: create, promote<br/>through its own GitHub App| repo

  apps -.->|metrics| prom
  traefik -.->|requests per route| prom
  apps -.->|logs| alloy
  alloy -->|logs| loki
  prom -.->|metrics| grafana
  loki -.->|logs| grafana
  prom -.->|numbers on each card,<br/>read-only| portal
```

| Part | Where it is defined |
|---|---|
| Cluster and bootstrap | `infrastructure/k3d/`, `infrastructure/scripts/bootstrap.sh` |
| Platform components | `gitops/platform/` (one directory per component) |
| Applications | `gitops/apps/<app>/orbit.yaml`, `env/<env>.yaml` and `secrets/<env>.enc.yaml` |
| Golden Path chart | `helm/orbit-app/` |
| CI and image pipeline | `.github/workflows/` |
| Portal | `apps/orbit-portal/` (code), `gitops/apps/orbit-portal/` (deployment), `gitops/platform/portal-access/` (read access to Argo CD's status) |
| Observability | `gitops/platform/kube-prometheus-stack/` (Prometheus and Grafana), `loki/` and `alloy/` next to it; `observability.enabled` in `gitops/platform/values.yaml` switches them off |
| Policies and the signature check | `gitops/platform/kyverno/policies/`; CI runs the basic rules with `infrastructure/scripts/validate-policies.sh` |
| Network rules | `helm/orbit-app/` for the applications; `networkpolic*.yaml` or the chart's values of each platform component |
| Port 80 on `127.0.0.1` | `infrastructure/k3d/orbit.yaml` |

Prometheus also scrapes the platform itself: Argo CD's controller, Traefik, the
node and the observability components. Alloy reads the logs of the platform's
containers too ([Observability](../../operations/observability.md)).

Two parts check each pod. The Kubernetes API applies the basic rules itself, from
objects that Kyverno generates, so they hold while Kyverno is down. Kyverno checks
the signature, and while it cannot, no new application pod starts, with one gap: while
Kyverno is scaled to 0, an image written with a digest is accepted
([While Kyverno is stopped](../../operations/policies.md#while-kyverno-is-stopped)). In the
platform's own namespaces a broken rule is only reported, and signatures are not checked
([Policies](../../operations/policies.md)). The network rules close the platform's
namespaces too, with the exceptions in
[What the rules do not cover](../../operations/network.md#what-the-rules-do-not-cover).

The portal reads the manifests from its own copy of the repository, the live
status from Argo CD's `Application` resources
([ADR-0020](../decisions/0020-deployed-portal-data-sources.md)), and the numbers on
each card from Prometheus
([ADR-0022](../decisions/0022-application-signals-in-the-portal.md)). It changes
nothing in the cluster: it opens pull requests, and a person merges them
([ADR-0021](../decisions/0021-portal-write-access.md)).
