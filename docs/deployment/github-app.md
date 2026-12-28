# GitHub App for CI

CI opens the pull request that deploys a new image to dev as a GitHub App
owned by the maintainer
([ADR-0014](../architecture/decisions/0014-dev-tag-updates-through-auto-merged-pull-requests.md)).
This page covers why, how to set the app up, and how to rotate or revoke
it. The pull request itself is described in
[CI: Dev deployment pull request](ci.md#dev-deployment-pull-request).
The developer portal has an app of its own, with its own key:
[GitHub App for the portal](portal-github-app.md).

## Why an app

`main` is protected: changes arrive only through pull requests whose
`required` check passes. A pull request opened with the workflow's
`GITHUB_TOKEN` starts no workflows, so `required` would never report and the
pull request could never merge. A pull request opened as a GitHub App
starts them like any other.

An app also avoids a personal access token: nothing is tied to the
maintainer's account, the pull requests and commits are attributed to the
app (`<app-name>[bot]`), and each run uses an installation token that
expires after one hour.

## Setting it up

Done once, by the repository owner, in the GitHub web interface.

1. **Create the app**: Settings → Developer settings → GitHub Apps → New
   GitHub App.
   - GitHub App name: any globally unique name, for example
     `orbit-ci-<owner>`.
   - Homepage URL: the repository's URL.
   - Webhook: untick **Active**. The app receives no events.
   - Repository permissions: **Contents: Read and write**, **Pull
     requests: Read and write**. Metadata: Read is added automatically.
     Nothing else: no account permissions, no events. In particular no
     Workflows permission, so the app cannot change `.github/workflows/`.
   - Where can this GitHub App be installed: **Only on this account**.
2. **Generate a private key**: in the app's settings, Private keys →
   Generate a private key. A `.pem` file downloads.
3. **Install the app**: in the app's settings, Install App → your account →
   **Only select repositories** → this repository.
4. **Store the credentials** in the repository: Settings → Secrets and
   variables → Actions.

   | Kind | Name | Value |
   |---|---|---|
   | Variable | `ORBIT_CI_APP_CLIENT_ID` | The app's Client ID, from the app's settings page |
   | Secret | `ORBIT_CI_APP_PRIVATE_KEY` | The full contents of the `.pem` file |

   Then delete the downloaded `.pem`. GitHub keeps only its public half; a
   new key can be generated at any time.
5. **Allow auto-merge**: repository Settings → General → Pull Requests →
   tick **Allow auto-merge**.

## How CI uses it

Only the `dev-tag` job of
[`.github/workflows/image.yaml`](../../.github/workflows/image.yaml) uses
the app, and only on `main`:

- each application's caller workflow passes only
  `ORBIT_CI_APP_PRIVATE_KEY` to the reusable workflow (never
  `secrets: inherit`);
- the job creates an installation token with
  `actions/create-github-app-token`, pinned by commit SHA, limited to this
  repository and to contents and pull requests write;
- the token is passed through the `GH_TOKEN` environment variable to the
  steps that call the GitHub API, never on a command line, and is never
  written to the Git configuration; it is revoked when the job ends;
- the private key is given to the token action and to nothing else.

Pull requests, including those from forks, run `dev-tag` as a dry-run and
never use the app's credentials.

## Rotating the private key

1. In the app's settings, Private keys → Generate a private key.
2. Replace the secret `ORBIT_CI_APP_PRIVATE_KEY` with the new file's
   contents.
3. Delete the old key in the app's settings (each key shows its SHA-256
   fingerprint and creation date), then delete the downloaded file.

Rotate after any suspected exposure, and whenever someone who could read
the key no longer should. The Client ID does not change.

## Revoking it

- **Stop it at once**: account Settings → Applications → Installed GitHub
  Apps → the app → Configure → **Suspend** (reversible) or **Uninstall**.
  Existing installation tokens stop working.
- **Remove it for good**: also delete the secret, the variable and the app
  itself (app settings → Advanced → Delete GitHub App).

## When it is missing

Without the app, or with the variable or secret missing, images are still
built, scanned and published; only the dev deployment stops:

- `dev-tag` fails on `main` with a message naming the missing variable or
  secret, or with a 403 or 404 from GitHub when the app is not installed or
  lacks a permission;
- `env/dev.yaml` keeps its previous tag, so dev does not change.

Fix the setup and re-run the failed `dev-tag` job: the image tag already
exists, so the re-run only opens the pull request. Do not replace the app
with `GITHUB_TOKEN` or a personal access token.
