#!/bin/sh
# Validate Orbit's platform chart (gitops/platform/) and every platform
# component it renders:
#
#   1. "helm lint --strict" and "helm template" of gitops/platform, with the
#      default values (revision main) and with another revision. Every
#      rendered document must be an argoproj.io/v1alpha1 Application or
#      ApplicationSet. A Git source from the Orbit repository (repoURL in
#      gitops/platform/values.yaml) must use the rendered revision, so a
#      literal "main" left in a component's application.yaml fails; this
#      includes an ApplicationSet's Git generator and its template's sources.
#      Any other Git source must be pinned to an exact release tag (vX.Y.Z or
#      X.Y.Z) or a full 40-character commit, never a branch (ADR-0015). An
#      ApplicationSet must still contain Go-template expressions after Helm's
#      tpl, and its template's name must be one, which proves the escaping
#      in its file (see gitops/platform/apps/applicationset.yaml). It must
#      also carry the annotation argocd.argoproj.io/sync-options with
#      Prune=false, so that root never deletes it, and with it every
#      application's workload, because of a change in Git.
#   2. The same chart with observability.enabled=false (ADR-0009): exactly
#      the Applications in OBSERVABILITY_APPS are gone, and every other one
#      is still there.
#   3. For every upstream chart source: an exact x.y.z version, and
#      "helm template" of that chart at that version with its Orbit values
#      files, so a broken values file fails. The chart comes from an HTTP
#      repository (repoURL https://...) or an OCI registry (repoURL without
#      a scheme, as Argo CD expects it).
#   4. The Grafana dashboards, with validate-dashboards.sh.
#   5. gitops/bootstrap/root.yaml still has the two revision lines that
#      bootstrap.sh substitutes.
#
# Prints one [ok] / [FAIL] line per check, keeps going after a failure, and
# exits non-zero listing every failure. Needs Helm, jq, and network access to
# the upstream chart repositories and registries.
#
# Usage: validate-platform.sh
set -eu

# Any revision other than main, to catch a hard-coded main.
TEST_REVISION=validate/other-revision

# The Applications that observability.enabled in gitops/platform/values.yaml
# switches, separated by spaces. Add a component here when its
# application.yaml starts to depend on the switch.
OBSERVABILITY_APPS="kube-prometheus-stack loki alloy"

script_dir=$(cd "$(dirname "$0")" && pwd)
repo_root=$(cd "$script_dir/../.." && pwd)
platform="$repo_root/gitops/platform"
root="$repo_root/gitops/bootstrap/root.yaml"

# The Orbit repository, as every component Application renders it.
orbit_repo=$(sed -n 's/^repoURL:[[:space:]]*"\{0,1\}\([^"[:space:]]*\)"\{0,1\}[[:space:]]*$/\1/p' "$platform/values.yaml")
if [ -z "$orbit_repo" ]; then
	echo "Could not read repoURL from $platform/values.yaml." >&2
	exit 1
fi

"$script_dir/check-prereqs.sh" helm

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

# describe: read rendered Applications and ApplicationSets on stdin and
# print one tab-separated record per fact, for the checks below:
#   DOC    <name> <apiVersion> <kind>
#   GIT    <name> <repoURL> <targetRevision or revision, or "-" if missing>
#   CHART  <name> <repoURL> <chart> <targetRevision> <releaseName> <namespace> <valueFiles, space-separated>
#   TMPL   <name> <template name, or "-"> <number of lines with a {{ ... }} expression> <sync-options annotation, or "-">
# A source is any mapping with a repoURL: an item under spec.source or
# spec.sources, an ApplicationSet's Git generator (revision) or its
# template's sources. It is a chart source if it has a "chart" key,
# otherwise a Git source. TMPL is printed for ApplicationSets only.
describe() {
	awk '
	function ind(s) { match(s, /^ */); return RLENGTH }
	function val(s) {
		sub(/^[^:]*:[ \t]*/, "", s); sub(/[ \t]+$/, "", s)
		gsub(/^["\047]|["\047]$/, "", s)
		return s
	}
	function end_source() {
		if (!in_src) return
		if (rev == "") rev = "-"
		if (chart != "") {
			nc++
			c_url[nc] = url; c_chart[nc] = chart; c_rev[nc] = rev
			c_rel[nc] = (rel == "" ? "-" : rel); c_files[nc] = files
		} else {
			ng++
			g_url[ng] = url; g_rev[ng] = rev
		}
		in_src = 0
	}
	# Sources may come before the destination, so print at the end.
	function end_doc(   i) {
		end_source()
		if (name == "") name = "-"
		if (ns == "") ns = "-"
		if (api != "" || kind != "") {
			printf "DOC\t%s\t%s\t%s\n", name, api, kind
			if (kind == "ApplicationSet")
				printf "TMPL\t%s\t%s\t%d\t%s\n", name, (tname == "" ? "-" : tname), exprs, (sopts == "" ? "-" : sopts)
			for (i = 1; i <= ng; i++) printf "GIT\t%s\t%s\t%s\n", name, g_url[i], g_rev[i]
			for (i = 1; i <= nc; i++)
				printf "CHART\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", name, c_url[i], c_chart[i], c_rev[i], c_rel[i], ns, c_files[i]
		}
		api = kind = name = ns = tname = sopts = ""; nc = ng = exprs = 0; section = ""
		in_tmpl = in_tmeta = in_ann = 0
	}
	/^---/ { end_doc(); next }
	/^[ \t]*(#|$)/ { next }
	{
		i = ind($0)
		line = substr($0, i + 1)
		if (line ~ /\{\{.*\}\}/) exprs++
		# Leave the current source at a shallower line or a new list item.
		if (in_src && (i < key || (i == key - 2 && line ~ /^- /))) end_source()
		if (i == 0) {
			section = line
			if (line ~ /^apiVersion:/) api = val(line)
			if (line ~ /^kind:/) kind = val(line)
			next
		}
		if (section ~ /^metadata:/ && i == 2 && line ~ /^name:/) name = val(line)
		# metadata.annotations: Argo CD sync options on the resource itself.
		if (section ~ /^metadata:/ && i == 2) in_ann = (line ~ /^annotations:/)
		if (section ~ /^metadata:/ && in_ann && i == 4 && line ~ /^argocd\.argoproj\.io\/sync-options:/) sopts = val(line)
		# The name in an ApplicationSet template: spec.template.metadata.name.
		if (section ~ /^spec:/) {
			if (i == 2) in_tmpl = (line ~ /^template:/)
			if (in_tmpl && i == 4) in_tmeta = (line ~ /^metadata:/)
			if (in_tmpl && in_tmeta && i == 6 && line ~ /^name:/) tname = val(line)
		}
		if (line ~ /^destination:/) in_dest = 1
		else if (in_dest && i <= 2) in_dest = 0
		if (in_dest && line ~ /^namespace:/) ns = val(line)
		if (line ~ /^(- )?repoURL:/) {
			in_src = 1
			key = i + (line ~ /^- / ? 2 : 0)
			sub(/^- /, "", line)
			url = val(line); chart = rev = rel = files = ""; in_files = 0
			next
		}
		if (!in_src) next
		if (i == key) {
			in_files = 0
			if (line ~ /^chart:/) chart = val(line)
			if (line ~ /^(targetRevision|revision):/) rev = val(line)
		}
		if (line ~ /^releaseName:/) rel = val(line)
		if (line ~ /^valueFiles:/) { in_files = 1; vf = i; next }
		if (in_files && i >= vf && line ~ /^- /) {
			f = substr(line, 3); gsub(/^["\047]|["\047]$/, "", f)
			files = (files == "" ? f : files " " f)
		} else if (in_files && i <= vf) in_files = 0
	}
	END { end_doc() }
	'
}

# check_render LABEL REVISION [HELM_ARGS...]: lint and render the platform
# chart, then check every document and Git source. Keeps the records of
# the default render for the chart checks.
check_render() {
	label=$1
	revision=$2
	shift 2
	if ! out=$(helm lint --strict "$platform" "$@" 2>&1); then
		fail "$label" "helm lint failed" "$out"
		return
	fi
	if ! rendered=$(helm template platform "$platform" --namespace argocd "$@" 2>&1); then
		fail "$label" "helm template failed" "$rendered"
		return
	fi
	records=$(printf '%s\n' "$rendered" | describe)
	bad=$(printf '%s\n' "$records" | awk -F '\t' -v rev="$revision" -v orbit="$orbit_repo" '
		$1 == "DOC" { docs++ }
		$1 == "DOC" && ($3 != "argoproj.io/v1alpha1" || ($4 != "Application" && $4 != "ApplicationSet")) {
			printf "%s is %s %s, not an argoproj.io/v1alpha1 Application or ApplicationSet\n", $2, $3, $4
		}
		$1 == "TMPL" && $4 == 0 {
			printf "ApplicationSet %s has no Go-template expression left after tpl: escape them with {{`{{ ... }}`}}\n", $2
		}
		$1 == "TMPL" && $3 !~ /\{\{.*\}\}/ {
			printf "ApplicationSet %s has template name \"%s\", expected a Go-template expression\n", $2, $3
		}
		$1 == "TMPL" && $5 !~ /(^|,)[ \t]*Prune=false[ \t]*(,|$)/ {
			printf "ApplicationSet %s lacks the annotation argocd.argoproj.io/sync-options: Prune=false (got \"%s\"): root would delete it, and every workload, when it leaves Git\n", $2, $5
		}
		$1 == "GIT" && $3 == orbit && $4 != rev {
			printf "%s has an Orbit Git source at revision \"%s\", expected \"%s\"\n", $2, $4, rev
		}
		$1 == "GIT" && $3 != orbit && $4 !~ /^v?[0-9]+\.[0-9]+\.[0-9]+$/ && $4 !~ /^[0-9a-f]+$/ {
			printf "%s has a Git source %s at \"%s\": pin an exact tag (vX.Y.Z) or a full commit, never a branch\n", $2, $3, $4
		}
		$1 == "GIT" && $3 != orbit && $4 ~ /^[0-9a-f]+$/ && length($4) != 40 {
			printf "%s has a Git source %s at \"%s\": a commit must be the full 40 characters\n", $2, $3, $4
		}
		END { if (docs == 0) print "no Applications rendered" }
	')
	if [ -n "$bad" ]; then
		fail "$label" "wrong output" "$bad"
	else
		ok "$label ($(printf '%s\n' "$records" | grep -c '^DOC') Application(s) and ApplicationSet(s), $(printf '%s\n' "$records" | grep -c '^GIT') Git source(s))"
	fi
	if [ "$revision" = main ]; then
		default_records=$records
	fi
}

echo "Validating the platform in $platform:"

default_records=""

# Every component directory must hold an application.yaml or an
# applicationset.yaml.
for dir in "$platform"/*/; do
	[ -d "$dir" ] || continue
	dir=${dir%/}
	component=${dir##*/}
	[ "$component" = templates ] && continue
	if [ ! -f "$dir/application.yaml" ] && [ ! -f "$dir/applicationset.yaml" ]; then
		fail "platform/$component" "no application.yaml or applicationset.yaml"
	fi
done

check_render "platform (revision main)" main
check_render "platform (revision $TEST_REVISION)" "$TEST_REVISION" --set "revision=$TEST_REVISION"

# names: the names of the Applications and ApplicationSets in the records on
# stdin, one per line.
names() { awk -F '\t' '$1 == "DOC" { print $2 }' | sort; }

# The observability switch: off removes its Applications and nothing else.
label="platform (observability off)"
if ! rendered=$(helm template platform "$platform" --namespace argocd \
	--set observability.enabled=false 2>&1); then
	fail "$label" "helm template failed" "$rendered"
else
	on=$(printf '%s\n' "$default_records" | names)
	off=$(printf '%s\n' "$rendered" | describe | names)
	# shellcheck disable=SC2086 # one line for each name in the list
	switched=$(printf '%s\n' $OBSERVABILITY_APPS | sort)
	expected=$(printf '%s\n' "$on" | grep -Fvx "$switched" || true)
	missing=$(printf '%s\n' "$switched" | grep -Fvx "$on" || true)
	if [ -n "$missing" ]; then
		fail "$label" "not rendered with observability on either" "$missing"
	elif [ "$off" != "$expected" ]; then
		fail "$label" "wrong Applications" "expected: $(printf '%s' "$expected" | tr '\n' ' ')
got:      $(printf '%s' "$off" | tr '\n' ' ')"
	else
		ok "$label (without $OBSERVABILITY_APPS, $(printf '%s\n' "$off" | grep -c .) others remain)"
	fi
fi

# Upstream charts with Orbit's values files.
tab=$(printf '\t')
charts=$(printf '%s\n' "$default_records" | grep "^CHART$tab" || true)
while IFS="$tab" read -r _ app url chart version release namespace files; do
	[ -n "$app" ] || continue
	name="$app: $chart $version"
	if ! printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$'; then
		fail "$name" "chart version must be an exact x.y.z (ADR-0015)"
		continue
	fi
	[ "$release" = - ] && release=$app
	[ "$namespace" = - ] && namespace=default
	set --
	missing=""
	for file in $files; do
		case $file in
		\$values/*)
			path="$repo_root/${file#\$values/}"
			if [ -f "$path" ]; then
				set -- "$@" -f "$path"
			else
				missing="$missing $file"
			fi
			;;
		*) missing="$missing $file (not a \$values/ path)" ;;
		esac
	done
	# Where Helm finds the chart: --repo works for HTTP repositories only.
	case $url in
	oci://*)
		fail "$name" "repoURL $url: Argo CD expects an OCI registry without oci://"
		continue
		;;
	*://*) set -- "$chart" --repo "$url" "$@" ;;
	*) set -- "oci://$url/$chart" "$@" ;;
	esac
	if [ -n "$missing" ]; then
		fail "$name" "values files not found:$missing"
	elif ! out=$(helm template "$release" "$@" --version "$version" \
		--namespace "$namespace" 2>&1 >/dev/null); then
		fail "$name" "helm template failed" "$out"
	else
		ok "$name with $(echo "$files" | wc -w) values file(s)"
	fi
done <<EOF
$charts
EOF

if ! "$script_dir/validate-dashboards.sh"; then
	failures="$failures dashboards"
fi

# bootstrap.sh substitutes these two lines with the requested revision.
if [ "$(grep -Ec '^[[:space:]]*(targetRevision|revision): main$' "$root")" -eq 2 ]; then
	ok "bootstrap/root.yaml (revision lines for bootstrap.sh)"
else
	fail "bootstrap/root.yaml" "expected exactly 'targetRevision: main' and 'revision: main'"
fi

if [ -n "$failures" ]; then
	echo "Invalid:$failures." >&2
	exit 1
fi
echo "Platform valid."
