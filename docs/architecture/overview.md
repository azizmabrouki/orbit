# Orbit Architecture

## Overview

Orbit is an Internal Developer Platform that provides a standardized
application delivery workflow — the **Golden Path**. Developers describe an
application in a short manifest; Orbit builds, secures, deploys, routes and
observes it.

Orbit runs entirely on a single developer workstation at no cost
([ADR-0001](decisions/0001-local-first-zero-cost-runtime.md),
[ADR-0013](decisions/0013-16-gb-host-baseline-and-resource-budget.md)).

This page describes the target design. For what runs today, see
[Orbit as built](diagrams/platform-as-built.md) and the
[release flow](diagrams/release-flow.md).

## Architecture principles

- Git as the source of truth
- Automated delivery
- Reproducible infrastructure
- Standardized application deployment
- Developer self-service
- Security integrated into the delivery lifecycle
- Observable workloads
- Every component has a clear purpose and fits the resource budget

## High-level architecture

```mermaid
flowchart LR
  dev([Developer])
  portal[Orbit Portal]
  repo[(GitHub repository)]
  ci[GitHub Actions<br/>test · build · scan · SBOM · sign]
  ghcr[(GHCR)]
  argo[Argo CD]

  dev -->|code and orbit.yaml| repo
  dev -->|self-service| portal
  portal -->|pull requests| repo
  repo -->|triggers| ci
  ci -->|push image| ghcr
  ci -->|update dev image tag| repo
  repo -->|desired state| argo
  argo -->|sync| cluster
  portal -.->|status| argo

  subgraph cluster [k3d / K3s cluster]
    pol[Policies · Kyverno]
    gw[Gateway API · Traefik]
    apps[Applications<br/>dev · prod]
    sops[SOPS operator]
    obs[Prometheus · Grafana<br/>Loki · Alloy]
    gw --> apps
    sops -->|Secrets| apps
    pol -->|check every pod| apps
    apps -. metrics and logs .-> obs
  end

  ghcr -->|pull| apps
  portal -.->|signals| obs
```

## Developer workflow

1. A developer adds an application with an `orbit.yaml` manifest — by hand or
   through the portal ([ADR-0002](decisions/0002-developer-contract.md)).
2. Merging to `main` triggers CI: test, build, vulnerability scan, SBOM, push
   to GHCR, signature ([ADR-0008](decisions/0008-ci-and-supply-chain-security.md),
   [ADR-0024](decisions/0024-keyless-image-signing.md)).
3. CI updates the application's dev image tag in Git through an
   auto-merged pull request; Argo CD deploys it to `dev`
   ([ADR-0003](decisions/0003-gitops-delivery-with-argo-cd.md),
   [ADR-0014](decisions/0014-dev-tag-updates-through-auto-merged-pull-requests.md)).
4. Promotion to `prod` is a pull request that copies the tested tag
   ([ADR-0004](decisions/0004-environments-and-promotion.md)).
5. The application is reachable at `<app>.<env>.localhost` and observable
   without extra configuration
   ([ADR-0005](decisions/0005-gateway-api-with-traefik.md),
   [ADR-0009](decisions/0009-observability.md)).

## Components

| Capability | Technology | Decision |
|---|---|---|
| Local Kubernetes | k3d (K3s) | [ADR-0001](decisions/0001-local-first-zero-cost-runtime.md) |
| Developer contract | Orbit manifest + Golden Path Helm chart | [ADR-0002](decisions/0002-developer-contract.md) |
| GitOps | Argo CD + ApplicationSets | [ADR-0003](decisions/0003-gitops-delivery-with-argo-cd.md) |
| Environments | `dev`, `prod`; promotion by pull request | [ADR-0004](decisions/0004-environments-and-promotion.md) |
| Routing | Gateway API + Traefik | [ADR-0005](decisions/0005-gateway-api-with-traefik.md) |
| Secrets | SOPS + age, decrypted in-cluster | [ADR-0006](decisions/0006-secrets-with-sops-and-age.md), [ADR-0018](decisions/0018-sops-secrets-operator.md), [ADR-0019](decisions/0019-application-secrets.md) |
| Developer portal | React, TypeScript, Vite + Go backend | [ADR-0007](decisions/0007-developer-portal.md), [ADR-0020](decisions/0020-deployed-portal-data-sources.md), [ADR-0021](decisions/0021-portal-write-access.md), [ADR-0022](decisions/0022-application-signals-in-the-portal.md) |
| CI and registry | GitHub Actions + GHCR | [ADR-0008](decisions/0008-ci-and-supply-chain-security.md) |
| Supply-chain security | Trivy (scanning, SBOM); cosign (keyless image signing, checked by Kyverno) | [ADR-0008](decisions/0008-ci-and-supply-chain-security.md), [ADR-0024](decisions/0024-keyless-image-signing.md) |
| Observability | Prometheus, Grafana, Loki, Alloy | [ADR-0009](decisions/0009-observability.md), [ADR-0022](decisions/0022-application-signals-in-the-portal.md) |
| Policy | Kyverno | [ADR-0010](decisions/0010-policy-enforcement-with-kyverno.md), [ADR-0023](decisions/0023-policy-scope-and-failure-behaviour.md) |
| Platform services | Go | [ADR-0011](decisions/0011-go-for-platform-services.md) |

## Repository layout

```text
apps/              application source code (sample workload, portal)
helm/orbit-app/    Golden Path chart
gitops/
  bootstrap/       root Application
  platform/        platform components
  apps/<name>/     orbit.yaml, env/<env>.yaml, secrets/<env>.enc.yaml
infrastructure/    local cluster configuration and bootstrap scripts
docs/              architecture, deployment and operations documentation
```

## Resource budget

Orbit's minimum supported host has 16 GB of RAM, with at least 6 GiB
available to containers
([ADR-0013](decisions/0013-16-gb-host-baseline-and-resource-budget.md)).
Every capability runs at the same time by default; observability and policy
enforcement can be switched off on a smaller host.

| Scope | Memory budget |
|---|---|
| Core platform (K3s, Argo CD, Traefik, SOPS operator, portal, applications) | ≤ 2.5 GiB |
| Observability (Prometheus, Grafana, Loki, Alloy) | ≤ 2 GiB |
| Policy enforcement (Kyverno) | ≤ 0.5 GiB |
| Everything enabled | ≤ 5 GiB |

On 2026-12-30 the core platform was over its share, at 2951 MiB, and the total was within its
budget, at 3531 MiB
([memory baseline](../operations/memory-baseline.md#2026-12-30--a-new-cluster-with-kyverno)).
What to do about it is an [open question](decisions/README.md#open-questions).

Every component sets explicit memory requests and limits and is measured
when it is installed. Measured values are documented under
[`docs/operations`](../operations/).

## Decisions

All architecture decisions are recorded in [`decisions/`](decisions/README.md).
