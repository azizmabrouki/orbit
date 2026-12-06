#!/bin/sh
# Bootstrap Orbit's platform (ADR-0003): create the k3d cluster, give it
# the age key that decrypts Orbit's secrets (ADR-0006, ADR-0018), install
# Argo CD once with Helm, then apply the root Application, which makes Argo
# CD manage the platform from gitops/platform/ (Argo CD included). After
# this, nothing in the cluster is changed by hand.
#
# The age key: the Secret sops-age-key in namespace sops-secrets-operator,
# created from the host's key file, the one Argo CD-managed exception to
# "everything comes from Git" (ADR-0006). The script never creates a key:
# it stops before creating the cluster if the key file is missing or does
# not match the public recipient in .sops.yaml. The key is passed to
# kubectl through a pipe, never in an argument, a temporary file or the
# output.
#
# Idempotent: on a bootstrapped cluster it changes only the root
# Application's Git revision, and the key Secret if the host's key file
# changed. It never upgrades Argo CD; a pull request that edits
# gitops/platform/argocd/application.yaml does.
#
# Usage: bootstrap.sh
#   ORBIT_GIT_REVISION        branch, tag or commit the platform is synced
#                             from (default: main). Use a pushed task branch
#                             to test it on a live cluster, then re-run
#                             without it to return to main.
#   ORBIT_BOOTSTRAP_TIMEOUT   seconds to wait for Argo CD's install, for
#                             the ApplicationSets to have generated their
#                             Applications and for every Application to be
#                             Synced and Healthy (default: 600).
#   SOPS_AGE_KEY_FILE         the age key file (default:
#                             ${XDG_CONFIG_HOME:-$HOME/.config}/sops/age/keys.txt,
#                             the file sops itself decrypts with).
# See docs/deployment/bootstrap.md.
set -eu

CONTEXT=k3d-orbit
NAMESPACE=argocd
RELEASE=argocd
CHART=argo-cd
CHART_REPO=https://argoproj.github.io/argo-helm
KEY_NAMESPACE=sops-secrets-operator
KEY_SECRET=sops-age-key

REVISION=${ORBIT_GIT_REVISION:-main}
TIMEOUT=${ORBIT_BOOTSTRAP_TIMEOUT:-600}

script_dir=$(cd "$(dirname "$0")" && pwd)
repo_root=$(cd "$script_dir/../.." && pwd)
application="$repo_root/gitops/platform/argocd/application.yaml"
values="$repo_root/gitops/platform/argocd/values.yaml"
root="$repo_root/gitops/bootstrap/root.yaml"
sops_config="$repo_root/.sops.yaml"
key_file=${SOPS_AGE_KEY_FILE:-${XDG_CONFIG_HOME:-$HOME/.config}/sops/age/keys.txt}

# Validate the inputs before touching anything.
case $TIMEOUT in
'' | *[!0-9]*)
	echo "ORBIT_BOOTSTRAP_TIMEOUT must be a whole number of seconds, got '$TIMEOUT'." >&2
	exit 2
	;;
esac
if ! printf '%s\n' "$REVISION" | grep -Eq '^[A-Za-z0-9._/-]+$' ||
	[ "$(printf '%s\n' "$REVISION" | wc -l)" -ne 1 ]; then
	echo "ORBIT_GIT_REVISION must match ^[A-Za-z0-9._/-]+\$, got '$REVISION'." >&2
	exit 2
fi

# The chart version is written once, in application.yaml: the one line that
# pins an exact x.y.z version (the Git source's revision is a template).
versions=$(sed -n 's/^[[:space:]]*targetRevision:[[:space:]]*\([0-9][0-9]*\.[0-9][0-9]*\.[0-9][0-9]*\)[[:space:]]*$/\1/p' "$application")
if [ "$(printf '%s' "$versions" | grep -c .)" -ne 1 ]; then
	echo "Expected exactly one pinned chart version (targetRevision: x.y.z) in $application, found: ${versions:-none}." >&2
	exit 1
fi
version=$versions

"$script_dir/check-prereqs.sh" docker k3d kubectl helm age

# The age key, checked before anything is created. Only public keys are
# ever printed; age-keygen's own errors are not shown, since they could
# quote the file.
# The recipient(s) secrets are encrypted to: the "age:" value of the one
# creation rule in .sops.yaml, a comma-separated list (two recipients only
# while the key is rotated; see docs/deployment/secrets.md).
if [ ! -f "$sops_config" ] ||
	[ "$(grep -Ec '^[[:space:]]*(-[[:space:]]+)?age:' "$sops_config" || true)" != 1 ]; then
	echo "Expected exactly one 'age:' line with the recipient(s) in $sops_config." >&2
	exit 1
fi
recipients=$(sed -n 's/^[[:space:]]*\(-[[:space:]]*\)\{0,1\}age:[[:space:]]*//p' "$sops_config" |
	tr -d "\"'" | tr ',' '\n' | sed 's/^[[:space:]]*//; s/[[:space:]]*$//; /^$/d')
if [ -z "$recipients" ] || printf '%s\n' "$recipients" | grep -Evq '^age1[0-9a-z]+$'; then
	echo "The 'age:' line in $sops_config must list age1... public keys." >&2
	exit 1
fi
if [ ! -f "$key_file" ] || [ ! -r "$key_file" ]; then
	echo "The age key file $key_file does not exist or is not readable." >&2
	echo "bootstrap.sh never creates a key. Restore the key from its backup to that path," >&2
	echo "or point SOPS_AGE_KEY_FILE at it. See docs/deployment/secrets.md." >&2
	exit 1
fi
if ! key_recipients=$(age-keygen -y "$key_file" 2>/dev/null) || [ -z "$key_recipients" ]; then
	echo "The age key file $key_file holds no valid age identity (age-keygen -y failed)." >&2
	echo "See docs/deployment/secrets.md." >&2
	exit 1
fi
if ! printf '%s\n' "$key_recipients" | grep -qxF "$recipients"; then
	echo "The age key file $key_file does not match the recipient in $sops_config:" >&2
	echo "it cannot decrypt the secrets in Git. Public keys:" >&2
	printf '%s\n' "$recipients" | sed 's/^/  .sops.yaml: /' >&2
	printf '%s\n' "$key_recipients" | sed 's/^/  key file:   /' >&2
	echo "Use the key that matches .sops.yaml (SOPS_AGE_KEY_FILE). See docs/deployment/secrets.md." >&2
	exit 1
fi
echo "Age key $key_file matches a recipient in .sops.yaml."

"$script_dir/cluster-create.sh"

# 0. The age key Secret, before Argo CD installs sops-secrets-operator
# (ADR-0018). Server-side apply: unchanged if the key is the same, and no
# last-applied-configuration annotation, which would hold a second copy of
# the key. The key goes from the file to the API server through a pipe.
echo "Applying the age key Secret '$KEY_SECRET' in namespace '$KEY_NAMESPACE' (from $key_file)..."
kubectl --context "$CONTEXT" create namespace "$KEY_NAMESPACE" --dry-run=client -o yaml |
	kubectl --context "$CONTEXT" apply --server-side --field-manager=orbit-bootstrap -f -
kubectl --context "$CONTEXT" -n "$KEY_NAMESPACE" create secret generic "$KEY_SECRET" \
	--from-file=keys.txt="$key_file" --dry-run=client -o yaml |
	kubectl --context "$CONTEXT" apply --server-side --field-manager=orbit-bootstrap -f -

# 1. Argo CD, installed once. Afterwards Argo CD manages itself.
if release_status=$(helm status "$RELEASE" --kube-context "$CONTEXT" -n "$NAMESPACE" 2>&1); then
	state=$(printf '%s\n' "$release_status" | sed -n 's/^STATUS: //p')
	if [ "$state" != deployed ]; then
		echo "Helm release '$RELEASE' exists but is '${state:-unknown}', not deployed." >&2
		echo "Start over with cluster-delete.sh, then bootstrap.sh." >&2
		exit 1
	fi
	echo "Argo CD is already installed (Helm release '$RELEASE'); not upgrading it: Argo CD manages itself."
elif ! printf '%s\n' "$release_status" | grep -q 'not found'; then
	echo "Could not check for Helm release '$RELEASE':" >&2
	printf '%s\n' "$release_status" >&2
	exit 1
else
	echo "Installing Argo CD (chart $CHART $version)..."
	helm install "$RELEASE" "$CHART" --repo "$CHART_REPO" --version "$version" \
		--kube-context "$CONTEXT" --namespace "$NAMESPACE" --create-namespace \
		-f "$values" --wait --timeout "${TIMEOUT}s"
fi

# 2. Every Argo CD workload rolled out.
echo "Waiting for Argo CD's workloads to be rolled out..."
workloads=$(kubectl --context "$CONTEXT" -n "$NAMESPACE" get deployments,statefulsets -o name)
if [ -z "$workloads" ]; then
	echo "No Argo CD deployments or statefulsets found in namespace '$NAMESPACE'." >&2
	exit 1
fi
for workload in $workloads; do
	kubectl --context "$CONTEXT" -n "$NAMESPACE" rollout status "$workload" --timeout="${TIMEOUT}s"
done

# 3. The root Application, at the requested revision. The file in Git is
# never edited: the revision is substituted on the way to kubectl, and the
# substitution must hit exactly the two revision lines.
manifest=$(sed \
	-e "s|^\\([[:space:]]*\\)targetRevision: main\$|\\1targetRevision: \"$REVISION\"|" \
	-e "s|^\\([[:space:]]*\\)revision: main\$|\\1revision: \"$REVISION\"|" \
	"$root")
if [ "$(printf '%s\n' "$manifest" | grep -cF "evision: \"$REVISION\"")" -ne 2 ]; then
	echo "Could not set the revision in $root: expected 'targetRevision: main' and 'revision: main'." >&2
	exit 1
fi
echo "Applying the root Application (revision '$REVISION')..."
printf '%s\n' "$manifest" | kubectl --context "$CONTEXT" apply -f -

# 4. Every Application Synced and Healthy, with root and argocd at the
# requested revision. root creates the component Applications and the
# ApplicationSets when it syncs; each ApplicationSet then generates its
# Applications and reports ResourcesUpToDate=True. So once root is Synced
# at the requested revision and every ApplicationSet is up to date, the
# list below holds all the Applications.
# status_of APP REVISION_PATH: "<sync> <health> <compared revision>".
status_of() {
	kubectl --context "$CONTEXT" -n "$NAMESPACE" get application "$1" \
		-o jsonpath="{.status.sync.status} {.status.health.status} {$2}" 2>/dev/null || true
}
# not_ready: one "<name>: <sync> <health>" line per Application that is not
# Synced and Healthy, or an error line if they cannot be listed.
not_ready() {
	if ! all=$(kubectl --context "$CONTEXT" -n "$NAMESPACE" get applications \
		-o jsonpath='{range .items[*]}{.metadata.name} {.status.sync.status} {.status.health.status}{"\n"}{end}' 2>&1); then
		printf 'cannot list Applications: %s\n' "$all"
		return
	fi
	printf '%s\n' "$all" | awk 'NF && !($2 == "Synced" && $3 == "Healthy") {
		printf "%s: %s %s\n", $1, ($2 == "" ? "-" : $2), ($3 == "" ? "-" : $3)
	}'
}

# appsets_not_ready: one "<name>: ResourcesUpToDate=<status>" line per
# ApplicationSet whose generated Applications are not up to date, or an
# error line if they cannot be listed.
appsets_not_ready() {
	if ! all=$(kubectl --context "$CONTEXT" -n "$NAMESPACE" get applicationsets \
		-o jsonpath='{range .items[*]}{.metadata.name} {.status.conditions[?(@.type=="ResourcesUpToDate")].status}{"\n"}{end}' 2>&1); then
		printf 'cannot list ApplicationSets: %s\n' "$all"
		return
	fi
	printf '%s\n' "$all" | awk 'NF && $2 != "True" {
		printf "%s: ResourcesUpToDate=%s\n", $1, ($2 == "" ? "-" : $2)
	}'
}

echo "Waiting for every ApplicationSet to be up to date and every Application to be Synced and Healthy, 'root' and 'argocd' at '$REVISION' (timeout ${TIMEOUT}s)..."
start=$(date +%s)
while :; do
	root_status=$(status_of root .status.sync.comparedTo.source.targetRevision)
	argocd_status=$(status_of argocd '.status.sync.comparedTo.sources[1].targetRevision')
	pending=""
	appsets_pending=""
	if [ "$root_status" = "Synced Healthy $REVISION" ] &&
		[ "$argocd_status" = "Synced Healthy $REVISION" ]; then
		appsets_pending=$(appsets_not_ready)
		if [ -z "$appsets_pending" ]; then
			pending=$(not_ready)
			[ -z "$pending" ] && break
		fi
	fi
	if [ $(($(date +%s) - start)) -ge "$TIMEOUT" ]; then
		echo "Timed out. Current state:" >&2
		echo "  root:   ${root_status:-not found}" >&2
		echo "  argocd: ${argocd_status:-not found}" >&2
		[ -n "$appsets_pending" ] || appsets_pending=$(appsets_not_ready)
		[ -n "$pending" ] || pending=$(not_ready)
		printf '%s\n' "$appsets_pending" | sed '/^$/d; s/^/  /' >&2
		printf '%s\n' "$pending" | sed '/^$/d; s/^/  /' >&2
		# Conditions of every ApplicationSet that is not up to date.
		for appset in $(printf '%s\n' "$appsets_pending" | sed -n 's/^\([^ :]*\): ResourcesUpToDate=.*/\1/p'); do
			echo "--- ApplicationSet $appset: conditions" >&2
			kubectl --context "$CONTEXT" -n "$NAMESPACE" get applicationset "$appset" \
				-o jsonpath='{range .status.conditions[*]}{.type}={.status} {.reason}: {.message}{"\n"}{end}' >&2 || true
		done
		# Conditions and last operation of root, argocd and every
		# Application that is not Synced and Healthy.
		apps=$(printf 'root\nargocd\n%s\n' "$(printf '%s\n' "$pending" | sed -n 's/^\([^ :]*\): .*/\1/p')" | awk 'NF && !seen[$0]++')
		for app in $apps; do
			echo "--- $app: conditions and last operation" >&2
			kubectl --context "$CONTEXT" -n "$NAMESPACE" get application "$app" \
				-o jsonpath='{range .status.conditions[*]}{.type}: {.message}{"\n"}{end}{.status.operationState.phase}: {.status.operationState.message}{"\n"}' >&2 || true
		done
		echo "See docs/deployment/bootstrap.md (\"When bootstrap times out\")." >&2
		exit 1
	fi
	sleep 5
done

kubectl --context "$CONTEXT" -n "$NAMESPACE" get applicationsets,applications

cat <<EOF

Orbit's platform is bootstrapped: Argo CD manages it from Git at '$REVISION'.

Argo CD UI:
  kubectl --context $CONTEXT -n $NAMESPACE port-forward svc/argocd-server 8080:443
  then open https://localhost:8080 (self-signed certificate), user 'admin'.
Initial admin password (printed to your terminal only):
  kubectl --context $CONTEXT -n $NAMESPACE get secret argocd-initial-admin-secret -o jsonpath='{.data.password}' | base64 -d; echo
EOF
