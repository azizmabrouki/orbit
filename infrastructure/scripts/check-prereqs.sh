#!/bin/sh
# Check that the tools Orbit needs on the host are installed and recent
# enough. Prints one line per tool and exits non-zero if any check fails.
# Never installs anything: see docs/deployment/local-setup.md.
#
# Usage: check-prereqs.sh [TOOL...]
#   TOOL is one of: docker k3d kubectl go helm helm-unittest age sops.
#   With no arguments, every tool is checked.
set -eu

ALL_TOOLS="docker k3d kubectl go helm helm-unittest age sops"

MIN_K3D=5.9.0
MIN_KUBECTL=1.35.0
MIN_GO=1.27.0
MIN_HELM=4.0.0
MIN_HELM_UNITTEST=1.2.0
# age 1.4.0: age-keygen creates hybrid post-quantum keys (age1pq1...), the
# kind Orbit's key is. sops 3.12.0: the first release that supports them.
MIN_AGE=1.4.0
MIN_SOPS=3.12.0

failed=""

pass() { printf '  [ok]   %-13s %s\n' "$1" "$2"; }
fail() {
	printf '  [FAIL] %-13s %s\n' "$1" "$2"
	failed="$failed $1"
}

# version_ge A B: true if dotted version A >= B (missing parts count as 0).
version_ge() {
	a=$1
	b=$2
	for _ in 1 2 3; do
		a_part=${a%%.*}
		b_part=${b%%.*}
		a_part=${a_part:-0}
		b_part=${b_part:-0}
		if [ "$a_part" -gt "$b_part" ]; then return 0; fi
		if [ "$a_part" -lt "$b_part" ]; then return 1; fi
		case $a in *.*) a=${a#*.} ;; *) a="" ;; esac
		case $b in *.*) b=${b#*.} ;; *) b="" ;; esac
	done
	return 0
}

# first_version TEXT: first word of TEXT that looks like a version
# ("v1.2.3", "go1.27.1", "1.35.9"), as plain x.y[.z].
first_version() {
	printf '%s\n' "$1" | tr -d '",' | awk '{
		for (i = 1; i <= NF; i++) {
			w = $i
			sub(/^(v|go)/, "", w)
			if (match(w, /^[0-9]+\.[0-9]+(\.[0-9]+)?/)) {
				print substr(w, 1, RLENGTH)
				exit
			}
		}
	}'
}

# check_min NAME FOUND MIN
check_min() {
	if [ -z "$2" ]; then
		fail "$1" "installed, but its version could not be read"
	elif version_ge "$2" "$3"; then
		pass "$1" "$2 (>= $3)"
	else
		fail "$1" "$2 is too old (need >= $3)"
	fi
}

check_docker() {
	if ! command -v docker >/dev/null 2>&1; then
		fail docker "not found"
	elif ! server=$(docker version --format '{{.Server.Version}}' 2>/dev/null); then
		fail docker "installed, but the daemon is not reachable (is it running, and are you in the docker group?)"
	else
		pass docker "$server (daemon reachable)"
	fi
}

check_k3d() {
	if command -v k3d >/dev/null 2>&1; then
		check_min k3d "$(first_version "$(k3d version 2>/dev/null | head -n 1)")" "$MIN_K3D"
	else
		fail k3d "not found (need >= $MIN_K3D)"
	fi
}

check_kubectl() {
	if command -v kubectl >/dev/null 2>&1; then
		check_min kubectl "$(first_version "$(kubectl version --client -o json 2>/dev/null | grep gitVersion)")" "$MIN_KUBECTL"
	else
		fail kubectl "not found (need >= $MIN_KUBECTL)"
	fi
}

check_go() {
	if command -v go >/dev/null 2>&1; then
		check_min go "$(first_version "$(go version 2>/dev/null)")" "$MIN_GO"
	else
		fail go "not found (need >= $MIN_GO)"
	fi
}

check_helm() {
	if command -v helm >/dev/null 2>&1; then
		check_min helm "$(first_version "$(helm version --template '{{.Version}}' 2>/dev/null)")" "$MIN_HELM"
	else
		fail helm "not found (need >= $MIN_HELM)"
	fi
}

check_helm_unittest() {
	if ! command -v helm >/dev/null 2>&1; then
		fail helm-unittest "helm not found, so the plugin cannot be checked (need >= $MIN_HELM_UNITTEST)"
		return
	fi
	# "helm plugin list": a header, then NAME VERSION ... per plugin.
	found=$(helm plugin list 2>/dev/null | awk '$1 == "unittest" { print $2; exit }')
	if [ -z "$found" ]; then
		fail helm-unittest "plugin 'unittest' not installed (need >= $MIN_HELM_UNITTEST)"
	else
		check_min helm-unittest "$(first_version "$found")" "$MIN_HELM_UNITTEST"
	fi
}

# age: both binaries, age and age-keygen (bootstrap.sh uses age-keygen).
check_age() {
	if ! command -v age >/dev/null 2>&1; then
		fail age "not found (need >= $MIN_AGE)"
	elif ! command -v age-keygen >/dev/null 2>&1; then
		fail age "age found, but not age-keygen (need both, >= $MIN_AGE)"
	else
		check_min age "$(first_version "$(age --version 2>/dev/null)")" "$MIN_AGE"
	fi
}

check_sops() {
	if command -v sops >/dev/null 2>&1; then
		# --disable-version-check: no call to GitHub for the latest release.
		check_min sops "$(first_version "$(sops --version --disable-version-check 2>/dev/null)")" "$MIN_SOPS"
	else
		fail sops "not found (need >= $MIN_SOPS)"
	fi
}

tools=${*:-$ALL_TOOLS}

# Reject unknown names before checking anything.
for tool in $tools; do
	case " $ALL_TOOLS " in
	*" $tool "*) ;;
	*)
		echo "Unknown tool '$tool'. Known tools: $ALL_TOOLS." >&2
		exit 2
		;;
	esac
done

echo "Checking Orbit prerequisites:"

for tool in $tools; do
	case $tool in
	docker) check_docker ;;
	k3d) check_k3d ;;
	kubectl) check_kubectl ;;
	go) check_go ;;
	helm) check_helm ;;
	helm-unittest) check_helm_unittest ;;
	age) check_age ;;
	sops) check_sops ;;
	esac
done

if [ -n "$failed" ]; then
	echo "Missing or too old:$failed. See docs/deployment/local-setup.md." >&2
	exit 1
fi
echo "All prerequisites satisfied."
