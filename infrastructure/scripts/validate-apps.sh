#!/bin/sh
# Validate every application under gitops/apps/ against the Golden Path chart
# (helm/orbit-app). For each app and each of its environments, runs
# "helm lint --strict" and "helm template" with the app's orbit.yaml and
# env/<env>.yaml, so the chart's values.schema.json checks both files. The
# platform-set values are passed the way the apps ApplicationSet passes
# them (environment from the file name, baseDomain from
# gitops/platform/values.yaml), so CI renders what Argo CD renders.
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
			--namespace "$app-$env" 2>&1); then
			fail "$name" "helm lint failed" "$out"
		elif ! out=$(helm template "$app" "$chart" \
			-f "$manifest" -f "$env_file" \
			--set "environment=$env" --set "baseDomain=$base_domain" \
			--namespace "$app-$env" 2>&1 >/dev/null); then
			fail "$name" "helm template failed" "$out"
		else
			ok "$name"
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
