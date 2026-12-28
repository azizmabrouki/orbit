# Release flow: dev, promotion, rollback

Every change reaches the cluster through Git
([ADR-0003](../decisions/0003-gitops-delivery-with-argo-cd.md),
[ADR-0004](../decisions/0004-environments-and-promotion.md),
[ADR-0014](../decisions/0014-dev-tag-updates-through-auto-merged-pull-requests.md)).
Nobody runs a command against the cluster to deploy or roll back.

```mermaid
sequenceDiagram
  actor Dev as Developer
  participant Git as GitHub (main)
  participant CI as Image workflow
  participant Reg as GHCR
  participant Argo as Argo CD
  participant D as orbit-demo dev
  participant P as orbit-demo prod

  Dev->>Git: merge code change (pull request, checks green)
  Git->>CI: change under apps/orbit-demo/
  CI->>Reg: push image tagged with the commit SHA
  CI->>Git: dev-tag pull request, auto-merged
  Argo->>Git: poll
  Argo->>D: roll out the new tag

  Dev->>Git: promotion pull request, from the portal or by hand (copy dev tag to env/prod.yaml)
  Note over Dev,Git: merging is the approval
  Argo->>Git: poll
  Argo->>P: roll out the same image, nothing rebuilt

  Dev->>Git: Revert of the promotion pull request
  Argo->>Git: poll
  Argo->>P: roll back to the previous tag
```

Measured on 2026-12-28, from merge to the new version answering on its
hostname: dev 5 min 12 s (image build included), promotion 1 min 11 s and
2 min 8 s, rollback 3 min 38 s. Most of the variation is Argo CD's polling
interval (about 3 minutes).
