#!/bin/sh
# Validate Orbit's platform chart (gitops/platform/) and every platform
# component it renders:
#
#   1. "helm lint --strict" and "helm template" of gitops/platform, with the
#      default values (revision main) and with another revision. Every
#      rendered document must be an argoproj.io/v1alpha1 Application,
#      ApplicationSet or AppProject. A Git source from the Orbit repository (repoURL in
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
#      application's workload, because of a change in Git. So must an
#      AppProject, and a negative argocd.argoproj.io/sync-wave, so that it
#      exists before the Applications in it.
#   2. The same chart with observability.enabled=false (ADR-0009), and with
#      policy.enabled=false: exactly the Applications in OBSERVABILITY_APPS, or
#      in POLICY_APPS, are gone, and every other one is still there.
#   3. For every upstream chart source: an exact x.y.z version, and
#      "helm template" of that chart at that version with its Orbit values
#      files, so a broken values file fails. The chart comes from an HTTP
#      repository (repoURL https://...) or an OCI registry (repoURL without
#      a scheme, as Argo CD expects it).
#   4. The Argo CD projects (gitops/platform/projects/) against what uses
#      them. Every component's Application is in the project "platform", every
#      generated one in "applications", and only root in "default". Each
#      project allows the repositories, namespaces and cluster-wide kinds
#      that its Applications need: read from the rendered charts, the manifests in this repository
#      and the upstream Git sources. "applications" also allows every kind
#      that the Golden Path chart and the applications' secrets use, and the
#      two that Argo CD's resource tree needs, ReplicaSet and Pod. An
#      entry that nothing uses fails too, so that a project never allows
#      more than is needed.
#   5. The list of platform namespaces that policies leave out
#      (gitops/platform/kyverno/policies/platform-namespaces.yaml) is the
#      namespaces of the project "platform", without Kubernetes' own.
#   6. The Grafana dashboards, with validate-dashboards.sh.
#   7. Nothing in gitops/ or helm/ sets the Argo CD sync option
#      SkipDryRunOnMissingResource=true, on an Application or on a resource.
#      With it, a sync goes on without an object whose CRD does not exist yet,
#      and can then wait for ten minutes for what needs that object. Without
#      it, the sync fails at once and the retry recovers. See "The order on a
#      new cluster" in docs/deployment/bootstrap.md.
#   8. gitops/bootstrap/root.yaml still has the two revision lines that
#      bootstrap.sh substitutes.
#
# Prints one [ok] / [FAIL] line per check, keeps going after a failure, and
# exits non-zero listing every failure. Needs Helm, Git, jq, kubectl (for
# "kubectl kustomize", without a cluster), and network access to the upstream chart repositories, registries and Git repositories.
#
# Usage: validate-platform.sh
set -eu

# Any revision other than main, to catch a hard-coded main.
TEST_REVISION=validate/other-revision

# The Applications that observability.enabled in gitops/platform/values.yaml
# switches, separated by spaces. Add a component here when its
# application.yaml starts to depend on the switch.
OBSERVABILITY_APPS="kube-prometheus-stack loki alloy"

# The same for policy.enabled.
POLICY_APPS="kyverno"

# Every namespaced kind the platform's components use, as <group>/<kind>
# ("core" for the group without a name). The rendered manifests do not say
# whether a kind is namespaced or cluster-wide, so a kind that is not listed
# here counts as cluster-wide and must be in the project "platform". Add a new
# kind here only if "kubectl api-resources" says NAMESPACED true.
NAMESPACED_KINDS="
core/ConfigMap core/Pod core/Secret core/Service core/ServiceAccount
apps/DaemonSet apps/Deployment apps/StatefulSet batch/Job
gateway.networking.k8s.io/Gateway gateway.networking.k8s.io/HTTPRoute
isindir.github.com/SopsSecret
monitoring.coreos.com/PodMonitor monitoring.coreos.com/Prometheus
monitoring.coreos.com/ServiceMonitor
networking.k8s.io/NetworkPolicy
rbac.authorization.k8s.io/Role rbac.authorization.k8s.io/RoleBinding
"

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
#   APP    <name> <project, or "-"> <namespace, or "-"> <yes if it has CreateNamespace=true, or no>
#   GIT    <name> <repoURL> <targetRevision or revision, or "-" if missing> <path, or "-">
#   CHART  <name> <repoURL> <chart> <targetRevision> <releaseName> <namespace> <valueFiles, space-separated>
#   TMPL   <name> <template name, or "-"> <number of lines with a {{ ... }} expression> <sync-options annotation, or "-">
#   PROJ   <name> <sync-options annotation, or "-"> <sync-wave annotation, or "-">
# A source is any mapping with a repoURL: an item under spec.source or
# spec.sources, an ApplicationSet's Git generator (revision) or its
# template's sources. It is a chart source if it has a "chart" key,
# otherwise a Git source. TMPL is printed for ApplicationSets only, PROJ for
# AppProjects only, APP for everything else (an ApplicationSet's template).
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
			g_url[ng] = url; g_rev[ng] = rev; g_path[ng] = (path == "" ? "-" : path)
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
			if (kind == "AppProject")
				printf "PROJ\t%s\t%s\t%s\n", name, (sopts == "" ? "-" : sopts), (wave == "" ? "-" : wave)
			else
				printf "APP\t%s\t%s\t%s\t%s\n", name, (project == "" ? "-" : project), ns, (createns ? "yes" : "no")
			for (i = 1; i <= ng; i++) printf "GIT\t%s\t%s\t%s\t%s\n", name, g_url[i], g_rev[i], g_path[i]
			for (i = 1; i <= nc; i++)
				printf "CHART\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", name, c_url[i], c_chart[i], c_rev[i], c_rel[i], ns, c_files[i]
		}
		api = kind = name = ns = tname = sopts = wave = project = ""
		nc = ng = exprs = createns = 0; section = ""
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
		if (section ~ /^metadata:/ && in_ann && i == 4 && line ~ /^argocd\.argoproj\.io\/sync-wave:/) wave = val(line)
		if (section ~ /^spec:/ && (i == 2 || i == 6) && line ~ /^project:/) project = val(line)
		if (line == "- CreateNamespace=true") createns = 1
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
			url = val(line); chart = rev = rel = files = path = ""; in_files = 0
			next
		}
		if (!in_src) next
		if (i == key) {
			in_files = 0
			if (line ~ /^chart:/) chart = val(line)
			if (line ~ /^(targetRevision|revision):/) rev = val(line)
			if (line ~ /^path:/) path = val(line)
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
		$1 == "DOC" && ($3 != "argoproj.io/v1alpha1" || ($4 != "Application" && $4 != "ApplicationSet" && $4 != "AppProject")) {
			printf "%s is %s %s, not an argoproj.io/v1alpha1 Application, ApplicationSet or AppProject\n", $2, $3, $4
		}
		$1 == "PROJ" && $3 !~ /(^|,)[ \t]*Prune=false[ \t]*(,|$)/ {
			printf "AppProject %s lacks the annotation argocd.argoproj.io/sync-options: Prune=false (got \"%s\"): root would delete it, and stop every Application in it, when it leaves Git\n", $2, $3
		}
		$1 == "PROJ" && $4 !~ /^-[1-9][0-9]*$/ {
			printf "AppProject %s needs a negative argocd.argoproj.io/sync-wave (got \"%s\"): it must exist before the Applications in it\n", $2, $4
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
		ok "$label ($(printf '%s\n' "$records" | grep -c '^APP') Application(s) and ApplicationSet(s), $(printf '%s\n' "$records" | grep -c '^PROJ') project(s), $(printf '%s\n' "$records" | grep -c '^GIT') Git source(s))"
	fi
	if [ "$revision" = main ]; then
		default_records=$records
		default_rendered=$rendered
	fi
}

echo "Validating the platform in $platform:"

default_records=""
default_rendered=""

# Every component directory must hold an application.yaml or an
# applicationset.yaml.
for dir in "$platform"/*/; do
	[ -d "$dir" ] || continue
	dir=${dir%/}
	component=${dir##*/}
	case $component in templates | projects) continue ;; esac
	if [ ! -f "$dir/application.yaml" ] && [ ! -f "$dir/applicationset.yaml" ]; then
		fail "platform/$component" "no application.yaml or applicationset.yaml"
	fi
done

check_render "platform (revision main)" main
check_render "platform (revision $TEST_REVISION)" "$TEST_REVISION" --set "revision=$TEST_REVISION"

# names: the names of the Applications, ApplicationSets and AppProjects in the
# records on stdin, one per line.
names() { awk -F '\t' '$1 == "DOC" { print $2 }' | sort; }

# check_switch NAME APPS: NAME.enabled=false removes the Applications in APPS and
# nothing else.
check_switch() {
	label="platform ($1 off)"
	if ! rendered=$(helm template platform "$platform" --namespace argocd \
		--set "$1.enabled=false" 2>&1); then
		fail "$label" "helm template failed" "$rendered"
		return
	fi
	on=$(printf '%s\n' "$default_records" | names)
	off=$(printf '%s\n' "$rendered" | describe | names)
	# shellcheck disable=SC2086 # one line for each name in the list
	switched=$(printf '%s\n' $2 | sort)
	expected=$(printf '%s\n' "$on" | grep -Fvx "$switched" || true)
	missing=$(printf '%s\n' "$switched" | grep -Fvx "$on" || true)
	if [ -n "$missing" ]; then
		fail "$label" "not rendered with $1 on either" "$missing"
	elif [ "$off" != "$expected" ]; then
		fail "$label" "wrong Applications" "expected: $(printf '%s' "$expected" | tr '\n' ' ')
got:      $(printf '%s' "$off" | tr '\n' ' ')"
	else
		ok "$label (without $2, $(printf '%s\n' "$off" | grep -c .) others remain)"
	fi
}
check_switch observability "$OBSERVABILITY_APPS"
check_switch policy "$POLICY_APPS"

# What the Applications create, for the project checks: one line per resource,
# "<Application> <group>/<kind> <namespace, or ->", tab-separated.
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
: >"$work/resources"
tab=$(printf '\t')

# resources: read manifests on stdin and print "<group>/<kind> <namespace, or ->"
# for each one, and for each item of a List. The group without a name is
# printed as "core".
resources() {
	awk '
	# A List: print each item as a document of its own.
	/^---/ { list = 0; print; next }
	/^kind:[ \t]*[A-Za-z]*List[ \t]*$/ { list = 1; cut = 0; next }
	list && match($0, /^ *- /) && (!cut || RLENGTH == cut) {
		cut = RLENGTH
		print "---"
		print substr($0, cut + 1)
		next
	}
	list && cut { print substr($0, cut + 1); next }
	{ print }
	' | awk '
	function val(s) {
		sub(/^[^:]*:[ \t]*/, "", s); sub(/[ \t]+(#.*)?$/, "", s)
		gsub(/^["\047]|["\047]$/, "", s)
		return s
	}
	function end_doc() {
		if (kind != "") {
			if (api !~ /\//) api = "core/" api
			sub(/\/.*/, "", api)
			printf "%s/%s\t%s\n", api, kind, (ns == "" ? "-" : ns)
		}
		api = kind = ns = section = ""
	}
	/^---/ { end_doc(); next }
	/^[^ \t#-]/ {
		section = $0
		if (/^apiVersion:/) api = val($0)
		if (/^kind:/) kind = val($0)
	}
	section ~ /^metadata:/ && /^  namespace:/ { ns = val($0) }
	END { end_doc() }
	'
}

# Upstream charts with Orbit's values files.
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
		--namespace "$namespace" --include-crds 2>&1 >"$work/chart.yaml"); then
		fail "$name" "helm template failed" "$out"
	else
		resources <"$work/chart.yaml" | sed "s|^|$app$tab|" >>"$work/resources"
		ok "$name with $(echo "$files" | wc -w) values file(s)"
	fi
done <<EOF
$charts
EOF

# The Argo CD projects against what uses them.

# project_rules: read rendered AppProjects on stdin and print what each one
# allows, tab-separated:
#   <project> repo <repoURL>
#   <project> namespace <pattern>
#   <project> cluster <group>/<kind> [<name pattern>]   (clusterResourceWhitelist)
#   <project> kind <group>/<kind>                       (namespaceResourceWhitelist)
project_rules() {
	awk '
	function val(s) {
		sub(/^[^:]*:[ \t]*/, "", s); sub(/[ \t]+$/, "", s)
		gsub(/^["\047]|["\047]$/, "", s)
		return s
	}
	function end_item() {
		if (kind != "") printf "%s\t%s\t%s/%s%s\n", project, list, (group == "" ? "core" : group), kind, (name == "" ? "" : "\t" name)
		group = kind = name = ""
	}
	/^---/ { end_item(); in_project = 0; list = section = ""; next }
	/^[ \t]*(#|$)/ { next }
	/^kind:/ { in_project = (val($0) == "AppProject"); next }
	/^[^ ]/ { section = $0; next }
	!in_project { next }
	section ~ /^metadata:/ && /^  name:/ { project = val($0); next }
	section !~ /^spec:/ { next }
	/^  [^ -]/ {
		end_item()
		list = ""
		if (/^  sourceRepos:/) list = "repo"
		if (/^  destinations:/) list = "namespace"
		if (/^  clusterResourceWhitelist:/) list = "cluster"
		if (/^  namespaceResourceWhitelist:/) list = "kind"
		next
	}
	list == "repo" && /^    - / { s = $0; sub(/^    - /, "x: ", s); printf "%s\trepo\t%s\n", project, val(s); next }
	list == "namespace" && /^    (- |  )namespace:/ { printf "%s\tnamespace\t%s\n", project, val($0); next }
	list != "cluster" && list != "kind" { next }
	/^    - / { end_item() }
	/^    (- |  )group:/ { group = val($0) }
	/^    (- |  )kind:/ { kind = val($0) }
	/^    (- |  )name:/ { name = val($0) }
	END { end_item() }
	'
}
printf '%s\n' "$default_rendered" | project_rules >"$work/rules"

# need PROJECT TYPE VALUE NAME WHO: WHO needs VALUE from PROJECT. TYPE is a
# type of project_rules; NAME is a cluster-wide resource's name, or "-".
: >"$work/needs"
need() { printf '%s\t%s\t%s\t%s\t%s\n' "$@" >>"$work/needs"; }

# fetch_path URL REVISION PATH DIR: that path of a Git repository, into DIR.
fetch_path() {
	git init -q "$4" &&
		git -C "$4" sparse-checkout set "$3" &&
		git -C "$4" fetch -q --depth 1 --filter=blob:none "$1" "$2" &&
		git -C "$4" -c advice.detachedHead=false checkout -q FETCH_HEAD
}

label="projects"
appsets=$(printf '%s\n' "$default_records" | awk -F '\t' '$1 == "DOC" && $4 == "ApplicationSet" { print $2 }')
printf '%s\n' "$default_records" | grep "^APP$tab" >"$work/apps"
while IFS="$tab" read -r _ app project namespace create_namespace; do
	expected=platform
	if printf '%s\n' "$appsets" | grep -qxF "$app"; then expected=applications; fi
	if [ "$project" != "$expected" ]; then
		fail "$label/$app" "is in project '$project', expected '$expected'"
		continue
	fi
	printf '%s\n' "$default_records" | awk -F '\t' -v app="$app" '
		$2 == app && ($1 == "GIT" || $1 == "CHART") { print $3 }
	' | sort -u >"$work/urls"
	while read -r url; do need "$project" repo "$url" - "$app"; done <"$work/urls"

	[ "$expected" = platform ] || continue
	if [ "$namespace" = - ]; then
		fail "$label/$app" "has no destination namespace, so its project refuses it"
	else
		need "$project" namespace "$namespace" - "$app"
	fi
	if [ "$create_namespace" = yes ]; then
		need "$project" cluster core/Namespace "$namespace" "$app"
	fi
	# The manifests of its Git sources. The charts' are there already.
	printf '%s\n' "$default_records" | awk -F '\t' -v app="$app" '
		$1 == "GIT" && $2 == app && $5 != "-" { printf "%s\t%s\t%s\n", $3, $4, $5 }
	' >"$work/paths"
	while IFS="$tab" read -r url revision path; do
		dir="$repo_root"
		if [ "$url" != "$orbit_repo" ]; then
			dir="$work/git-$app"
			if ! out=$(fetch_path "$url" "$revision" "$path" "$dir" 2>&1); then
				fail "$label/$app" "could not fetch $path of $url at $revision" "$out"
				continue
			fi
		fi
		# A Kustomize directory of the Orbit repository, built as Argo CD does.
		if [ "$dir" = "$repo_root" ] && [ -f "$dir/$path/kustomization.yaml" ]; then
			if ! out=$(kubectl kustomize "$dir/$path" 2>&1 >"$work/built.yaml"); then
				fail "$label/$app" "kubectl kustomize failed in $path" "$out"
				continue
			fi
			resources <"$work/built.yaml" | sed "s|^|$app$tab|" >>"$work/resources"
			ok "$app: $path ($(grep -c '^kind:' "$work/built.yaml") manifests)"
			continue
		fi
		found=no
		for file in "$dir/$path"/*.yaml; do
			[ -f "$file" ] || continue
			[ "${file##*/}" = kustomization.yaml ] && continue
			found=yes
			resources <"$file" | sed "s|^|$app$tab|" >>"$work/resources"
		done
		[ "$found" = yes ] || fail "$label/$app" "no manifests in $path of $url"
	done <"$work/paths"
done <"$work/apps"

# What the components create: cluster-wide kinds, and namespaces that a
# manifest names itself.
sort -u "$work/resources" >"$work/created"
while IFS="$tab" read -r app kind namespace; do
	# shellcheck disable=SC2086 # one line for each kind in the list
	if ! printf '%s\n' $NAMESPACED_KINDS | grep -qxF "$kind"; then
		need platform cluster "$kind" - "$app"
	elif [ "$namespace" != - ]; then
		need platform namespace "$namespace" - "$app"
	fi
done <"$work/created"

# What the applications create: a namespace for each environment, the kinds of
# the Golden Path chart and SopsSecret (ADR-0019), whether or not one exists.
for file in "$repo_root"/gitops/apps/*/env/*.yaml; do
	[ -f "$file" ] || continue
	app=${file%/env/*}
	app=${app##*/}
	environment=$(basename "$file" .yaml)
	need applications namespace "$app-$environment" - "$app"
	need applications cluster core/Namespace "$app-$environment" "$app"
done
need applications kind isindir.github.com/SopsSecret - "an application's secrets"
# Listed only so that Argo CD shows a Deployment's pods in its resource tree.
need applications kind apps/ReplicaSet - "Argo CD's resource tree"
need applications kind core/Pod - "Argo CD's resource tree"
for file in "$repo_root"/helm/orbit-app/templates/*.yaml "$repo_root"/gitops/apps/*/secrets/*.yaml; do
	[ -f "$file" ] || continue
	kinds=$(resources <"$file" | cut -f 1 | sort -u)
	if [ -z "$kinds" ]; then
		fail "$label/applications" "could not read the kind in ${file#"$repo_root"/}"
	fi
	for kind in $kinds; do
		need applications kind "$kind" - "${file#"$repo_root"/}"
	done
done

# What root needs: the platform chart's repository, its own namespace, and the
# kinds that the chart renders. No other Application may be in "default".
root_records=$(describe <"$root")
root_project=$(printf '%s\n' "$root_records" | awk -F '\t' '$1 == "APP" { print $3 }')
if [ "$root_project" != default ]; then
	fail "$label/root" "is in project '$root_project', expected 'default': no other exists when bootstrap.sh applies it"
else
	need default repo "$(printf '%s\n' "$root_records" | awk -F '\t' '$1 == "GIT" { print $3 }')" - root
	need default namespace "$(printf '%s\n' "$root_records" | awk -F '\t' '$1 == "APP" { print $4 }')" - root
	printf '%s\n' "$default_rendered" | resources | sort -u >"$work/root"
	while IFS="$tab" read -r kind namespace; do
		need default kind "$kind" - root
		need default namespace "$namespace" - root
	done <"$work/root"
fi

# Compare. An entry of a project that nothing needs is an error too, except
# the environments' patterns: an environment may be empty for a while.
cut -f 1 "$work/needs" | sort -u >"$work/projects"
while read -r project; do
	bad=$(awk -F '\t' -v project="$project" '
		# matches: whether a value matches a pattern, where only * is special.
		function matches(value, pattern) {
			gsub(/[.+?()|{}^$\[\]\\]/, "\\\\&", pattern)
			gsub(/\*/, ".*", pattern)
			return value ~ ("^" pattern "$")
		}
		$1 != project { next }
		file == "rules" { n++; type[n] = $2; value[n] = $3; name[n] = $4; next }
		{
			ok = 0
			for (i = 1; i <= n; i++) {
				if (type[i] != $2) continue
				if ($2 == "namespace") hit = ($3 != "" && matches($3, value[i]))
				else hit = (value[i] == $3)
				if (hit && name[i] != "" && $4 != "-") hit = matches($4, name[i])
				if (hit) ok = used[i] = 1
			}
			what = $3 ($4 == "-" ? "" : " \"" $4 "\"")
			if (!ok && !seen[$2 what]++)
				printf "%s needs the %s %s, which the project does not allow\n", $5, label($2), what
		}
		function label(t) {
			return t == "repo" ? "repository" : t == "cluster" ? "cluster-wide kind" : t
		}
		END {
			if (n == 0) { print "no such project in gitops/platform/projects/"; exit }
			for (i = 1; i <= n; i++) {
				if (value[i] == "*" || value[i] == "*/*" ) { printf "allows every %s\n", label(type[i]); continue }
				if (used[i] || (project == "applications" && (type[i] == "namespace" || type[i] == "cluster" && name[i] != ""))) continue
				printf "allows the %s %s, which nothing uses: remove it\n", label(type[i]), value[i]
			}
		}
	' file=rules "$work/rules" file=needs "$work/needs")
	if [ -n "$bad" ]; then
		fail "$label/$project" "does not match what uses it" "$bad"
	else
		ok "project $project ($(awk -F '\t' -v p="$project" '$1 == p' "$work/rules" | wc -l) entries, none missing or unused)"
	fi
done <"$work/projects"

# The namespaces that policies leave out: a component's new namespace must be
# added there, and nothing else may be.
list="$platform/kyverno/policies/platform-namespaces.yaml"
listed=$(sed -n 's/^      - \([a-z0-9-]*\)$/\1/p' "$list" | sort)
expected=$(awk -F '\t' '$1 == "platform" && $2 == "namespace" && $3 !~ /^kube-/ { print $3 }' "$work/rules" | sort)
if [ -n "$listed" ] && [ "$listed" = "$expected" ]; then
	ok "platform namespaces for policies ($(printf '%s\n' "$listed" | wc -l), as in project platform)"
else
	fail "platform-namespaces" "is not the list of namespaces in project platform" "listed: $(printf '%s' "$listed" | tr '\n' ' ')
expected: $(printf '%s' "$expected" | tr '\n' ' ')"
fi

if ! "$script_dir/validate-dashboards.sh"; then
	failures="$failures dashboards"
fi

# A sync must not go on without an object whose kind is missing. Only what
# follows a "#" on a line may name the option: a Helm block comment or a README
# in these directories that names it fails too. Only grep's status 1 (nothing
# found) is a pass; any other one means that it could not read everything.
status=0
found=$(grep -rnE '^[^#]*SkipDryRunOnMissingResource=true' "$repo_root/gitops" "$repo_root/helm" 2>&1) || status=$?
if [ "$status" -eq 1 ]; then
	ok "missing kinds (no sync goes on without them)"
elif [ "$status" -ne 0 ]; then
	fail "missing kinds" "grep could not search gitops/ and helm/ (exit status $status)" "$found"
else
	fail "missing kinds" "remove SkipDryRunOnMissingResource=true: a sync on a new cluster would wait for what the skipped object provides, instead of failing at once and trying again" "$found"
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
