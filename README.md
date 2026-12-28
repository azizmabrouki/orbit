# Orbit

[![ci](https://github.com/azizmabrouki/orbit/actions/workflows/ci.yaml/badge.svg?branch=main)](https://github.com/azizmabrouki/orbit/actions/workflows/ci.yaml?query=branch%3Amain)

> A production-inspired Internal Developer Platform for self-service
> application delivery.

Orbit gives developers a Golden Path from a pull request to a running
application. An application is described by a short `orbit.yaml` manifest
and one file per environment. CI builds, scans and publishes its image,
Argo CD deploys it from Git, and Traefik routes it through the Gateway API.
Promotion to prod and rollback are pull requests, not commands. Git is the
single source of truth.

It runs on one laptop, in a k3d cluster, at no cost.

## What works today

<!-- Source: docs/architecture/diagrams/platform-as-built.md. Keep this copy identical. -->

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

Shown working on the live cluster:

- **One-command bootstrap.** `bootstrap.sh` creates the k3d cluster,
  installs Argo CD once and hands the platform to it; from then on Argo CD
  manages itself and every component from Git
  ([Bootstrap](docs/deployment/bootstrap.md)).
- **Golden Path chart.** One Helm chart deploys every application, with a
  JSON schema as the developer contract, probes, a non-root security
  context, a NetworkPolicy and an HTTPRoute
  ([chart](helm/orbit-app/README.md)).
- **Environments from files.** An ApplicationSet creates one Argo CD
  Application per application and environment file; dev and prod run in
  their own namespaces ([Applications](docs/deployment/applications.md)).
- **Routing.** Traefik implements the Gateway API; each environment answers
  on `<app>.<env>.localhost` ([Gateway](docs/deployment/gateway.md)).
- **CI and image pipeline.** Every pull request runs the Go, portal, chart,
  shell and secrets checks behind one required check. A change to an
  application builds its image, scans it with Trivy, writes an SBOM, pushes
  it to GHCR and opens a dev-tag pull request that merges itself
  ([CI](docs/deployment/ci.md), [GitHub App](docs/deployment/github-app.md)).
- **Promotion and rollback by pull request.** Promotion copies the dev tag
  to `env/prod.yaml`; rollback is GitHub's Revert of that pull request
  ([runbook](docs/deployment/applications.md#promote-to-prod-and-roll-back)).
- **Platform secrets.** SOPS and age keep secrets encrypted in Git;
  sops-secrets-operator decrypts them only in the cluster
  ([Secrets](docs/deployment/secrets.md)).
- **Read-only developer portal.** A React page with a Go backend lists
  each application and its dev and prod tags, read from Git; it runs
  locally ([orbit-portal](apps/orbit-portal/README.md)).
- **Memory budget.** The cluster is capped at 6 GiB and every component is
  measured against its budget
  ([memory baseline](docs/operations/memory-baseline.md)).

## See it work

Argo CD shows prod synced to the promotion commit, with both new pods
healthy:

![Argo CD application tree of orbit-demo-prod: Healthy, Synced to main at commit 062e082, the promotion of 2d75f2c, with two running pods](docs/images/argocd-prod-synced.png)

The promotion is a one-line pull request; merging it is the approval:

![Merged pull request #35, "chore(orbit-demo): promote 2d75f2c to prod", which changes image.tag in env/prod.yaml from 4fac383 to 2d75f2c](docs/images/promotion-pr-merged.png)

The portal shows the tags Git asks for in each environment:

![Orbit portal page listing orbit-demo, team platform, with dev tag 2d75f2c, prod tag 4fac383 and the note "Different tags in dev and prod"](docs/images/portal-applications.png)

To run it yourself, follow the [10-minute demo](docs/demo.md).

## Release flow

Every change reaches the cluster through Git; nobody runs a command
against the cluster to deploy or roll back. See the
[release flow diagram](docs/architecture/diagrams/release-flow.md).

Measured on 2026-12-28, from merge to the new version answering on its
hostname:

| Step | Time |
|---|---|
| Code change to dev (image build included) | 5 min 12 s |
| Promotion to prod | 1 min 11 s |
| Rollback of prod | 3 min 38 s |

Most of the variation is Argo CD's Git polling interval, about 3 minutes.

## Technology

| Capability | Technology | Status |
|---|---|---|
| Local Kubernetes | k3d (K3s) | Built |
| Packaging | Helm, Orbit Golden Path chart | Built |
| GitOps | Argo CD + ApplicationSet | Built |
| Routing | Gateway API + Traefik | Built |
| Platform secrets | SOPS + age, sops-secrets-operator | Built |
| CI and registry | GitHub Actions, GHCR | Built |
| Supply-chain scanning | Trivy (vulnerability scan, CycloneDX SBOM) | Built |
| Developer portal, read-only | React, TypeScript, Vite, Go (runs locally) | Built |
| Application secrets | SOPS through the Golden Path contract | Planned |
| Observability | Prometheus, Grafana, Loki, Alloy | Planned |
| Policy | Kyverno | Planned |
| Image signing | cosign | Planned |
| Developer portal, deployed and self-service | Runs in the cluster, opens pull requests | Planned |

## Design decisions

Each choice is recorded as an architecture decision record, with the
options considered and the trade-offs, so the reasons stay with the code:
[decision index](docs/architecture/decisions/README.md).

## Documentation

- Architecture: [overview](docs/architecture/overview.md) (target design),
  [as built](docs/architecture/diagrams/platform-as-built.md),
  [release flow](docs/architecture/diagrams/release-flow.md)
- Deployment: [local setup](docs/deployment/local-setup.md),
  [bootstrap](docs/deployment/bootstrap.md),
  [applications](docs/deployment/applications.md),
  [gateway](docs/deployment/gateway.md),
  [secrets](docs/deployment/secrets.md), [CI](docs/deployment/ci.md),
  [GitHub App](docs/deployment/github-app.md)
- Operations: [memory baseline](docs/operations/memory-baseline.md)
- Demo: [10-minute walkthrough](docs/demo.md)

## Roadmap

- Application secrets through the Golden Path contract.
- Portal: deployed in the cluster with Argo CD sync and health status,
  then self-service (create an application, promote, both as pull
  requests).
- Observability: Prometheus, Grafana, Loki and Alloy, with Golden Path
  metrics scraped by default.
- Security: Kyverno policies and cosign image signing and verification.
- Reliability: failure scenarios and recovery of the cluster from Git and
  the age key.

## License

[MIT](LICENSE)
