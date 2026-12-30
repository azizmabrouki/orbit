# Demo: what the cluster refuses

This walkthrough shows the security of the platform on a running cluster: an image from
elsewhere is refused, an Orbit image without a signature is refused, and both stay so when
Kyverno, which checks the signatures, is stopped. It takes about two minutes. The outputs
were recorded on 2026-12-30; times and ages will differ on your machine.

You need the cluster of the [12-minute walkthrough](demo.md), steps 1 and 2, `jq`, and an
Internet connection: Kyverno asks the registry and Sigstore about each signature.
Everything that the walkthrough creates is in a namespace of its own, `security-demo`. Only
step 4 reaches further: it stops Kyverno for the whole cluster.

Run every command from the root of a clone of this repository, in one `bash` or `zsh`
session: step 2 defines a function that later steps use.

## 1. An image from elsewhere

```sh
kubectl --context k3d-orbit create namespace security-demo
kubectl --context k3d-orbit -n security-demo create deployment web --image=nginx:1.29
```

```text
namespace/security-demo created
error: failed to create deployment: deployments.apps "web" is forbidden: ValidatingAdmissionPolicy 'vpol-orbit-image-registry-enforce' with binding 'vpol-orbit-image-registry-enforce-binding' denied request: Images must come from ghcr.io/azizmabrouki/. Containers: nginx (nginx:1.29). Publish the image there and use that one. See docs/operations/policies.md.
```

The API server refuses the Deployment itself, so there is nothing to clean up. The message
names the first rule that it breaks; this one breaks others too, for example it sets no
memory limit. [The rules](operations/policies.md#the-rules) lists all of them.

## 2. An Orbit image without a signature

Orbit's image workflow signs every image that it publishes from `main`. `30aad4c` is from
before that, and `65f57a8` is signed. The function writes a pod that follows every other
rule:

```sh
pod() {
  jq --arg name "$1" --arg image "$2" '.containers[0].image = $image
    | {apiVersion: "v1", kind: "Pod", metadata: {name: $name}, spec: .}' \
    gitops/platform/kyverno/examples/pod.json
}
pod unsigned ghcr.io/azizmabrouki/orbit-demo:30aad4c |
  kubectl --context k3d-orbit -n security-demo create -f -
pod signed ghcr.io/azizmabrouki/orbit-demo:65f57a8 |
  kubectl --context k3d-orbit -n security-demo create -f -
```

```text
Error from server: error when creating "STDIN": admission webhook "ivpol.validate.kyverno.svc-fail-finegrained-orbit-image-signature" denied the request: Policy orbit-image-signature failed: Images from ghcr.io/azizmabrouki/ must be signed by Orbit's image workflow on main. Use the tag of an image that CI published from main. See docs/operations/policies.md.; verification details: image "ghcr.io/azizmabrouki/orbit-demo:30aad4c@sha256:6b254272403c915a46a648512dba3ecd34d472a104a1b46c462b42b71475fbd9", attestor "orbit": failed to verify cosign signatures: no signatures found
pod/signed created
```

The refusal takes a few seconds, because Kyverno looks for a signature in the registry.

## 3. What runs is what was checked

```sh
kubectl --context k3d-orbit -n security-demo get pods \
  -o custom-columns='POD:.metadata.name,IMAGE:.spec.containers[*].image'
```

```text
POD      IMAGE
signed   ghcr.io/azizmabrouki/orbit-demo:65f57a8@sha256:37465e837d1c5c5309eeead2d255731766c4a44dacd90a38af3f98e829ac314a
```

The pod was created with a tag. Kyverno added the digest of the image whose signature it
checked, so the pod runs exactly that image, also if somebody moves the tag later.

## 4. The same with Kyverno stopped

**This step affects every namespace, prod included.** Until Kyverno is back, after about half
a minute, no new pod of an application starts. Pods that run already are not affected. One
gap is open during that time:
[While Kyverno is stopped](operations/policies.md#while-kyverno-is-stopped).

Scale Kyverno's admission controller to 0 and try the three again:

```sh
kubectl --context k3d-orbit -n kyverno scale deployment kyverno-admission-controller --replicas=0
sleep 5
kubectl --context k3d-orbit -n security-demo create deployment web --image=nginx:1.29
pod unsigned ghcr.io/azizmabrouki/orbit-demo:30aad4c |
  kubectl --context k3d-orbit -n security-demo create -f -
pod signed-2 ghcr.io/azizmabrouki/orbit-demo:65f57a8 |
  kubectl --context k3d-orbit -n security-demo create -f -
kubectl --context k3d-orbit -n kyverno get deployment kyverno-admission-controller
```

```text
deployment.apps/kyverno-admission-controller scaled
error: failed to create deployment: deployments.apps "web" is forbidden: ValidatingAdmissionPolicy 'vpol-orbit-image-registry-enforce' with binding 'vpol-orbit-image-registry-enforce-binding' denied request: Images must come from ghcr.io/azizmabrouki/. Containers: nginx (nginx:1.29). Publish the image there and use that one. See docs/operations/policies.md.
The pods "unsigned" is invalid: : ValidatingAdmissionPolicy 'vpol-orbit-image-digest' with binding 'vpol-orbit-image-digest-binding' denied request: Kyverno has not checked the signature of these images, or it would have added their digest. Containers: app (ghcr.io/azizmabrouki/orbit-demo:30aad4c). Is Kyverno running? See docs/operations/policies.md.
The pods "signed-2" is invalid: : ValidatingAdmissionPolicy 'vpol-orbit-image-digest' with binding 'vpol-orbit-image-digest-binding' denied request: Kyverno has not checked the signature of these images, or it would have added their digest. Containers: app (ghcr.io/azizmabrouki/orbit-demo:65f57a8). Is Kyverno running? See docs/operations/policies.md.
NAME                           READY   UP-TO-DATE   AVAILABLE   AGE
kyverno-admission-controller   0/1     1            0           16m
```

- **The basic rules hold without Kyverno.** The API server applies them by itself.
- **No new pod of an application starts, not even a signed one**, because nobody can check
  its signature. That is a decision
  ([ADR-0023](architecture/decisions/0023-policy-scope-and-failure-behaviour.md)): the
  pods that run already keep running, and the platform's own pods can still start.
- The last line shows one replica again: Argo CD has put the number from Git back.

If the last command still shows `0/0` a minute later, Argo CD has not done so. Start Kyverno
yourself:

```sh
kubectl --context k3d-orbit -n kyverno scale deployment kyverno-admission-controller --replicas=1
```

## 5. It comes back by itself

```sh
kubectl --context k3d-orbit -n kyverno rollout status deployment kyverno-admission-controller
sleep 15
pod signed-2 ghcr.io/azizmabrouki/orbit-demo:65f57a8 |
  kubectl --context k3d-orbit -n security-demo create -f -
```

```text
Waiting for deployment "kyverno-admission-controller" rollout to finish: 0 of 1 updated replicas are available...
deployment "kyverno-admission-controller" successfully rolled out
pod/signed-2 created
```

In an application nobody has to repeat anything: its Deployment tries again until the pod
is accepted.

## 6. Clean up

```sh
kubectl --context k3d-orbit delete namespace security-demo
```

```text
namespace "security-demo" deleted
```

More: [Policies](operations/policies.md) explains each rule and what to do about a refusal,
[Network rules](operations/network.md) who may connect to whom, and
[CI](deployment/ci.md) how an image is signed.
