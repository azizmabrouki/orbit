# GitHub App for the portal

The developer portal acts on the Orbit repository as its own GitHub App
([ADR-0021](../architecture/decisions/0021-portal-write-access.md)). This
page covers how to create and install the app, give its key to the portal,
and rotate, suspend or remove it.

**This is not the app CI uses.** Orbit has two, and they share nothing:

| | Portal's app (this page) | [CI's app](github-app.md) |
|---|---|---|
| Used by | The portal, in the cluster | The `dev-tag` job, in GitHub Actions |
| Private key kept in | `gitops/apps/orbit-portal/secrets/<env>.enc.yaml`, encrypted | The repository secret `ORBIT_CI_APP_PRIVATE_KEY` |
| Client ID kept in | `GITHUB_APP_CLIENT_ID` in `gitops/apps/orbit-portal/env/<env>.yaml` | The repository variable `ORBIT_CI_APP_CLIENT_ID` |

Never use one app's key for the other: suspending one must not stop the
other.

Before the key goes into a cluster, that cluster must publish port 80 on
`127.0.0.1` only (ADR-0021), because the portal has no sign-in. Check it with
`docker port k3d-orbit-serverlb 80`, which must print `127.0.0.1:80` and
nothing else.

## Setting it up

Done once, by the repository owner.

1. **Create the app**: GitHub → Settings → Developer settings → GitHub Apps
   → New GitHub App.
   - GitHub App name: any globally unique name that differs from CI's app,
     for example `orbit-portal-<owner>`.
   - Homepage URL: the repository's URL.
   - Webhook: untick **Active**. The app receives no events.
   - Repository permissions: **Contents: Read and write**, **Pull requests:
     Read and write**. Metadata: Read is added automatically. Nothing else.
     In particular no Workflows permission, so the app cannot change
     `.github/workflows/`.
   - Where can this GitHub App be installed: **Only on this account**.
2. **Install it**: in the app's settings, Install App → your account →
   **Only select repositories** → the Orbit repository.
3. **Generate a private key**: in the app's settings, Private keys →
   Generate a private key. A `.pem` file downloads.
4. **Encrypt the key** into the portal's secret file: run the block in
   [Encrypting the key](#encrypting-the-key), then delete the `.pem`.
5. **Configure the portal**, in the same pull request as the encrypted file:

   ```yaml
   # gitops/apps/orbit-portal/orbit.yaml
   env:
     GITHUB_REPOSITORY: "<owner>/<repository>"
   secrets:
     keys: [GITHUB_APP_PRIVATE_KEY]
   ```

   ```yaml
   # gitops/apps/orbit-portal/env/dev.yaml
   env:
     GITHUB_APP_CLIENT_ID: "<the Client ID from the app's settings page>"
   ```

   The Client ID is not a secret. `secrets.keys` is shared by every
   environment, so each environment of the portal needs its own encrypted
   file ([Secrets](secrets.md#application-secrets)).

After the merge, `http://orbit-portal.dev.localhost/api/self-service` answers
`{"status":"ready"}`.

### Encrypting the key

Run from the repository root, with `pem` set to the downloaded file. It needs
`openssl` and `sops`, and no private age key.

```sh
pem=~/Downloads/<app-name>.<date>.private-key.pem
app=orbit-portal env=dev
file="gitops/apps/$app/secrets/$env.enc.yaml"
openssl pkey -in "$pem" -noout && encrypted=$({
  cat <<EOF
apiVersion: isindir.github.com/v1alpha3
kind: SopsSecret
metadata:
  name: $app-secrets
spec:
  secretTemplates:
    - name: $app-secrets
      stringData:
        GITHUB_APP_PRIVATE_KEY: |
EOF
  sed 's/^/          /' "$pem"
} | sops encrypt --filename-override "$file") &&
  mkdir -p "${file%/*}" && printf '%s\n' "$encrypted" >"$file" &&
  echo "encrypted: $file" || echo "failed: $file not written" >&2
```

- `openssl` first checks that the file is a private key, and prints nothing
  about it.
- The key goes from the `.pem` to `sops` through a pipe. Only ciphertext is
  written in the repository, and nothing at all if a step fails: an existing
  file is then left as it was.
- `sed` indents every line of the key, so that it stays one multi-line value.

Then check the file, without a key, and delete the download:

```sh
infrastructure/scripts/validate-secrets.sh
rm "$pem"
```

GitHub keeps only the public half of the key. If the `.pem` is lost, generate
a new one.

## How the portal uses it

- The backend signs a JWT, valid for less than 10 minutes, with the key. It
  uses the JWT to find the app's installation on the repository and to
  request an installation token.
- It requests the token for the one repository and for contents and pull
  requests write only, even if the app were granted more. GitHub ends the
  token after an hour; the portal keeps it in memory and replaces it 5
  minutes before that.
- With the token, it only creates `portal/create-app/<name>` and
  `portal/promote/<name>` branches and opens pull requests from them
  ([Creating an application](../../apps/orbit-portal/README.md#creating-an-application),
  [Promoting to prod](../../apps/orbit-portal/README.md#promoting-to-prod)).
- The key, the JWT and the token are never logged, returned by the API or
  sent to the browser.
- Without the three variables, the portal is read-only. With only some of
  them, or a key it cannot parse, it does not start, and its log names the
  variable. During a rollout the previous pod keeps serving.

## Checking it

```sh
curl -s http://orbit-portal.dev.localhost/api/self-service
```

| `status` | Meaning |
|---|---|
| `not configured` | None of the three variables is set: the portal is read-only |
| `ready` | The portal has a valid token |
| `unavailable` | It is configured, but could not get a token. The log says why |

The reason is in the `self-service unavailable` log line:

```sh
kubectl --context k3d-orbit -n orbit-portal-dev logs deploy/orbit-portal -c app | grep self-service
```

| Error | Likely cause |
|---|---|
| `find the GitHub App installation: HTTP 401` | The Client ID and the key are not from the same app, the key was deleted on GitHub, or the machine's clock is wrong |
| `find the GitHub App installation: HTTP 404` | The app is not installed on the repository, or `GITHUB_REPOSITORY` is wrong |
| `find the GitHub App installation: HTTP 301` | The repository was renamed: update `GITHUB_REPOSITORY` |
| `create a GitHub installation token: HTTP 403` | The installation is suspended |
| `create a GitHub installation token: HTTP 422` | The app lacks one of the two permissions, or a changed permission was not accepted on the installation |
| A timeout or a connection error | GitHub cannot be reached. The catalogue keeps working |

After a failure the portal waits 30 seconds before it asks GitHub again.

## Rotating the private key

1. In the app's settings, Private keys → Generate a private key. Both keys
   work until the old one is deleted.
2. Run the block in [Encrypting the key](#encrypting-the-key) with the new
   `.pem`. It replaces the encrypted file.
3. In the same pull request, bump `secrets.revision` in
   `gitops/apps/orbit-portal/env/dev.yaml` (absent means 1), so that the pod
   restarts and reads the new key.
4. After the merge, check that the new pod runs and that
   `/api/self-service` says `ready`.
5. Delete the old key in the app's settings (each key shows its SHA-256
   fingerprint and creation date), and the downloaded `.pem`.

Rotate after any suspected exposure of the key or of the platform's age key,
which decrypts it. The old ciphertext stays in Git history: deleting the old
key on GitHub is what makes it worthless. The Client ID does not change.

## Suspending or removing it

- **Stop it at once**: account Settings → Applications → Installed GitHub
  Apps → the portal's app → Configure → **Suspend** (reversible) or
  **Uninstall**. GitHub then refuses the app's existing tokens too. The
  portal keeps saying `ready` until it next requests a token, up to 55
  minutes later; restarting its pod shows `unavailable` at once. The
  catalogue and CI's app are not affected.
- **Remove it for good**: remove the three settings and the encrypted file in
  one pull request, which makes the portal read-only, then delete the app
  (app settings → Advanced → Delete GitHub App).
