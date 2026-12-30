# Local setup

Orbit runs on a disposable, single-node [K3s](https://k3s.io) cluster created
with [k3d](https://k3d.io) (see
[ADR-0001](../architecture/decisions/0001-local-first-zero-cost-runtime.md)).
This page covers the host tools, and how to create and delete the cluster.

## Host requirements

- **Memory:** 16 GB of RAM minimum, with at least 6 GiB available to
  containers. With Docker Desktop, set the VM's memory to at least 6 GiB;
  Docker Engine on Linux uses host memory directly. See
  [ADR-0013](../architecture/decisions/0013-16-gb-host-baseline-and-resource-budget.md)
  for the reference host and the platform's memory budget.

## Prerequisites

| Tool | Minimum | Tested with | Purpose |
|---|---|---|---|
| Docker Engine | daemon reachable | 29.10.1 | Runs the k3d node containers |
| k3d | 5.9.0 | v5.9.0 | Creates the K3s cluster in Docker |
| kubectl | 1.35 | 1.35.11 | Talks to the cluster (within one minor version of K3s 1.36) |
| Go | 1.27 | 1.27.1 | Builds Orbit's Go services |
| Node.js | 26 | 26.15.1 | Builds the [developer portal](../../apps/orbit-portal/README.md)'s frontend; only needed for that, so `check-prereqs.sh` does not check it |
| Helm | 4.0 | 4.3.2 | Renders and lints the Golden Path chart |
| helm-unittest (Helm plugin `unittest`) | 1.2.0 | 1.2.0 | Runs the chart's unit tests |
| age (`age`, `age-keygen`) | 1.4.0 | v1.4.0 | Holds the platform's age key; `bootstrap.sh` checks it against `.sops.yaml` ([Secrets](secrets.md)) |
| Kyverno CLI (`kyverno`) | 1.20.0 | 1.20.0 | Checks the applications against the [policies](../operations/policies.md); only needed for `validate-policies.sh`, so `check-prereqs.sh` does not check it |
| jq | not determined | 1.8.1 | Reads JSON in `validate-policies.sh`, `validate-platform.sh` and `validate-dashboards.sh`, in the [security demo](../demo-security.md) and in some commands of [Policies](../operations/policies.md) and [Reliability](../operations/reliability.md); `check-prereqs.sh` does not check it |
| GitHub CLI (`gh`) | not determined | 2.108.0 | Downloads an SBOM in [CI](ci.md) and reverts a pull request in [Reliability](../operations/reliability.md); only needed for that, so `check-prereqs.sh` does not check it |
| Python (`python3`) | not determined | 3.14.4 | Sends the load in [Reliability](../operations/reliability.md); only needed for that, so `check-prereqs.sh` does not check it |
| sops | 3.12.0 | 3.13.3 | Encrypts and edits secrets in Git ([Secrets](secrets.md)) |

The K3s version is pinned in the cluster config: `rancher/k3s:v1.36.5-k3s1`
(K3s `v1.36.5+k3s1`, stable channel). k3d pulls it on first create.

Orbit is developed on Ubuntu with Docker Engine
([ADR-0012](../architecture/decisions/0012-native-linux-development-environment.md)).
Your user must be in the `docker` group so the scripts can run without `sudo`.

The repository checks the tools; it never installs them. To check them:

```sh
infrastructure/scripts/check-prereqs.sh
```

It prints each tool's version with `[ok]` or `[FAIL]` and exits non-zero,
naming every missing or too-old tool. To check only some tools, name them:

```sh
infrastructure/scripts/check-prereqs.sh docker k3d kubectl
```

The names are `docker`, `k3d`, `kubectl`, `go`, `helm`, `helm-unittest`,
`age` and `sops`.
`cluster-create.sh` checks only the three tools it uses, so creating a
cluster does not require Go or Helm.

## Installing k3d, Go and Helm on Ubuntu

Install pinned versions from the official releases, not from apt or snap.
The steps below install system-wide into `/usr/local`. To install without
`sudo`, use `~/.local/bin` and `~/.local/go` instead (and make sure
`~/.local/bin` is on your `PATH`).

### k3d v5.9.0

From the GitHub release, verified against the published checksums:

```sh
cd "$(mktemp -d)"
curl -fsSLO https://github.com/k3d-io/k3d/releases/download/v5.9.0/k3d-linux-amd64
curl -fsSLO https://github.com/k3d-io/k3d/releases/download/v5.9.0/checksums.txt
# Paths in checksums.txt start with "_dist/".
grep '_dist/k3d-linux-amd64$' checksums.txt | sed 's|_dist/||' | sha256sum -c -
sudo install -m 0755 k3d-linux-amd64 /usr/local/bin/k3d
k3d version
```

### Go 1.27.1

From the go.dev tarball, verified against the SHA256 published on
<https://go.dev/dl/>:

```sh
cd "$(mktemp -d)"
curl -fsSLO https://go.dev/dl/go1.27.1.linux-amd64.tar.gz
echo '63d339f0da5ab53635a56f2490a7984dfe12dfcff22ad749f63edaf590168445  go1.27.1.linux-amd64.tar.gz' | sha256sum -c -
sudo rm -rf /usr/local/go
sudo tar -C /usr/local -xzf go1.27.1.linux-amd64.tar.gz
# Add to your shell profile:
export PATH="$PATH:/usr/local/go/bin"
go version
```

### Helm 4

Install Helm 4 by any of the methods in the
[Helm installation guide](https://helm.sh/docs/intro/install/). Orbit was
tested with Helm 4.3.2 from the snap (`sudo snap install helm --classic`).

The Golden Path chart itself uses only Helm 3-compatible features, because
Argo CD renders it with its own bundled Helm.

### helm-unittest 1.2.0

Install the plugin from its release tarball, pinned to 1.2.0 (the first
release with full Helm 4 support). Helm 4 verifies the tarball's GPG
signature (`.prov` file) before installing. The steps below put the
project's public key in a temporary keyring, so your own GnuPG keyring is
not changed:

```sh
cd "$(mktemp -d)"
curl -fsSLO https://raw.githubusercontent.com/helm-unittest/helm-unittest/v1.2.0/public-key.asc
export GNUPGHOME="$PWD/gnupg"
mkdir -m 700 "$GNUPGHOME"
gpg --import public-key.asc
# Expect: 8530 08CD 0B0A 5A2D A04F  F8A5 616A D47F 65B5 4AC7
gpg --fingerprint
gpg --export > helm-unittest.gpg
unset GNUPGHOME
helm plugin install \
  https://github.com/helm-unittest/helm-unittest/releases/download/v1.2.0/unittest-1.2.0.tgz \
  --keyring "$PWD/helm-unittest.gpg"
helm plugin list
```

The install prints `Plugin Hash Verified`, and `helm plugin list` shows
`unittest 1.2.0` with provenance `signed`. Installing from the Git
repository instead requires `--verify=false` under Helm 4, which skips the
signature check.

### age and sops

age 1.4.0 is the first release whose `age-keygen` creates hybrid
post-quantum keys by default, the kind Orbit's key is; sops supports them
from 3.12.0. Install both from their GitHub releases, verified against a
pinned SHA256.

age v1.4.0 (tarball with `age` and `age-keygen`). The release publishes no
checksum file: the SHA256 below is the digest GitHub shows for the asset.
The release also carries a [Sigsum proof](https://github.com/FiloSottile/age/blob/main/SIGSUM.md)
(`.proof`), which can be checked as well.

```sh
cd "$(mktemp -d)"
curl -fsSLO https://github.com/FiloSottile/age/releases/download/v1.4.0/age-v1.4.0-linux-amd64.tar.gz
echo '63d2f666efd5456eff86c956449ecb322f2b6eb6c5a5af4714ebb318650867cd  age-v1.4.0-linux-amd64.tar.gz' | sha256sum -c -
tar -xzf age-v1.4.0-linux-amd64.tar.gz
sudo install -m 0755 age/age age/age-keygen /usr/local/bin/
age --version
```

sops v3.13.3 (single binary). The SHA256 is the one in the release's
`sops-v3.13.3.checksums.txt`, and the digest GitHub shows for the asset:

```sh
cd "$(mktemp -d)"
curl -fsSLO https://github.com/getsops/sops/releases/download/v3.13.3/sops-v3.13.3.linux.amd64
echo 'e5bec3346a873ae91d871550f3e698c1aad962aff462a080e40f25fde17fef6b  sops-v3.13.3.linux.amd64' | sha256sum -c -
sudo install -m 0755 sops-v3.13.3.linux.amd64 /usr/local/bin/sops
sops --version --disable-version-check
```

Then create and back up the platform's age key, once: see
[Secrets](secrets.md#the-age-key). `bootstrap.sh` needs it.

### Kyverno CLI 1.20.0

Only for `validate-policies.sh`. Use the version that runs on the cluster, which
[`ci.yaml`](../../.github/workflows/ci.yaml) names too. From the GitHub release, verified
against the published checksums:

```sh
cd "$(mktemp -d)"
curl -fsSLO https://github.com/kyverno/kyverno/releases/download/v1.20.0/kyverno-cli_v1.20.0_linux_x86_64.tar.gz
curl -fsSLO https://github.com/kyverno/kyverno/releases/download/v1.20.0/checksums.txt
sha256sum -c --ignore-missing checksums.txt
tar -xzf kyverno-cli_v1.20.0_linux_x86_64.tar.gz kyverno
sudo install -m 0755 kyverno /usr/local/bin/kyverno
kyverno version
```

## Validating application manifests

`validate-apps.sh` checks every application under `gitops/apps/` against
the Golden Path chart, without a cluster. It needs only Helm:

```sh
infrastructure/scripts/validate-apps.sh
```

For each `gitops/apps/<app>/` it requires an `orbit.yaml` and at least one
`env/<env>.yaml`. For each environment it runs `helm lint --strict` and
`helm template` of `helm/orbit-app` with `-f orbit.yaml -f env/<env>.yaml
--set environment=<env>` in namespace `<app>-<env>`, so the chart's
`values.schema.json` checks both files. An environment the schema does not
allow (anything other than `dev` and `prod`) fails.

It prints one `[ok]` or `[FAIL]` line per app and environment, with Helm's
error under each failure, keeps going after a failure, and exits non-zero
listing every failure. Set `ORBIT_APPS_DIR` to validate another apps
directory instead of `gitops/apps/`, for example a temporary copy.

`validate-policies.sh` checks what these manifests render against Orbit's policies, so that
nothing is merged that the cluster would refuse
([Policies](../operations/policies.md#in-ci)). It also needs the Kyverno CLI and `jq`:

```sh
infrastructure/scripts/validate-policies.sh
```

CI runs the same scripts on every pull request; see [CI](ci.md).

## Creating and deleting the cluster

All scripts are POSIX `sh` and work from any directory.

```sh
infrastructure/scripts/cluster-create.sh   # check prerequisites, create, wait until ready
infrastructure/scripts/cluster-delete.sh   # delete the cluster and its containers
```

- `cluster-create.sh` runs the prerequisite check, creates the cluster from
  `infrastructure/k3d/orbit.yaml`, and waits until the node is Ready and every
  `kube-system` deployment has rolled out. If the cluster already exists, it
  says so and exits 0. Set `ORBIT_CREATE_TIMEOUT` (default `180s`) to change
  the wait timeout. If it gives up because an image is still downloading, the
  cluster can be kept: see
  [When the cluster's own images are slow](bootstrap.md#when-the-clusters-own-images-are-slow).
- `cluster-delete.sh` deletes the cluster. If it does not exist, it says so
  and exits 0.

The first create pulls the K3s and k3d images (about 1.5 minutes). Later creates
find these on the host, but every new cluster downloads its three `kube-system`
images again, so the time depends on the connection: 41 s twice, and more than
8 minutes on 2026-12-30, when one image was slow. The kubeconfig context is `k3d-orbit` and
becomes the current context.

`cluster-create.sh` creates the bare cluster and installs nothing into it.
To start the platform, run `infrastructure/scripts/bootstrap.sh` instead: it
calls `cluster-create.sh`, then installs Argo CD and hands the platform to
it ([ADR-0003](../architecture/decisions/0003-gitops-delivery-with-argo-cd.md)).
See [Bootstrap](bootstrap.md).

### After a restart of the laptop

The cluster comes back by itself as soon as Docker runs. On a machine where only
`docker.socket` is enabled and `docker.service` is not, Docker starts with the first
`docker` command, and until then no address answers:

```sh
systemctl is-enabled docker.service docker.socket
docker ps
```

Both containers of the cluster have the restart policy `unless-stopped`, so
`docker ps` is enough to start them.

The applications come last: their pods are new ones, and they are refused until Kyverno can
check their signature
([While Kyverno is stopped](../operations/policies.md#while-kyverno-is-stopped)). Until then
their addresses answer 503. This is what `k3d cluster stop orbit` and
`k3d cluster start orbit` showed on 2026-12-30, without a step by hand:

| After the start | |
|---|---|
| 13 s | The node is `Ready` |
| 25 s | Grafana answers |
| about 35 s | Kyverno is ready |
| 59 s | All applications answer |
| 3 min 18 s | Every Argo CD Application is `Healthy`. `root` was `Degraded` until then |

**After an ordinary shutdown and start of the laptop** the same day, the cluster also came back
without a step by hand. Only `docker.socket` was enabled, so nothing ran until the first
`docker` command, about six minutes after the laptop had started. 76 s after that command all
pods were ready and all 15
Applications `Healthy`. The applications' pods were new ones, with the digest that shows that
their signature had been checked.

**After a hard stop of the node** (`docker kill`), the same day and once, Docker did not start it
again by itself while it was watched for about a minute. **A killed node needs
`docker start k3d-orbit-server-0`**, and probably also after a restart of the laptop, where
`docker ps` is then not enough: Docker does not start a container again that was
[stopped by hand](https://docs.docker.com/engine/containers/start-containers-automatically/).
That case was not tested. After the start, all applications answered within 15 s, because their pods
had not been deleted and did not wait for Kyverno. A few requests failed again about 40 s later. No
loss or damage was found in what was compared
([The node stops without warning](../operations/reliability.md#the-node-stops-without-warning)).

Not tried: a loss of power and a crash of the laptop. In these two the pods are not deleted first
either, but data that is not yet on the disk can be lost.

## What the cluster contains

The whole shape is in [`infrastructure/k3d/orbit.yaml`](../../infrastructure/k3d/orbit.yaml):

| Item | Setting | Why |
|---|---|---|
| Nodes | 1 server, 0 agents | Memory budget; single node is enough locally ([ADR-0001](../architecture/decisions/0001-local-first-zero-cost-runtime.md)) |
| Server node memory | Capped at 6 GiB (`options.runtime.serversMemory: 6g`) | A workload that grows past Orbit's budget is evicted inside the cluster instead of pushing the host into swap ([ADR-0016](../architecture/decisions/0016-node-memory-cap.md)) |
| Kubelet hard eviction | `memory.available<512Mi`, `imagefs.available<5%`, `nodefs.available<5%` | Pods are evicted before the node reaches its memory cap; the disk thresholds are K3s's own, repeated unchanged ([ADR-0016](../architecture/decisions/0016-node-memory-cap.md)) |
| K3s image | `rancher/k3s:v1.36.5-k3s1` | Pinned for reproducibility |
| Host port 80 | Mapped to the k3d load balancer, on `127.0.0.1` only | Traffic enters through the load balancer on host ports ([ADR-0005](../architecture/decisions/0005-gateway-api-with-traefik.md)); only this machine can reach the applications ([ADR-0021](../architecture/decisions/0021-portal-write-access.md)) |
| Kubernetes API | On `127.0.0.1` only, on a free port k3d picks | Only this machine can reach the cluster's API; `kubectl` finds the port in the kubeconfig |
| Bundled Traefik | Disabled | Traefik is installed and configured through GitOps instead ([ADR-0005](../architecture/decisions/0005-gateway-api-with-traefik.md)) |
| ServiceLB | On (K3s default) | Gives `LoadBalancer` services an address behind the k3d load balancer |
| NetworkPolicy controller | On (K3s default) | NetworkPolicies are enforced |
| CoreDNS, local-path storage, metrics-server | On (K3s default) | Cluster DNS, a default `StorageClass`, `kubectl top` |

The cluster is disposable: delete and recreate it at any time.

The 6 GiB memory cap is a ceiling, not a reservation: the cluster uses only
the memory its workloads use ([memory baseline](../operations/memory-baseline.md)). The cap
is the 5 GiB everything-enabled budget of
[ADR-0013](../architecture/decisions/0013-16-gb-host-baseline-and-resource-budget.md)
plus 1 GiB of headroom. The k3d load balancer is not capped. k3d applies the
cap only when it creates the cluster, so changing it means running
`cluster-delete.sh`, then `bootstrap.sh`.

k3d reports the cap to the kubelet in the wrong unit: it writes the limit
in thousands of bytes, and the kubelet reads that as KiB. The node's
memory capacity is therefore `6442450Ki`, about 147 MiB above the real
6 GiB limit. The hard eviction threshold is set to 512Mi so that, despite
the mismatch, the kubelet starts evicting pods about 365 MiB before the
container reaches its limit. The node's allocatable memory is capacity
minus the threshold, `5918162Ki`. Setting `eviction-hard` replaces all of
K3s's thresholds, so the config repeats K3s's disk thresholds unchanged.

Host port 80 must be free when the cluster is created.

Port 80 is published on the host's loopback address, `127.0.0.1`, and on no
other address
([ADR-0021](../architecture/decisions/0021-portal-write-access.md)): another
device on the network cannot open the applications. The Kubernetes API is
published the same way. To check a running cluster:

```sh
docker port k3d-orbit-serverlb
```

Every line ends in an address that starts with `127.0.0.1:`. A cluster
created before these settings also prints `0.0.0.0` addresses. k3d applies
the settings only when it creates the cluster, so such a cluster has to be
recreated: `cluster-delete.sh`, then `bootstrap.sh`.

## Hostnames under `*.localhost`

Applications are reached at `<app>.<env>.localhost`, for example
`http://orbit-demo.dev.localhost`. Browsers resolve every `*.localhost` name
to the loopback address without any DNS setup. A name may resolve to the IPv6
loopback address `::1` as well, where nothing listens; browsers and `curl`
then use `127.0.0.1`. Some non-browser tools do not resolve these names, or
try only the first address; for those, add a hosts entry or pass the address
explicitly, for example:

```sh
echo '127.0.0.1 orbit-demo.dev.localhost' | sudo tee -a /etc/hosts
# or, without changing /etc/hosts:
curl --resolve orbit-demo.dev.localhost:80:127.0.0.1 http://orbit-demo.dev.localhost/
```
