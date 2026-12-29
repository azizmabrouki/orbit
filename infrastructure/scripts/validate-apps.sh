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
# Two more checks catch what a new application can silently miss:
# - every apps/<app>/ with a go.mod is in the matrix of the go job in
#   .github/workflows/ci.yaml, or its tests would run nowhere;
# - every application whose workflow calls image.yaml has, in its
#   orbit.yaml and in every environment as rendered (env/<env>.yaml may
#   override it), the image.repository that workflow publishes to,
#   ghcr.io/<owner>/<app> (<owner> from the platform's repoURL), or the dev
#   tag would name an image that does not exist. An application without
#   manifests yet passes; one without an image workflow may use any image
#   that the policies accept (validate-policies.sh).
# A matrix or a workflow that cannot be read as expected fails.
#
# Prints one [ok] / [FAIL] line per check, keeps going after a failure, and
# exits non-zero listing every failure. Needs only Helm.
#
# Usage: validate-apps.sh
#   ORBIT_APPS_DIR  apps directory to validate instead of gitops/apps/
#                   (for testing with temporary copies). The code in apps/
#                   and the workflows are always this repository's.
#   ORBIT_RENDER_DIR  existing directory to keep the rendered manifests in, as
#                   <app>/<env>.yaml (for validate-policies.sh)
set -eu

script_dir=$(cd "$(dirname "$0")" && pwd)
repo_root=$(cd "$script_dir/../.." && pwd)
chart="$repo_root/helm/orbit-app"
apps_dir=${ORBIT_APPS_DIR:-$repo_root/gitops/apps}
platform_values="$repo_root/gitops/platform/values.yaml"
workflows="$repo_root/.github/workflows"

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

# The owner of the GHCR packages: the repository's, in lower case as image
# names must be.
owner=$(printf '%s\n' "$repo_url" | sed -n 's|^https://github\.com/\([^/]\{1,\}\)/[^/]\{1,\}$|\1|p' | tr '[:upper:]' '[:lower:]')
if [ -z "$owner" ]; then
	echo "Could not read the owner from repoURL $repo_url (expected https://github.com/<owner>/<repo>.git)." >&2
	exit 1
fi

if [ ! -d "$apps_dir" ]; then
	echo "Apps directory not found: $apps_dir" >&2
	exit 2
fi

failures=""
apps=0
# "<app>/<env> <image>" for every image of every rendered environment.
images=""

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

# yaml_keys FILE: print "<line number> <path> <value>" for every "key: value"
# line of a block-style YAML file, for example
# "35 jobs/go/strategy/matrix/app [orbit-demo, orbit-portal]". Comments and
# the quotes around a value are dropped; list items ("- ...") are skipped.
yaml_keys() {
	awk '
	{
		match($0, /^ */); i = RLENGTH
		line = substr($0, i + 1)
		if (line ~ /^[ \t]*$/ || line ~ /^#/ || line ~ /^-([ \t]|$)/) next
		if (!match(line, /^("[^"]*"|\047[^\047]*\047|[^:"\047 \t][^:]*):([ \t]|$)/)) next
		k = substr(line, 1, RLENGTH); v = substr(line, RLENGTH + 1)
		sub(/:[ \t]*$/, "", k); gsub(/^["\047]|["\047]$/, "", k)
		sub(/(^|[ \t]+)#.*$/, "", v); gsub(/^[ \t]+|[ \t]+$/, "", v)
		if (v ~ /^("[^"]*"|\047[^\047]*\047)$/) v = substr(v, 2, length(v) - 2)
		while (depth > 0 && at[depth] >= i) depth--
		path = (depth > 0) ? paths[depth] "/" k : k
		depth++; at[depth] = i; paths[depth] = path
		print NR, path, v
	}
	' "$1"
}

# go_matrix FILE: print the line number of the go job's matrix in ci.yaml,
# then its applications, one per line. Prints nothing unless the matrix is a
# one-line list of names, "app: [a, b]", without an exclude.
go_matrix() {
	yaml_keys "$1" | awk '
	$2 == "jobs/go/strategy/matrix/exclude" { bad = 1 }
	$2 == "jobs/go/strategy/matrix/app" {
		n++; nr = $1
		$1 = ""; $2 = ""; gsub(/[ \t]/, "")
		if ($0 !~ /^\[.*\]$/) { bad = 1; next }
		count = split(substr($0, 2, length($0) - 2), app, ",")
		for (j = 1; j <= count; j++) {
			gsub(/^["\047]|["\047]$/, "", app[j])
			if (app[j] !~ /^[a-z][-a-z0-9]*$/) bad = 1
		}
	}
	END {
		if (n != 1 || bad || count == 0) exit
		print nr
		for (j = 1; j <= count; j++) print app[j]
	}
	'
}

# image_apps FILE: for every job of a workflow that calls image.yaml, print
# the application it passes, or "-" if that is not a plain name.
image_apps() {
	yaml_keys "$1" | awk '
	split($2, p, "/") == 3 && p[1] == "jobs" && p[3] == "uses" &&
		$3 ~ /(^|\/)\.github\/workflows\/image\.yaml(@.*)?$/ { jobs[++n] = p[2] }
	split($2, p, "/") == 4 && p[1] == "jobs" && p[3] == "with" && p[4] == "app" {
		app[p[2]] = (NF == 3 && $3 ~ /^[a-z][-a-z0-9]*$/) ? $3 : "-"
	}
	END { for (j = 1; j <= n; j++) print (jobs[j] in app) ? app[jobs[j]] : "-" }
	'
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
			if [ -n "${ORBIT_RENDER_DIR:-}" ]; then
				mkdir -p "$ORBIT_RENDER_DIR/$app"
				printf '%s\n' "$rendered" >"$ORBIT_RENDER_DIR/$app/$env.yaml"
			fi
			images="$images$(printf '%s\n' "$rendered" | awk -v name="$name" '
				$1 == "image:" { gsub(/["\047]/, "", $2); print name, $2 }')
"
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

echo "Checking that CI tests every Go application in apps/:"

ci="$workflows/ci.yaml"
matrix=""
[ ! -f "$ci" ] || matrix=$(go_matrix "$ci")
matrix_line=$(printf '%s\n' "$matrix" | sed -n 1p)
matrix_apps=$(printf '%s\n' "$matrix" | sed 1d)
if [ -z "$matrix" ]; then
	fail "ci.yaml" "cannot read the go job's matrix, so no application's tests are known to run" \
		"Expected in .github/workflows/ci.yaml, under jobs.go.strategy.matrix, one line and no exclude: app: [<app>, <app>]"
else
	for mod in "$repo_root"/apps/*/go.mod; do
		[ -f "$mod" ] || continue
		app=${mod%/go.mod}
		app=${app##*/}
		if printf '%s\n' "$matrix_apps" | grep -qxF "$app"; then
			ok "apps/$app"
		else
			fail "apps/$app" "not in the go job's matrix, so its tests do not run" \
				"Add $app to the list in .github/workflows/ci.yaml, line $matrix_line: app: [$(printf '%s\n' "$matrix_apps" | paste -sd, - | sed 's/,/, /g')]"
		fi
	done
fi

echo "Checking that manifests name the image their workflow publishes:"

image_workflows=0
for workflow in "$workflows"/*.yaml "$workflows"/*.yml; do
	[ -f "$workflow" ] || continue
	file=${workflow##*/}
	# Every line that calls image.yaml must be one image_apps understands.
	calls=$(grep -v '^[[:space:]]*#' "$workflow" | grep -c 'uses.*\.github/workflows/image\.yaml' || true)
	[ "$calls" -gt 0 ] || continue
	image_workflows=$((image_workflows + 1))
	called=$(image_apps "$workflow")
	if [ "$(printf '%s\n' "$called" | grep -c '^[a-z]' || true)" -ne "$calls" ]; then
		fail "$file" "cannot read which application it passes to image.yaml" \
			"Expected in .github/workflows/$file, in the job that uses image.yaml, under with: app: <app>"
		continue
	fi
	for app in $called; do
		expected="ghcr.io/$owner/$app"
		manifest="$apps_dir/$app/orbit.yaml"
		if [ ! -f "$manifest" ]; then
			ok "$app ($file publishes $expected; no manifests yet)"
			continue
		fi
		found=$(yaml_keys "$manifest" | awk '$2 == "image/repository" { print $1, $3 }')
		if [ -z "$found" ]; then
			fail "$app" "cannot read image.repository in its orbit.yaml" \
				"Expected in gitops/apps/$app/orbit.yaml, under image: repository: $expected"
			continue
		elif [ "${found#* }" != "$expected" ]; then
			fail "$app" "image.repository is not the image $file publishes" \
				"Change gitops/apps/$app/orbit.yaml, line ${found%% *}: repository: ${found#* } to $expected"
			continue
		fi
		# orbit.yaml is right, so another image in a rendered environment
		# comes from its own file. One that did not render failed above.
		overrides=$(printf '%s' "$images" | awk -v app="$app" -v want="$expected:" '
			index($1, app "/") == 1 { seen[$1] = 1; if (index($2, want) == 1) good[$1] = 1 }
			END { for (name in seen) if (!(name in good)) print name }' | sort)
		[ -n "$overrides" ] || ok "$app ($expected)"
		for name in $overrides; do
			env_file="env/${name#*/}.yaml"
			line=$(yaml_keys "$apps_dir/$app/$env_file" | awk '$2 == "image/repository" { print ", line " $1; exit }')
			fail "$name" "image.repository is not the image $file publishes" \
				"Remove repository from image in gitops/apps/$app/$env_file$line: orbit.yaml already sets $expected"
		done
	done
done
if [ "$image_workflows" -eq 0 ]; then
	fail "image.yaml" "no workflow in .github/workflows/ calls it, so no image could be checked"
fi

if [ -n "$failures" ]; then
	echo "Invalid:$failures." >&2
	exit 1
fi
echo "All applications valid."
