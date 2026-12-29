# Secrets

Orbit keeps secrets in Git encrypted with [SOPS](https://github.com/getsops/sops)
and [age](https://github.com/FiloSottile/age), and decrypts them only inside
the cluster
([ADR-0006](../architecture/decisions/0006-secrets-with-sops-and-age.md),
[ADR-0018](../architecture/decisions/0018-sops-secrets-operator.md)).
Argo CD only ever handles ciphertext:

```text
.sops.yaml (public age recipient)
  → developer: sops encrypt → gitops/.../<name>.enc.yaml (SopsSecret, ciphertext)
  → Argo CD applies the SopsSecret (ciphertext only)
  → sops-secrets-operator decrypts it with the age key
       (Secret sops-age-key, created by bootstrap.sh from the host key file)
  → Secret(s) in the SopsSecret's namespace, owned by it
```

Applications use the same mechanism through the Golden Path contract: see
[Application secrets](#application-secrets)
([ADR-0019](../architecture/decisions/0019-application-secrets.md)).

## Pieces

| Piece | Where | Role |
|---|---|---|
| `.sops.yaml` | repository root | One creation rule for every `*.enc.yaml` file: encrypt the `secretTemplates` list (`encrypted_suffix: Templates`) to the platform's age recipient (public key). |
| age key | host file, `${SOPS_AGE_KEY_FILE}` or `~/.config/sops/age/keys.txt` | The private key. Never in Git. Only `bootstrap.sh` and `sops` on your machine read it. |
| Secret `sops-age-key` | namespace `sops-secrets-operator` | The private key in the cluster, key `keys.txt`. Created by `bootstrap.sh`; the one cluster object that does not come from Git. Mounted only by the operator, at `/etc/sops-age`. |
| sops-secrets-operator | `gitops/platform/sops-secrets-operator/` | Chart 0.30.2 (operator 0.22.5), one cluster-wide replica in namespace `sops-secrets-operator`. Decrypts `SopsSecret` resources in every namespace and creates their Secrets. |
| `SopsSecret` | `*.enc.yaml` files under `gitops/` | `isindir.github.com/v1alpha3`. `metadata` is readable; everything under `spec.secretTemplates` is ciphertext. |
| Platform check secret | `gitops/platform/sops-secrets-operator/manifests/orbit-sops-check.enc.yaml` | A SopsSecret with a fixed, **non-secret** value. Proves on every bootstrap that the cluster's key decrypts what Git holds. |
| Argo CD health check | `gitops/platform/argocd/values.yaml` (`configs.cm`) | Maps the operator's `status.message` to Argo CD health, so a SopsSecret that cannot be decrypted makes its Application `Degraded`. |
| `validate-secrets.sh` | `infrastructure/scripts/` | CI check that nothing unencrypted is committed. See [CI](ci.md#secrets-validation). |

## The age key

Orbit uses **one** age key for the platform. `age-keygen` 1.4.0 creates a
hybrid post-quantum key by default (identity `AGE-SECRET-KEY-PQ-1...`,
recipient `age1pq1...`); Orbit uses that kind. sops supports it from 3.12.0
and the operator is built with sops 3.13.3. See
[Local setup](local-setup.md#age-and-sops) to install `age` and `sops`.

### Creating it (once)

```sh
mkdir -p ~/.config/sops/age
age-keygen -o ~/.config/sops/age/keys.txt
chmod 600 ~/.config/sops/age/keys.txt
age-keygen -y ~/.config/sops/age/keys.txt   # prints the public key, age1pq1...
```

Put the **public** key in `.sops.yaml` (`age:`). It is safe to commit.

### Backing it up

Back the key file up **off this machine** straight away, for example in a
password manager. There is no recovery: losing the key means creating a new
one and re-encrypting every secret from its plaintext source.

Never `cat`, paste, copy into the repository, commit, log or share the key
file. `.gitignore` ignores `keys.txt` and `*.agekey` in case a copy lands in
the repository by mistake. Only public keys (`age1...`) may appear in
issues, pull requests, logs or chat.

### Using another key file

`bootstrap.sh` and `sops` both read `SOPS_AGE_KEY_FILE` if it is set, and
`${XDG_CONFIG_HOME:-$HOME/.config}/sops/age/keys.txt` otherwise.

## Working with a SopsSecret

### Encrypting a new one

Write the SopsSecret in plaintext **outside** the repository, or directly
at its final `*.enc.yaml` path and encrypt it before anything else (never
stage it unencrypted):

```yaml
apiVersion: isindir.github.com/v1alpha3
kind: SopsSecret
metadata:
  name: my-secret
  namespace: my-namespace
spec:
  secretTemplates:
    - name: my-secret            # the Secret the operator creates
      stringData:
        password: "..."
```

```sh
sops encrypt -i gitops/<path>/my-secret.enc.yaml
```

`sops` finds the rule in `.sops.yaml` from the file name (`*.enc.yaml`) and
needs only the public key, so anyone can encrypt. Comments above
`apiVersion` stay readable; comments inside `secretTemplates` are encrypted.

Rules:

- The file name ends in `.enc.yaml`, otherwise `.sops.yaml` does not apply
  and CI rejects the file.
- Only `SopsSecret` resources are committed: never a `kind: Secret`.
- Decide `metadata` (name, namespace) before encrypting. sops records a
  MAC over the whole file, so editing any part of it by hand afterwards
  makes `sops decrypt` fail locally (the operator ignores the MAC, because
  Kubernetes always changes the stored resource).
- Do not change the rule to `encrypted_regex`: Kubernetes adds plain fields
  (`metadata.uid`, `status`) to the stored resource, which breaks
  decryption with a regex rule.

### Editing

```sh
sops edit gitops/<path>/my-secret.enc.yaml
```

Opens the decrypted file in `$EDITOR` and re-encrypts it on save. It needs
the private key, so only the key holder can edit. Never edit the
ciphertext by hand.

### Checking

Without a key (what CI runs):

```sh
infrastructure/scripts/validate-secrets.sh
```

With the key, to see the plaintext in your terminal only:

```sh
sops decrypt gitops/<path>/my-secret.enc.yaml
```

In the cluster:

```sh
kubectl --context k3d-orbit -n <namespace> get sopssecret <name> \
  -o jsonpath='{.status.message}{"\n"}'     # Healthy
kubectl --context k3d-orbit -n <namespace> get secret <secret name>
```

Grafana's password is such a secret:
[how to read and replace it](../operations/observability.md#open-grafana).

The platform check secret, whose value is public:

```sh
kubectl --context k3d-orbit -n sops-secrets-operator get sopssecret orbit-sops-check \
  -o jsonpath='{.status.message}{"\n"}'
kubectl --context k3d-orbit -n sops-secrets-operator get secret orbit-sops-check \
  -o jsonpath='{.data.check}' | base64 -d; echo
# orbit-sops-check: decrypted in the cluster
```

## Application secrets

An application on the Golden Path receives secrets as environment variables
([ADR-0019](../architecture/decisions/0019-application-secrets.md)):

```text
gitops/apps/<app>/orbit.yaml            secrets.keys: [DEMO_TOKEN]   (names only)
gitops/apps/<app>/secrets/<env>.enc.yaml  SopsSecret <app>-secrets  (values, encrypted)
  → Application <app>-<env> applies both: the chart, and the SopsSecret
       (second source) into namespace <app>-<env>
  → sops-secrets-operator creates the Secret <app>-secrets there
  → the Deployment reads each declared key from it (valueFrom.secretKeyRef)
```

One file per environment, `gitops/apps/<app>/secrets/<env>.enc.yaml`,
holds every secret of the application in that environment. Only that file
is applied to that environment; an environment without secrets has no
file.

### Adding a secret

1. Declare its name in `gitops/apps/<app>/orbit.yaml`, in
   `UPPER_SNAKE_CASE`, not also an `env` key:

   ```yaml
   secrets:
     keys: [DEMO_TOKEN]
   ```

2. For **every** environment file `env/<env>.yaml`, create
   `secrets/<env>.enc.yaml` with this block, run from the repository root.
   Set `app`, `env` and the key line; leave the rest as it is. It fills in
   both names from `app`, so `<app>-secrets` is never typed by hand (CI
   cannot check the template's name, see below), puts a random value in
   without showing it, and encrypts the file in the same step. If
   encryption fails, it deletes the plaintext file.

   ```sh
   app=orbit-demo env=dev
   file="gitops/apps/$app/secrets/$env.enc.yaml"
   mkdir -p "${file%/*}"
   (umask 077 && cat >"$file" <<EOF
   apiVersion: isindir.github.com/v1alpha3
   kind: SopsSecret
   metadata:
     name: $app-secrets
   spec:
     secretTemplates:
       - name: $app-secrets
         stringData:
           DEMO_TOKEN: "$(openssl rand -hex 16)"
   EOF
   ) && sops encrypt -i "$file" || { rm -f "$file"; echo "encryption failed: $file removed" >&2; }
   ```

   No `metadata.namespace`: the Application's destination sets it. For a
   value you were given rather than a random one, read it first with
   `read -rs value` (it is not echoed) and write `"$value"` in the key
   line. To add a key to an existing file, use `sops edit` (needs the
   private key).

3. Open one pull request with both changes. CI fails if a declared key is
   missing from any environment's file.

After the merge, Argo CD applies the SopsSecret and rolls the Deployment
with the new variable. Until the operator has created the Secret, the new
pod waits in `CreateContainerConfigError` and the old pod keeps serving
(`maxUnavailable: 0`).

### Rotating a value

In one pull request:

1. `sops edit gitops/apps/<app>/secrets/<env>.enc.yaml` and change the
   value.
2. Bump `secrets.revision` in `gitops/apps/<app>/env/<env>.yaml` (absent
   means 1):

   ```yaml
   secrets:
     revision: 2
   ```

The chart writes the revision as the pod annotation
`orbit.dev/secrets-revision`, so the Deployment rolls out and the new pods
read the new value. Without the bump, running pods keep the old value
until their next rollout (for example the next image tag): environment
variables are read only at container start.

### Removing a secret

Remove the name from `secrets.keys`, and the key from each environment's
file (`sops edit`), in one pull request. Removing an environment's
`env/<env>.yaml` means removing its `secrets/<env>.enc.yaml` too.

### What CI checks

`validate-secrets.sh` (job `secrets`), for each
`gitops/apps/<app>/secrets/<env>.enc.yaml`, without a key:

- encrypted for the platform recipient in `.sops.yaml`, every value and
  comment under `secretTemplates` is ciphertext, and no plaintext trailing
  comment follows a key or a value there;
- `kind: SopsSecret`, `metadata.name: <app>-secrets`, no
  `metadata.namespace`, exactly one `secretTemplates` item;
- `env/<env>.yaml` exists for that `<env>`, and `secrets/` holds nothing
  but `*.enc.yaml` files (a plaintext copy left there fails).

`validate-apps.sh` (job `chart`): for each environment, every key the
rendered Deployment reads from `<app>-secrets` is a key under `stringData`
or `data` in `secrets/<env>.enc.yaml`. SOPS leaves key names readable and
encrypts only values, so this needs no key either.

The chart's schema rejects a bad name, a duplicate, a reserved name, a
value written under `secrets` and a revision below 1; the chart rejects a
name that is also an `env` key.

**What CI cannot check: the template's name.** The `name` of the
`secretTemplates` item, which names the Secret the operator creates, is
encrypted like everything under `secretTemplates`, so CI cannot read it.
If it is not `<app>-secrets`, CI passes and the mistake shows at deploy:
the operator creates a Secret under the wrong name, the new pod stays in
`CreateContainerConfigError` (`secret "<app>-secrets" not found`), and
the old pods keep serving, because a rollout never removes a pod before
its replacement is ready (`maxUnavailable: 0`). The Application shows the
Deployment `Progressing`, then `Degraded` once the Deployment's progress
deadline (Kubernetes' default, 10 minutes) has passed. The command block
above writes the name from `app`, so it cannot be mistyped.

### Checking it in the cluster

Key names only; never print the values:

```sh
kubectl --context k3d-orbit -n <app>-<env> get sopssecret <app>-secrets \
  -o jsonpath='{.status.message}{"\n"}'     # Healthy
kubectl --context k3d-orbit -n <app>-<env> get secret <app>-secrets \
  -o go-template='{{range $k, $v := .data}}{{$k}}{{"\n"}}{{end}}'
```

| Symptom | Cause | Fix |
|---|---|---|
| New pod `CreateContainerConfigError`, `secret "<app>-secrets" not found` | The SopsSecret is not decrypted yet, or its template has another name | Wait for the operator (about a minute); check the SopsSecret's `status.message`; check the template name with `sops decrypt` |
| New pod `CreateContainerConfigError`, `couldn't find key ... in Secret` | The key is declared but not in this environment's file | CI catches this; add the key with `sops edit` |
| Application `Degraded` on the SopsSecret, `Decryption error` | The file was not encrypted for the cluster's key | Re-encrypt it (`sops updatekeys`), see Troubleshooting below |
| Rotated value not used | `secrets.revision` was not bumped | Bump it in `env/<env>.yaml` |

## Who can read Secrets, and why

Encryption protects secrets in Git. In the cluster a Secret is readable by every
service account whose role allows it. These are all of them:

| Service account | Reads | Why |
|---|---|---|
| Argo CD's controller (`argocd-application-controller`) | Every namespace | It compares and applies every kind of object. What an Application may create is limited by its [project](bootstrap.md#projects), not by this role. |
| Argo CD's server and ApplicationSet controller | Only `argocd` | The chart gives each a Role there: settings, sessions, and repository and cluster credentials are Secrets. Outside `argocd` the server's own list in `gitops/platform/argocd/values.yaml` applies, and it has no Secrets. |
| sops-secrets-operator | Every namespace | It creates the Secrets, also in application namespaces that do not exist yet. |
| Traefik | Every namespace | Not used: Orbit has no TLS certificates. But Traefik's Gateway provider waits for its list of Secrets before it routes anything; without the right, every route answers 404 while the pod stays Ready. The chart has no setting for it either. |
| Prometheus Operator | Every namespace | It writes Prometheus' configuration as a Secret and reads the credentials that monitors name. The chart has no setting to limit this. |
| Kyverno's admission and reports controllers | Only `kyverno` | The certificate of its webhook is a Secret there, which the admission controller creates and renews. |
| K3s' own controllers in `kube-system` | Every namespace, or only `kube-system` | Part of Kubernetes, for example the clean-up of a deleted namespace. |

While Argo CD syncs itself, a short Job of its chart
(`argocd-redis-secret-init`) can read and create Secrets in `argocd` too.

Applications are not in the table. Their pods get no service account token, and
receive only the keys they declare, as environment variables. The portal has a
token, but its role reads Applications only.

To check an account, ask for the right and never for the Secret:

```sh
kubectl --context k3d-orbit auth can-i get secrets --all-namespaces \
  --as=system:serviceaccount:argocd:argocd-server     # no
```

## What bootstrap does with the key

See also [Bootstrap](bootstrap.md).

1. **Before creating the cluster**, it reads the recipient from
   `.sops.yaml`, checks that the key file exists and is readable, and that
   `age-keygen -y` of it gives that recipient. Otherwise it stops: a
   missing file names the path, a mismatch prints both **public** keys. It
   never creates a key.
2. **After the cluster exists, before Argo CD and the root Application**, it
   applies namespace `sops-secrets-operator` and Secret `sops-age-key` (key
   `keys.txt`) from the file, with server-side apply. The key goes from the
   file to the API server through a pipe (`kubectl create secret
   --from-file ... --dry-run=client -o yaml | kubectl apply --server-side`):
   never in an argument, a temporary file, the output or a
   `last-applied-configuration` annotation. Re-running with the same key
   changes nothing (same `resourceVersion`).
3. Argo CD then installs the operator, which mounts the Secret, and
   applies `orbit-sops-check.enc.yaml`. bootstrap's wait for every
   Application to be `Synced` and `Healthy` includes
   `sops-secrets-operator`, which is `Healthy` only once the check secret
   is decrypted. So a key that cannot decrypt Git's secrets fails the
   bootstrap.

## How Argo CD reports a SopsSecret

| Operator `status.message` | Argo CD health |
|---|---|
| none yet | `Progressing` |
| `Healthy` | `Healthy` |
| `Reconciliation is suspended` (`spec.suspend: true`) | `Suspended` |
| anything else, for example `Decryption error` | `Degraded`, with the message |

The operator retries a failed SopsSecret every minute (`requeueAfter: 1`
in Orbit's values; the chart's default is 5), and at once when the
SopsSecret changes.

## Rotating the key (outline)

Rotation is manual. `.sops.yaml` holds two recipients only during it.

1. Create the new key in a new file and back it up (above).
2. Add its public key to `.sops.yaml`: `age: <old>,<new>`.
3. Re-encrypt the data key of every secret for both recipients, with the
   old key: `sops updatekeys -y <file>` for each `*.enc.yaml` file. Merge.
4. Re-bootstrap with the new key file:
   `SOPS_AGE_KEY_FILE=<new file> infrastructure/scripts/bootstrap.sh`. It
   replaces `sops-age-key`; the operator reads the new key on its next
   decryption (a SopsSecret change, or the 1-minute retry).
5. Remove the old recipient from `.sops.yaml`, run `sops updatekeys -y`
   again with the new key, and merge. Move the new file to the default path
   (or keep using `SOPS_AGE_KEY_FILE`), and retire the old key.

## Troubleshooting

| Symptom | Cause | Fix |
|---|---|---|
| bootstrap: `The age key file ... does not exist or is not readable` | No key at that path | Restore the key from its backup to the path, or set `SOPS_AGE_KEY_FILE`. Never generate a new key to get past this: it cannot decrypt Git's secrets. |
| bootstrap: `... does not match the recipient in .sops.yaml`, with two public keys | The key file is another key than the one secrets are encrypted to | Use the matching key file (compare the printed public keys). |
| bootstrap: `... holds no valid age identity` | The file is not an age key file (corrupted, wrong file) | Restore it from its backup. |
| SopsSecret `Decryption error`, Application `sops-secrets-operator` (or the one holding it) `Degraded`, bootstrap times out on it | The Secret `sops-age-key` in the cluster is not the key the file was encrypted to, or the file was encrypted to another recipient | Re-run `bootstrap.sh` with the right key: it restores `sops-age-key`; the SopsSecret becomes `Healthy` on the operator's next retry (up to 1 minute, plus up to about a minute for the mounted Secret to update). If the file is at fault, re-encrypt it (`sops updatekeys`). |
| Operator pod stuck in `ContainerCreating` | The Secret `sops-age-key` does not exist (the pod waits for its volume) | Run `bootstrap.sh`, which creates it. |
| CI `secrets` job fails | `validate-secrets.sh` found a plaintext value, an unencrypted file, a different recipient, a `kind: Secret` or a misnamed SopsSecret | Read the message (file, line and key; never the value), fix the file with `sops`, push again. |
