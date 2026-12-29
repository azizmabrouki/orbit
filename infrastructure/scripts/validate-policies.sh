#!/bin/sh
# Check Orbit's enforcing policies (gitops/platform/kyverno/policies/) with the
# Kyverno CLI, without a cluster, so that a workload the cluster would refuse
# fails a pull request first (ADR-0010, ADR-0023). It uses the policies as
# Kustomize builds them, which is what Argo CD applies:
#
#   1. Every rule has an enforcing variant, and Kyverno will generate a native
#      policy from it.
#   2. The good and bad examples (gitops/platform/kyverno/examples/): every rule
#      refuses exactly the examples that break it. A rule without a bad example
#      fails.
#   3. The namespaces: a bad workload is refused in "default" and in the
#      namespace of every application, and not in the platform's namespaces or
#      Kubernetes' own.
#   4. Every application and environment, rendered by validate-apps.sh: no rule
#      refuses one of its workloads.
#   5. The policy about image signatures (ADR-0024) is, line for line, the one
#      written in this script, so that nobody weakens it by accident. No signature
#      is checked here, so that CI does not depend on the registry and Sigstore
#      for this.
#   6. The rule that new pods name Orbit's images by digest, which holds while
#      Kyverno is stopped (ADR-0023): it is the one written in this script too,
#      Kyverno will generate a native policy from it, it refuses exactly its own
#      bad examples, and it covers the same namespaces as the other rules.
#
# The platform's components are not checked: the policies only report them, on
# the cluster.
#
# Prints one [ok] / [FAIL] line per check, keeps going after a failure, and
# exits non-zero listing every failure. Needs the Kyverno CLI, Helm, kubectl (for
# "kubectl kustomize") and jq. See docs/deployment/local-setup.md.
#
# Usage: validate-policies.sh
#        validate-policies.sh --examples NAMESPACE
#   --examples prints the examples as manifests for that namespace instead, to
#   try them on a cluster with "kubectl apply --dry-run=server -f -". Without
#   those that no cluster can show: debug containers, which Kubernetes only allows
#   on a pod that exists, and a missing memory request, which it sets to the limit.
#
#   ORBIT_APPS_DIR  apps directory to validate instead of gitops/apps/
#                   (for testing with temporary copies)
set -eu

# One sort order for sort and comm, whatever the language of the terminal.
export LC_ALL=C

script_dir=$(cd "$(dirname "$0")" && pwd)
repo_root=$(cd "$script_dir/../.." && pwd)
kyverno_dir="$repo_root/gitops/platform/kyverno"
examples="$kyverno_dir/examples/examples.txt"
digest_examples="$kyverno_dir/examples/image-digest.txt"
apps_dir=${ORBIT_APPS_DIR:-$repo_root/gitops/apps}

# Kubernetes' own namespaces, which no policy covers.
KUBERNETES_NAMESPACES="kube-node-lease kube-public kube-system"

usage() {
	echo "Usage: validate-policies.sh [--examples NAMESPACE]" >&2
	exit 2
}

examples_only=""
case $# in
0) ;;
2)
	[ "$1" = --examples ] && [ -n "$2" ] || usage
	examples_only=$2
	;;
*) usage ;;
esac

need() {
	if ! command -v "$1" >/dev/null 2>&1; then
		echo "$1 not found. $2" >&2
		exit 1
	fi
}
need jq "It is in every distribution's packages, for example: sudo apt install jq"
if [ -z "$examples_only" ]; then
	need kyverno "This is the Kyverno CLI. Install the version that docs/deployment/local-setup.md names."
	"$script_dir/check-prereqs.sh" helm kubectl
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
tab=$(printf '\t')
failures=""

ok() { printf '  [ok]   %s\n' "$1"; }

# fail NAME REASON [OUTPUT]: report a failure and show the output, indented.
fail() {
	printf '  [FAIL] %s: %s\n' "$1" "$2"
	if [ -n "${3:-}" ]; then
		printf '%s\n' "$3" | sed 's/^/         /'
	fi
	failures="$failures $1"
}

# finish: the exit code for everything so far.
finish() {
	if [ -n "$failures" ]; then
		echo "Invalid:$failures." >&2
		exit 1
	fi
	echo "All policies valid, and every application follows them."
	exit 0
}

# list_examples FILE: print "<breaks> <name> <kind> <change>" for every example,
# with single spaces, <breaks> "-" for a good one.
list_examples() {
	awk '/^[ \t]*(#|$)/ { next } { $1 = $1; print }' "$1"
}

# example_name BREAKS NAME: the name of the example's object.
example_name() {
	if [ "$1" = - ]; then
		echo "good-$2"
	else
		printf '%s-%s\n' "$1" "$2" | tr , -
	fi
}

# manifest NAMESPACE NAME KIND CHANGE: print the example as a YAML document (JSON
# is YAML). Fails if CHANGE is not a jq filter or KIND is not known.
manifest() {
	echo "---"
	jq --arg namespace "$1" --arg name "$2" --arg kind "$3" "
		($4)"' as $pod
		| {app: $name} as $labels
		| {metadata: {labels: $labels}, spec: $pod} as $template
		| ($template | .spec.restartPolicy //= "Never") as $job
		| {metadata: {namespace: $namespace, name: $name}, kind: $kind} + (
			if $kind == "Pod" then {apiVersion: "v1", spec: $pod}
			elif $kind == "Deployment" or $kind == "StatefulSet" or $kind == "DaemonSet" then
				{apiVersion: "apps/v1", spec: {selector: {matchLabels: $labels}, template: $template}}
			elif $kind == "Job" then {apiVersion: "batch/v1", spec: {template: $job}}
			elif $kind == "CronJob" then
				{apiVersion: "batch/v1", spec: {schedule: "0 0 1 1 *", jobTemplate: {spec: {template: $job}}}}
			else error("unknown kind " + $kind) end)' \
		"$kyverno_dir/examples/pod.json"
}

if [ -n "$examples_only" ]; then
	list_examples "$examples" | while read -r breaks name kind change; do
		case $name in debug-container | no-memory-request) continue ;; esac
		manifest "$examples_only" "$(example_name "$breaks" "$name")" "$kind" "$change"
	done
	exit 0
fi

# check POLICIES RESOURCES RESULTS: apply a file of policies to a file of
# manifests, and write one line for each policy and object it covers:
# <namespace> <kind> <name> <policy> <result> <message>, separated by tabs. Fails
# with the CLI's output if it gives no report. The CLI's exit code does not tell a
# refused workload from an error of its own.
check() {
	kyverno apply "$1" --resource "$2" --policy-report \
		--output-format json >"$work/report.json" 2>"$work/report.err" || true
	if ! jq -r '.results[] | . as $result | .resources[]
		| [.namespace, .kind, .name, $result.policy, $result.result, ($result.message // "" | gsub("\\s+"; " "))]
		| @tsv' "$work/report.json" >"$3" 2>>"$work/report.err"; then
		cat "$work/report.json" "$work/report.err"
		return 1
	fi
}

echo "Validating the enforcing policies in ${kyverno_dir#"$repo_root"/}/policies ($(kyverno version | sed -n 's/^Version: *//p')):"

if ! out=$(kubectl kustomize "$kyverno_dir/policies" 2>&1 >"$work/policies.yaml"); then
	fail "policies" "kubectl kustomize failed" "$out"
	finish
fi

# The enforcing policies: the documents with the action Deny. And the names of all
# policies, "<action> <name> <native>", where <native> is "native" if Kyverno
# generates a native policy. Two go to files of their own: the policy about
# signatures, which is of another kind and has no native variant, and the one about
# digests, which looks at pods only and has its own examples.
awk -v enforcing="$work/enforcing.yaml" -v signature="$work/signature.yaml" \
	-v digest="$work/digest.yaml" '
	function flush() {
		if (images) printf "%s", doc >signature
		else {
			if (name != "") print action, name, native
			if (name == "orbit-image-digest") printf "%s", doc >digest
			else if (action == "Deny") printf "---\n%s", doc >enforcing
		}
		doc = name = ""; action = native = "-"; in_vap = images = 0
	}
	BEGIN { action = native = "-"; printf "" >enforcing; printf "" >signature; printf "" >digest }
	/^---$/ { flush(); next }
	{ doc = doc $0 "\n" }
	/^kind: ImageValidatingPolicy$/ { images = 1 }
	/^  name: / { name = $2 }
	/^  - (Deny|Audit|Warn)$/ { action = $2 }
	/^    validatingAdmissionPolicy:$/ { in_vap = 1; next }
	in_vap && /^      enabled: true$/ { native = "native" }
	{ in_vap = 0 }
	END { flush() }
' "$work/policies.yaml" >"$work/names"

rules=$(awk '$1 == "Audit" && $2 !~ /-enforce$/ { print $2 }' "$work/names")
if [ -z "$rules" ]; then
	fail "policies" "no reporting policy found, so there is nothing to compare the enforcing ones with"
fi
for rule in $rules; do
	if grep -qxF "Deny $rule-enforce native" "$work/names"; then
		ok "$rule-enforce"
	else
		fail "$rule" "no policy $rule-enforce that denies and generates a native policy" \
			"Expected from gitops/platform/kyverno/policies/enforce/"
	fi
done
platform_namespaces=$(awk '$1 == "-" && NF == 2 { print $2 }' "$kyverno_dir/policies/platform-namespaces.yaml")
if [ -z "$platform_namespaces" ]; then
	fail "platform-namespaces.yaml" "could not read the platform's namespaces"
fi

# The two policies about signatures, all of them, as Kustomize writes them. They
# decide which images Orbit trusts (ADR-0024), and a weaker one looks just as valid:
# one more condition is enough. So every change of them has to be made here as well.
# Only the platform's namespaces come from their one list.

# expected_namespaces: the namespaces that a policy leaves out.
expected_namespaces() {
	for namespaces in "$KUBERNETES_NAMESPACES" "$platform_namespaces"; do
		echo "      - key: kubernetes.io/metadata.name"
		echo "        operator: NotIn"
		echo "        values:"
		for namespace in $namespaces; do echo "        - $namespace"; done
	done
}

# check_exact NAME EXPECTED FOUND: the two files are the same.
check_exact() {
	if out=$(diff "$2" "$3"); then
		ok "$1: exactly the policy this script expects"
	else
		fail "$1" "not the policy this script expects (< expected, > found)" "$out"
	fi
}

{
	cat <<-'EOF'
		apiVersion: policies.kyverno.io/v1
		kind: ImageValidatingPolicy
		metadata:
		  annotations:
		    argocd.argoproj.io/sync-wave: "2"
		  name: orbit-image-signature
		spec:
		  attestors:
		  - cosign:
		      keyless:
		        identities:
		        - issuer: https://token.actions.githubusercontent.com
		          subject: https://github.com/azizmabrouki/orbit/.github/workflows/image.yaml@refs/heads/main
		    name: orbit
		  autogen:
		    podControllers:
		      controllers: []
		  evaluation:
		    admission:
		      enabled: true
		    background:
		      enabled: false
		  failurePolicy: Fail
		  matchConditions:
		  - expression: request.operation == 'CREATE' || object.spec != oldObject.spec
		    name: pod-specification-is-new
		  matchConstraints:
		    namespaceSelector:
		      matchExpressions:
	EOF
	expected_namespaces
	cat <<-'EOF'
		    resourceRules:
		    - apiGroups:
		      - ""
		      apiVersions:
		      - v1
		      operations:
		      - CREATE
		      - UPDATE
		      resources:
		      - pods
		      - pods/ephemeralcontainers
		  matchImageReferences:
		  - glob: ghcr.io/azizmabrouki/*
		  validationActions:
		  - Deny
		  validationConfigurations:
		    mutateDigest: true
		    required: true
		    verifyDigest: true
		  validations:
		  - expression: (images.containers + images.initContainers + images.ephemeralContainers)
		      .all(image, verifyImageSignatures(image, [attestors.orbit]) > 0)
		    message: Images from ghcr.io/azizmabrouki/ must be signed by Orbit's image workflow
		      on main. Use the tag of an image that CI published from main. See docs/operations/policies.md.
		  webhookConfiguration:
		    timeoutSeconds: 30
	EOF
} >"$work/signature-expected.yaml"
check_exact orbit-image-signature "$work/signature-expected.yaml" "$work/signature.yaml"

if ! grep -qxF "Deny orbit-image-digest native" "$work/names"; then
	fail "orbit-image-digest" "no policy with this name that denies and generates a native policy" \
		"Without it, every image starts while Kyverno is scaled to 0."
	finish
fi
# CREATE only: pods from before the rule still have to be released and deleted.
{
	cat <<-'EOF'
		apiVersion: policies.kyverno.io/v1
		kind: ValidatingPolicy
		metadata:
		  annotations:
		    argocd.argoproj.io/sync-wave: "2"
		  name: orbit-image-digest
		spec:
		  autogen:
		    podControllers:
		      controllers: []
		    validatingAdmissionPolicy:
		      enabled: true
		  evaluation:
		    admission:
		      enabled: false
		    background:
		      enabled: false
		  matchConstraints:
		    namespaceSelector:
		      matchExpressions:
	EOF
	expected_namespaces
	cat <<-'EOF'
		    resourceRules:
		    - apiGroups:
		      - ""
		      apiVersions:
		      - v1
		      operations:
		      - CREATE
		      resources:
		      - pods
		  validationActions:
		  - Deny
		  validations:
		  - expression: size(variables.broken) == 0
		    message: Kyverno has not checked the signature of an image from ghcr.io/azizmabrouki/.
		    messageExpression: '''Kyverno has not checked the signature of these images, or
		      it would have added their digest. Containers: '' + variables.broken.map(c, c.name
		      + '' ('' + c.image + '')'').join('', '') + ''. Is Kyverno running? See docs/operations/policies.md.'''
		  variables:
		  - expression: (object.spec.containers + object.spec.?initContainers.orValue([])
		      + object.spec.?ephemeralContainers.orValue([]) ).filter(c, c.image.startsWith('ghcr.io/azizmabrouki/')
		      && !c.image.matches('@sha256:[0-9a-f]{64}$'))
		    name: broken
	EOF
} >"$work/digest-expected.yaml"
check_exact orbit-image-digest "$work/digest-expected.yaml" "$work/digest.yaml"

enforcing=$(awk '$1 == "Deny" && $2 != "orbit-image-digest" { print $2 }' "$work/names")
if [ -z "$enforcing" ]; then
	finish
fi

# check_examples FILE POLICIES NAMES: every policy in the file POLICIES, which has
# those with NAMES, refuses exactly the examples in FILE that break it.
check_examples() {
	# Expected results, "<namespace> <kind> <name> <policy> <result>",
	# tab-separated: one for each example and policy.
	: >"$work/examples.yaml"
	: >"$work/expected"
	list_examples "$1" >"$work/examples"
	while read -r breaks name kind change; do
		object=$(example_name "$breaks" "$name")
		[ "$breaks" != not-covered ] || object="$object-$(printf '%s\n' "$kind" | tr '[:upper:]' '[:lower:]')"
		if ! manifest default "$object" "$kind" "$change" >>"$work/examples.yaml" 2>"$work/err"; then
			fail "$object" "cannot build this example ($kind)" "$(cat "$work/err")"
			continue
		fi
		# Any result for it is then a wrong one.
		[ "$breaks" != not-covered ] || continue
		for policy in $3; do
			short=${policy#orbit-}
			short=${short%-enforce}
			case ",$breaks," in
			*",$short,"*) result=fail ;;
			*) result=pass ;;
			esac
			printf 'default\t%s\t%s\t%s\t%s\n' "$kind" "$object" "$policy" "$result"
		done >>"$work/expected"
		for short in $(printf '%s\n' "$breaks" | tr , ' '); do
			[ "$short" = - ] || printf '%s\n' "$3" | grep -qxE "orbit-$short(-enforce)?" ||
				fail "$object" "breaks a rule that does not exist: $short"
		done
	done <"$work/examples"

	if ! out=$(check "$2" "$work/examples.yaml" "$work/results"); then
		fail "examples" "the Kyverno CLI gave no report" "$out"
		finish
	fi
	cut -f 1-5 "$work/results" | sort >"$work/found"
	sort -o "$work/expected" "$work/expected"
	comm -3 "$work/expected" "$work/found" >"$work/different"
	for policy in $3; do
		bad=$(awk -F "$tab" -v policy="$policy" '$4 == policy && $5 == "fail"' "$work/expected" | wc -l)
		good=$(awk -F "$tab" -v policy="$policy" '$4 == policy && $5 == "pass"' "$work/expected" | wc -l)
		# comm indents what only the second file has.
		wrong=$(awk -F "$tab" -v policy="$policy" '
			$1 != "" && $4 == policy {
				print $2 " " $3 ": expected it to be " ($5 == "fail" ? "refused" : "accepted")
			}
			$1 == "" && $4 ~ /^not-covered-/ && $5 == policy {
				print $3 " " $4 ": expected no result, the rule must not cover it"
			}' "$work/different")
		if [ "$bad" -eq 0 ]; then
			fail "$policy" "no bad example in ${1#"$repo_root"/}, so nothing shows that the rule works"
		elif [ -n "$wrong" ]; then
			fail "$policy" "wrong result for these examples" "$wrong"
		else
			ok "$policy: refuses $bad examples, accepts $good"
		fi
	done
}

# check_namespaces POLICIES COUNT WHAT CHANGE: all policies in the file POLICIES,
# which has COUNT, refuse one bad pod in the namespaces they have to cover, and none
# covers the others. CHANGE makes the pod, and WHAT names the policies.
check_namespaces() {
	: >"$work/namespaces.yaml"
	for namespace in default $app_namespaces $platform_namespaces $KUBERNETES_NAMESPACES; do
		manifest "$namespace" bad Pod "$4" >>"$work/namespaces.yaml"
	done
	if ! out=$(check "$1" "$work/namespaces.yaml" "$work/results"); then
		fail "namespaces" "the Kyverno CLI gave no report" "$out"
		finish
	fi
	for namespace in default $app_namespaces; do
		refused=$(awk -F "$tab" -v ns="$namespace" '$1 == ns && $5 == "fail"' "$work/results" | wc -l)
		if [ "$refused" -eq "$2" ]; then
			ok "$3 enforced in $namespace"
		else
			fail "$namespace" "only $refused of $2 policies refuse a bad pod here ($3)"
		fi
	done
	for namespace in $platform_namespaces $KUBERNETES_NAMESPACES; do
		covered=$(awk -F "$tab" -v ns="$namespace" '$1 == ns { print $4 }' "$work/results")
		if [ -z "$covered" ]; then
			ok "$3 not enforced in $namespace"
		else
			fail "$namespace" "these policies cover it, so they could stop the platform from starting" "$covered"
		fi
	done
}

echo "Checking the examples and the namespaces they are refused in:"

app_namespaces=""
for env_file in "$apps_dir"/*/env/*.yaml; do
	[ -f "$env_file" ] || continue
	app=${env_file%/env/*}
	app_namespaces="$app_namespaces ${app##*/}-$(basename "$env_file" .yaml)"
done
policies=$(printf '%s\n' "$enforcing" | wc -l)

check_examples "$examples" "$work/enforcing.yaml" "$enforcing"
check_examples "$digest_examples" "$work/digest.yaml" orbit-image-digest
# The first pod breaks every rule in enforce/.
check_namespaces "$work/enforcing.yaml" "$policies" "basic rules" \
	'{containers: [{name: "app", image: "busybox"}]}'
check_namespaces "$work/digest.yaml" 1 orbit-image-digest .

echo "Checking every application in $apps_dir:"

mkdir "$work/rendered"
if ! out=$(ORBIT_RENDER_DIR="$work/rendered" "$script_dir/validate-apps.sh" 2>&1); then
	fail "validate-apps.sh" "an application is not valid; what it could render is still checked below" \
		"$(printf '%s\n' "$out" | grep -A 3 -F '[FAIL]' || printf '%s\n' "$out")"
fi

checked=0
for rendered in "$work"/rendered/*/*.yaml; do
	[ -f "$rendered" ] || continue
	name=${rendered#"$work"/rendered/}
	name=${name%.yaml}
	checked=$((checked + 1))
	if ! out=$(check "$work/enforcing.yaml" "$rendered" "$work/results"); then
		fail "$name" "the Kyverno CLI gave no report" "$out"
		continue
	fi
	workloads=$(grep -cE '^kind: "?(Pod|Deployment|StatefulSet|DaemonSet|Job|CronJob)"?$' "$rendered" || true)
	results=$(wc -l <"$work/results")
	refused=$(awk -F "$tab" '$5 != "pass" { print $2 " " $3 " breaks " $4 ($5 == "fail" ? "" : " (" $5 ")") ":\n  " $6 }' "$work/results")
	if [ -n "$refused" ]; then
		fail "$name" "the cluster would refuse this" "$refused"
	elif [ "$workloads" -eq 0 ] || [ "$results" -ne $((workloads * policies)) ]; then
		fail "$name" "expected $policies results for each of its $workloads workloads, got $results in total"
	else
		ok "$name ($workloads workload(s), $policies rules)"
	fi
done
if [ "$checked" -eq 0 ]; then
	fail "applications" "none could be rendered"
fi

finish
