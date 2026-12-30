# Orbit

[![ci](https://github.com/azizmabrouki/orbit/actions/workflows/ci.yaml/badge.svg?branch=main)](https://github.com/azizmabrouki/orbit/actions/workflows/ci.yaml?query=branch%3Amain)

> A production-inspired Internal Developer Platform for self-service
> application delivery.

Orbit gives developers a Golden Path from a pull request to a running
application. An application is described by a short `orbit.yaml` manifest
and one file per environment, written by hand or by the developer portal.
CI builds, scans and publishes its image, Argo CD deploys it from Git, and
Traefik routes it through the Gateway API. Promotion to prod and rollback
are pull requests, not commands. Git is the single source of truth.

It runs on one laptop, in a k3d cluster, at no cost.

**Start here:** the [developer guide](docs/developers/README.md) takes an
application from an image to prod; the [12-minute demo](docs/demo.md) shows
the platform at work.

## What works today

<!-- Source: docs/architecture/diagrams/platform-as-built.md. Keep this copy identical. -->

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
  shell, secrets and policy checks behind one required check. A change to an
  application builds its image, scans it with Trivy, writes an SBOM, pushes
  it to GHCR, signs it and opens a dev-tag pull request that merges itself
  ([CI](docs/deployment/ci.md), [GitHub App](docs/deployment/github-app.md)).
- **Promotion and rollback by pull request.** Promotion copies the dev tag
  to `env/prod.yaml`; rollback is GitHub's Revert of that pull request
  ([runbook](docs/deployment/applications.md#promote-to-prod-and-roll-back)).
- **Secrets.** SOPS and age keep secrets encrypted in Git;
  sops-secrets-operator decrypts them only in the cluster. An application
  declares its secrets by name and reads them as environment variables
  ([Secrets](docs/deployment/secrets.md)).
- **Self-service developer portal.** A React page with a Go backend,
  deployed on Orbit like any other application. It shows each application's
  dev and prod tags with their live Argo CD status, how it is doing
  (replicas, requests, errors, latency, memory), and opens the pull
  requests that create an application and promote it to prod. It never
  merges ([orbit-portal](apps/orbit-portal/README.md)).
- **Basic rules for every workload.** The cluster refuses a workload that, for
  example, runs as root or has no memory limit, and CI refuses it before it is
  merged. The rules are Kyverno's, and the Kubernetes API applies them even while
  Kyverno is down. The platform's own namespaces are reported, not refused
  ([Policies](docs/operations/policies.md)).
- **Only Orbit's own images.** CI signs every application image without a stored
  key, and the cluster refuses a new application pod whose image does not have that
  signature. The first pods of a new cluster are the exception: they start before the
  policies. The portal's `git-sync` sidecar, from `registry.k8s.io`, is allowed and not
  checked for a signature ([Policies](docs/operations/policies.md)), and a gap stays
  [while Kyverno is stopped](docs/operations/policies.md#while-kyverno-is-stopped).
- **Closed by default.** A pod of an application or of the platform accepts only the
  connections that a network rule allows
  ([Network rules](docs/operations/network.md)). The exceptions are in
  [What the rules do not cover](docs/operations/network.md#what-the-rules-do-not-cover).
- **Observability by default.** Prometheus, Grafana, Loki and Alloy give every
  application metrics, logs and a dashboard, without any configuration of its own.
  One value in Git switches them off
  ([Observability](docs/operations/observability.md)).
- **Failures measured.** With one replica, an application whose process hangs is
  without an answer for 28 to 35 s (three runs). After the node was killed, the
  applications answered 15 s after it was started again, by hand (one run)
  ([Reliability](docs/operations/reliability.md)).
- **Reachable from this machine only.** The cluster publishes port 80 on
  `127.0.0.1` ([Local setup](docs/deployment/local-setup.md#what-the-cluster-contains)).
- **Memory budget.** The cluster is capped at 6 GiB and every component is
  measured against its budget
  ([memory baseline](docs/operations/memory-baseline.md)).

## See it work

The portal shows what Git asks for in each environment, what Argo CD reports
about it, and how the application is doing:

![Orbit portal page with a "Create application" button and three cards, hello-orbit, orbit-demo and orbit-portal, each with its image tags and, for every environment it has, "Synced · Healthy", ready replicas, requests per second, share of 5xx answers, p95 latency, memory and a link to its dashboard](docs/images/portal-catalogue.png)

**Open dashboard** leads to the same numbers over time, next to the application's
logs. No application had to be configured for it:

![The Application dashboard in Grafana for orbit-demo in prod: Healthy, 2 of 2 replicas ready, no last stop, almost 4 requests per second, no 5xx answers, latency, CPU and memory of both pods, and their newest log lines](docs/images/grafana-application.png)

The portal's form opens the pull request that adds an application. `hello-orbit` was
added this way, in
[pull request #60](https://github.com/azizmabrouki/orbit/pull/60):

![The create form filled in: name hello-orbit, team platform, image ghcr.io/azizmabrouki/orbit-demo, tag 30aad4c, port 8080, size small, reachable from outside the cluster](docs/images/portal-create-form.png)

A promotion is a pull request too, and merging it is the approval. Prod
answered with the new version 2 min 8 s after this one was merged:

![Merged pull request #65, opened by the portal: "chore(orbit-demo): promote 30aad4c to prod", with prod's tag now, 4fac383, and after merging, 30aad4c](docs/images/promotion-pr-merged.png)

To run it yourself, follow the [12-minute demo](docs/demo.md). A second,
[two-minute demo](docs/demo-security.md) shows what the cluster refuses.

## Release flow

Every change reaches the cluster through Git; nobody runs a command
against the cluster to deploy or roll back. See the
[release flow diagram](docs/architecture/diagrams/release-flow.md).

Measured on 2026-12-28, between 11:59 and 12:13 UTC, from merge to the new
version answering on its hostname:

| Step | Time |
|---|---|
| Code change to dev (image build included) | 5 min 12 s |
| Promotion to prod | 1 min 11 s |
| Rollback of prod | 3 min 38 s |

Most of the variation is Argo CD's Git polling interval, about 3 minutes.
The promotion shown above, at 19:15 UTC the same day, took 2 min 8 s. Of 57
requests sent to prod during that switch, about 2 s apart, none failed.

## Technology

| Capability | Technology | Status |
|---|---|---|
| Local Kubernetes | k3d (K3s) | Built |
| Packaging | Helm, Orbit Golden Path chart | Built |
| GitOps | Argo CD + ApplicationSet | Built |
| Routing | Gateway API + Traefik | Built |
| Platform and application secrets | SOPS + age, sops-secrets-operator | Built |
| CI and registry | GitHub Actions, GHCR | Built |
| Supply-chain scanning | Trivy (vulnerability scan, CycloneDX SBOM) | Built |
| Developer portal, self-service | React, TypeScript, Vite, Go; runs in the cluster, opens pull requests | Built |
| Metrics | Prometheus, scraping every application by default | Built |
| Dashboards | Grafana, one dashboard for every application and one for the platform | Built |
| Logs | Loki and Alloy, for every container, kept for three days | Built |
| Policy | Kyverno, basic rules for every workload; refuses what breaks them outside the platform | Built |
| Image signing | cosign, keyless in CI; Kyverno refuses application images without the signature | Built |

## Design decisions

Each choice is recorded as an architecture decision record, with the
options considered and the trade-offs, so the reasons stay with the code:
[decision index](docs/architecture/decisions/README.md).

## Documentation

- Developers: [from an image to prod](docs/developers/README.md)
- Architecture: [overview](docs/architecture/overview.md) (target design),
  [as built](docs/architecture/diagrams/platform-as-built.md),
  [release flow](docs/architecture/diagrams/release-flow.md)
- Deployment: [local setup](docs/deployment/local-setup.md),
  [bootstrap](docs/deployment/bootstrap.md),
  [applications](docs/deployment/applications.md),
  [gateway](docs/deployment/gateway.md),
  [secrets](docs/deployment/secrets.md), [CI](docs/deployment/ci.md),
  [CI's GitHub App](docs/deployment/github-app.md),
  [the portal's GitHub App](docs/deployment/portal-github-app.md)
- Operations: [observability](docs/operations/observability.md),
  [reliability](docs/operations/reliability.md),
  [policies](docs/operations/policies.md),
  [network rules](docs/operations/network.md),
  [memory baseline](docs/operations/memory-baseline.md)
- Demo: [12-minute walkthrough](docs/demo.md),
  [what the cluster refuses](docs/demo-security.md)

## Roadmap

- Portfolio quality: a last pass over the diagrams, the demo and the documentation.

## License

[MIT](LICENSE)
