# Orbit as built

What runs today, on one laptop. The [architecture overview](../overview.md)
shows the target design; observability, policy enforcement and image signing
are not built yet.

```mermaid
---
config:
  layout: dagre
---
flowchart TB
  dev([Developer])

  subgraph github [GitHub]
    repo[(Repository<br/>main protected:<br/>pull request + required check)]
    ci[ci workflow<br/>Go · portal · chart · shell · secrets]
    image[image workflow<br/>build · Trivy scan · SBOM]
    app[CI's GitHub App<br/>dev-tag pull request,<br/>auto-merged]
    ghcr[(GHCR<br/>images tagged by commit SHA)]
  end

  subgraph host [Laptop]
    bootstrap[bootstrap.sh<br/>creates the cluster,<br/>injects the age key]

    subgraph cluster [k3d cluster · K3s · 6 GiB cap]
      argo[Argo CD<br/>manages itself,<br/>app of apps]
      appset[ApplicationSet<br/>one Application per<br/>app and environment]
      sops[sops-secrets-operator<br/>SopsSecret to Secret]
      traefik[Traefik<br/>Gateway API]

      subgraph apps [Applications · one namespace per environment]
        portal[orbit-portal · dev<br/>catalogue, create, promote]
        demo[orbit-demo · dev, prod]
        hello[hello-orbit · dev]
      end
    end
  end

  dev -->|pull requests by hand,<br/>merges| repo
  dev -->|browser,<br/>127.0.0.1:80 only| traefik
  repo -->|every pull request| ci
  repo -->|change under apps/| image
  image -->|push| ghcr
  image --> app
  app -->|env/dev.yaml tag| repo

  bootstrap --> argo
  repo -->|polled every ~3 min| argo
  argo --> appset
  argo --> sops
  argo --> traefik
  appset --> apps
  sops -->|application secrets| apps
  ghcr -->|pull| apps
  traefik -->|app.env.localhost| apps

  repo -->|manifests,<br/>git-sync every ~60 s| portal
  argo -.->|sync and health status,<br/>read-only| portal
  portal -->|pull requests: create, promote<br/>through its own GitHub App| repo
```

| Part | Where it is defined |
|---|---|
| Cluster and bootstrap | `infrastructure/k3d/`, `infrastructure/scripts/bootstrap.sh` |
| Platform components | `gitops/platform/` (one directory per component) |
| Applications | `gitops/apps/<app>/orbit.yaml`, `env/<env>.yaml` and `secrets/<env>.enc.yaml` |
| Golden Path chart | `helm/orbit-app/` |
| CI and image pipeline | `.github/workflows/` |
| Portal | `apps/orbit-portal/` (code), `gitops/apps/orbit-portal/` (deployment), `gitops/platform/portal-access/` (read access to Argo CD's status) |
| Port 80 on `127.0.0.1` | `infrastructure/k3d/orbit.yaml` |

The portal reads the manifests from its own copy of the repository and the
live status from Argo CD's `Application` resources
([ADR-0020](../decisions/0020-deployed-portal-data-sources.md)). It changes
nothing in the cluster: it opens pull requests, and a person merges them
([ADR-0021](../decisions/0021-portal-write-access.md)).
