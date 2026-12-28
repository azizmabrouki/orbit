# Orbit as built

What runs today, on one laptop. The [architecture overview](../overview.md)
shows the target design; observability, policy enforcement, image signing
and a deployed portal are not built yet.

```mermaid
flowchart LR
  dev([Developer])

  subgraph github [GitHub]
    repo[(Repository<br/>main protected:<br/>pull request + required check)]
    ci[ci workflow<br/>Go · portal · chart · shell · secrets]
    image[image workflow<br/>build · Trivy scan · SBOM]
    app[GitHub App<br/>dev-tag pull request,<br/>auto-merged]
    ghcr[(GHCR<br/>images tagged by commit SHA)]
  end

  subgraph host [Laptop]
    bootstrap[bootstrap.sh<br/>creates the cluster,<br/>injects the age key]
    portal[orbit-portal<br/>read-only catalogue,<br/>127.0.0.1]
    checkout[(Local checkout)]

    subgraph cluster [k3d cluster · K3s · 6 GiB cap]
      argo[Argo CD<br/>manages itself,<br/>app of apps]
      appset[ApplicationSet<br/>one Application per<br/>app and environment]
      sops[sops-secrets-operator<br/>SopsSecret to Secret]
      traefik[Traefik<br/>Gateway API]
      demodev[orbit-demo<br/>namespace orbit-demo-dev]
      demoprod[orbit-demo<br/>namespace orbit-demo-prod]
    end
  end

  dev -->|pull request| repo
  repo -->|every pull request| ci
  repo -->|change under apps/| image
  image -->|push| ghcr
  image --> app
  app -->|env/dev.yaml tag| repo
  dev -->|promotion pull request<br/>env/prod.yaml tag| repo

  bootstrap --> argo
  repo -->|polled every ~3 min| argo
  argo --> appset
  argo --> sops
  argo --> traefik
  appset --> demodev
  appset --> demoprod
  ghcr -->|pull| demodev
  ghcr -->|pull| demoprod
  traefik -->|orbit-demo.dev.localhost| demodev
  traefik -->|orbit-demo.prod.localhost| demoprod

  checkout --> portal
```

| Part | Where it is defined |
|---|---|
| Cluster and bootstrap | `infrastructure/k3d/`, `infrastructure/scripts/bootstrap.sh` |
| Platform components | `gitops/platform/` (one directory per component) |
| Applications | `gitops/apps/<app>/orbit.yaml` and `env/<env>.yaml` |
| Golden Path chart | `helm/orbit-app/` |
| CI and image pipeline | `.github/workflows/` |
| Portal | `apps/orbit-portal/` |
