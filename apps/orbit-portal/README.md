# orbit-portal

orbit-portal is Orbit's developer portal
([ADR-0007](../../docs/architecture/decisions/0007-developer-portal.md)): a
React page served by a small Go backend. This first version is a read-only
catalogue. For each application in `gitops/apps/` it shows the team, the
image tags of dev and prod, and whether the two are the same.

It shows what **Git asks for**, not what is running: it does not talk to
Argo CD or the cluster. It runs only on the local machine and has no sign-in.

## Run it

From the repository root, with Go and Node.js installed
([Local setup](../../docs/deployment/local-setup.md)); no cluster is needed:

```sh
infrastructure/scripts/portal-run.sh
```

If the installation stops with `EBADENGINE`, Node.js is not version 26. With
nvm, run `nvm install` in `apps/orbit-portal/web/`.

Then open <http://127.0.0.1:8080>. The page reads the manifests of this
checkout each time it loads.

| Variable | Default | Meaning |
|---|---|---|
| `PORT` | `8080` | Port to listen on, on `127.0.0.1` only |
| `ORBIT_REPO_DIR` | this checkout | Repository to read the applications from |
| `WEB_DIR` | `web/dist` | Built frontend to serve; the script does not need it set |

To work on the frontend with live reload, run the backend and Vite in two
terminals, then open the address Vite prints:

```sh
cd apps/orbit-portal && go run .
cd apps/orbit-portal/web && npm ci --ignore-scripts && npm run dev
```

## Endpoints

| Request | Response |
|---|---|
| `GET /` | The page |
| `GET /api/apps` | 200 `{"apps":[{"name":…,"team":…,"tags":{"dev":…,"prod":…}}]}`; 500 `{"error":…}` if `gitops/apps/` cannot be read |
| `GET /healthz` | 200 `{"status":"ok"}` while the process runs |
| `GET /readyz` | 200 `{"status":"ready"}`; 503 if `gitops/apps/` cannot be read |

- An application is a directory in `gitops/apps/` with an `orbit.yaml` or an
  `env/*.yaml` file. Its name is the directory's name, as for its Argo CD
  Applications
  ([Applications](../../docs/deployment/applications.md)).
- `tags` has one entry per file in `env/`. An environment without a file has
  no entry, and the page shows it as "Not configured". The page shows only
  dev and prod
  ([ADR-0004](../../docs/architecture/decisions/0004-environments-and-promotion.md)).
- An application whose files cannot be read has an `error`, which the page
  shows on that application. The others are not affected.
- The backend reads only the fields the page shows. The chart's
  `values.schema.json` stays the contract, checked in CI.

## Test it

```sh
cd apps/orbit-portal && go test -race ./...
cd apps/orbit-portal/web && npm test
```
