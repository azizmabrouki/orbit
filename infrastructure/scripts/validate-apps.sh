#!/bin/sh
# Validate every application under gitops/apps/ against the Golden Path chart
# (helm/orbit-app). For each app and each of its environments, runs
# "helm lint --strict" and "helm template" with the app's orbit.yaml and
# env/<env>.yaml, so the chart's values.schema.json checks both files. The
# platform-set values are passed the way the apps ApplicationSet passes
# them (environment from the file name; baseDomain, repoURL and revision
# from gitops/platform/values.yaml), so CI renders what Argo CD renders.
#
# Application secrets (ADR-0019): for every key the rendered Deployment
# reads from the Secret <app>-secrets (orbit.yaml's secrets.keys), the
# environment's gitops/apps/<app>/secrets/<env>.enc.yaml must exist and
# hold that key under stringData or data. SOPS leaves key names readable
# (only values are ENC[...]), so this needs no key and no sops.
# validate-secrets.sh checks the file itself.
#
# Prints one [ok] / [FAIL] line per app and environment, keeps going after a
# failure, and exits non-zero listing every failure. Needs only Helm.
#
# Usage: validate-apps.sh
#   ORBIT_APPS_DIR  apps directory to validate instead of gitops/apps/
#                   (for testing with temporary copies).
set -eu

script_dir=$(cd "$(dirname "$0")" && pwd)
repo_root=$(cd "$script_dir/../.." && pwd)
chart="$repo_root/helm/orbit-app"
apps_dir=${ORBIT_APPS_DIR:-$repo_root/gitops/apps}
platform_values="$repo_root/gitops/platform/values.yaml"

"$script_dir/check-prereqs.sh" helm

# The base domain the platform passes to every application.
base_domain=$(sed -n 's/^baseDomain:[[:space:]]*"\{0,1\}\([^"[:space:]]*\)"\{0,1\}[[:space:]]*$/\1/p' "$platform_values")
if [ -z "$base_domain" ]; then
	echo "Could not read baseDomain from $platform_values." >&2
	exit 1
fi

# The repository and revision the platform passes to every application, for
# the chart's gitSync opt-in (ADR-0020).
repo_url=$(sed -n 's/^repoURL:[[:space:]]*"\{0,1\}\([^"[:space:]]*\)"\{0,1\}[[:space:]]*$/\1/p' "$platform_values")
revision=$(sed -n 's/^revision:[[:space:]]*"\{0,1\}\([^"[:space:]]*\)"\{0,1\}[[:space:]]*$/\1/p' "$platform_values")
if [ -z "$repo_url" ] || [ -z "$revision" ]; then
	echo "Could not read repoURL and revision from $platform_values." >&2
	exit 1
fi

if [ ! -d "$apps_dir" ]; then
	echo "Apps directory not found: $apps_dir" >&2
	exit 2
fi

failures=""
apps=0

ok() { printf '  [ok]   %s\n' "$1"; }

# fail NAME REASON [OUTPUT]: report a failure and show Helm's output, indented.
fail() {
	printf '  [FAIL] %s: %s\n' "$1" "$2"
	if [ -n "${3:-}" ]; then
		printf '%s\n' "$3" | sed 's/^/         /'
	fi
	failures="$failures $1"
}

# declared_keys: read rendered manifests on stdin and print the key of every
# secretKeyRef, one per line, sorted.
declared_keys() {
	awk '
	function ind(s) { match(s, /^ */); return RLENGTH }
	{
		i = ind($0)
		line = substr($0, i + 1)
		if (line ~ /^[ \t]*$/) next
		if (in_ref && i <= ref_ind) in_ref = 0
		if (in_ref && line ~ /^key:/) {
			v = line; sub(/^key:[ \t]*/, "", v); gsub(/^["\047]|["\047]$/, "", v)
			print v
		}
		if (line ~ /^secretKeyRef:[ \t]*$/) { in_ref = 1; ref_ind = i }
	}
	' | sort -u
}

# secret_keys FILE: print the key names under stringData and data in a
# SopsSecret file, one per line, sorted. Only the names: the values are
# never read.
secret_keys() {
	awk '
	function ind(s) { match(s, /^ */); return RLENGTH }
	{
		i = ind($0)
		line = substr($0, i + 1)
		if (line ~ /^[ \t]*$/ || line ~ /^#/) next
		if (in_map && i <= map_ind) in_map = 0
		if (in_map) {
			if (child < 0) child = i
			if (i == child && match(line, /^("[^"]*"|\047[^\047]*\047|[^:"\047 \t][^:]*):([ \t]|$)/)) {
				k = substr(line, 1, RLENGTH); sub(/:[ \t]*$/, "", k)
				gsub(/^["\047]|["\047]$/, "", k)
				print k
			}
			next
		}
		# "stringData:" or "data:", possibly as the first key of a list
		# item ("- data:"), whose own indentation is then 2 deeper.
		if (match(line, /^(- )?(stringData|data):[ \t]*$/)) {
			in_map = 1
			map_ind = (line ~ /^- /) ? i + 2 : i
			child = -1
		}
	}
	' "$1" | sort -u
}

echo "Validating applications in $apps_dir (baseDomain $base_domain):"

for app_path in "$apps_dir"/*/; do
	# An empty directory leaves the pattern unexpanded.
	[ -d "$app_path" ] || continue
	app_path=${app_path%/}
	app=${app_path##*/}
	apps=$((apps + 1))

	manifest="$app_path/orbit.yaml"
	if [ ! -f "$manifest" ]; then
		fail "$app" "no orbit.yaml"
		continue
	fi

	envs=0
	for env_file in "$app_path"/env/*.yaml; do
		[ -f "$env_file" ] || continue
		envs=$((envs + 1))
		env=${env_file##*/}
		env=${env%.yaml}
		name="$app/$env"

		if ! out=$(helm lint --strict "$chart" \
			-f "$manifest" -f "$env_file" \
			--set "environment=$env" --set "baseDomain=$base_domain" \
			--set "repoURL=$repo_url" --set-string "revision=$revision" \
			--namespace "$app-$env" 2>&1); then
			fail "$name" "helm lint failed" "$out"
		elif ! rendered=$(helm template "$app" "$chart" \
			-f "$manifest" -f "$env_file" \
			--set "environment=$env" --set "baseDomain=$base_domain" \
			--set "repoURL=$repo_url" --set-string "revision=$revision" \
			--namespace "$app-$env" 2>&1); then
			fail "$name" "helm template failed" "$rendered"
		else
			keys=$(printf '%s\n' "$rendered" | declared_keys)
			secret_file="$app_path/secrets/$env.enc.yaml"
			if [ -z "$keys" ]; then
				ok "$name"
			elif [ ! -f "$secret_file" ]; then
				fail "$name" "declares secrets but has no secrets/$env.enc.yaml" \
					"secrets.keys: $(printf '%s\n' "$keys" | tr '\n' ' ' | sed 's/ $//')"
			else
				present=$(secret_keys "$secret_file")
				missing=""
				for key in $keys; do
					printf '%s\n' "$present" | grep -qxF "$key" || missing="$missing $key"
				done
				if [ -n "$missing" ]; then
					fail "$name" "secrets/$env.enc.yaml lacks declared key(s)" "${missing# }"
				else
					ok "$name (secrets: $(printf '%s\n' "$keys" | tr '\n' ' ' | sed 's/ $//'))"
				fi
			fi
		fi
	done

	if [ "$envs" -eq 0 ]; then
		fail "$app" "no env/*.yaml, so nothing is deployable"
	fi
done

if [ "$apps" -eq 0 ]; then
	echo "No applications found in $apps_dir." >&2
	exit 1
fi

if [ -n "$failures" ]; then
	echo "Invalid:$failures." >&2
	exit 1
fi
echo "All applications valid."
