#!/bin/sh
# Validate the Grafana dashboards in
# gitops/platform/kube-prometheus-stack/manifests/dashboards/. Grafana skips a
# broken file and shows a panel without its data source as an error, so
# neither would stop a deployment.
#
#   1. Every file is valid JSON, with a title, a uid and at least one panel.
#   2. No two files have the same uid.
#   3. Every panel, query and variable uses a provisioned data source: a type
#      and uid under "datasources:" in the component's values.yaml. A dashboard
#      exported from Grafana for sharing has ${DS_PROMETHEUS} there instead.
#   4. Every file is listed in manifests/kustomization.yaml; one that is not
#      never reaches the cluster.
#
# Prints one [ok] / [FAIL] line per file, keeps going after a failure, and
# exits non-zero listing every failure. Needs jq. Called by
# validate-platform.sh.
#
# Usage: validate-dashboards.sh
#   ORBIT_REPO_DIR  repository root to validate instead of this one (for
#                   testing with temporary copies).
set -eu

script_dir=$(cd "$(dirname "$0")" && pwd)
repo_root=${ORBIT_REPO_DIR:-$(cd "$script_dir/../.." && pwd)}
component="$repo_root/gitops/platform/kube-prometheus-stack"
dashboards="$component/manifests/dashboards"

if ! command -v jq >/dev/null 2>&1; then
	echo "jq not found: it is needed to read the dashboards." >&2
	exit 1
fi

failures=""

# fail NAME REASONS: report a failure, one reason per line.
fail() {
	printf '  [FAIL] dashboard %s:\n' "$1"
	printf '%s\n' "$2" | sed 's/^/         /'
	failures="$failures $1"
}

# The provisioned data sources, one "type/uid" per line: the items of the list
# "datasources:" inside the file datasources.yaml in values.yaml.
sources=$(awk '
	function value(s) { sub(/^[^:]*:[ \t]*/, "", s); sub(/[ \t]*(#.*)?$/, "", s); gsub(/["\047]/, "", s); return s }
	function end_item() { if (item) printf "%s/%s\n", (type == "" ? "-" : type), (uid == "" ? "-" : uid); item = 0; type = uid = "" }
	/^ *(#|$)/ { next }
	{ match($0, /^ */); indent = RLENGTH }
	in_list && indent <= list { end_item(); in_list = 0 }
	/^ *datasources\.yaml: *$/ { in_file = 1; next }
	in_file && /^ *datasources: *$/ { in_list = 1; in_file = 0; list = indent; next }
	!in_list { next }
	/^ *- / { end_item(); item = 1; key = indent + 2; sub(/- /, "  ") ; indent = key }
	indent == key && /^ *type:/ { type = value($0) }
	indent == key && /^ *uid:/ { uid = value($0) }
	END { end_item() }
' "$component/values.yaml")
if [ -z "$sources" ] || printf '%s\n' "$sources" | grep -Eq '^-/|/-$'; then
	echo "Expected data sources, each with a type and a uid, in $component/values.yaml; got: ${sources:-none}" >&2
	exit 1
fi

seen=""
found=0
for file in "$dashboards"/*.json; do
	[ -f "$file" ] || continue
	found=1
	name=${file##*/}
	if ! error=$(jq empty "$file" 2>&1); then
		fail "$name" "not valid JSON: $error"
		continue
	fi
	problems=$(jq -r --arg sources "$sources" '
		($sources | split("\n")) as $known |
		# Panels inside a collapsed row are in the row itself.
		def all_panels: .panels[]? | ., (.panels[]?);
		def source: if (.datasource | type) == "object" then "\(.datasource.type)/\(.datasource.uid)" else "\(.datasource)" end;
		def unknown: source as $s | $known | index($s) == null;
		def expected: "expected one of \($known | join(", "))";
		(if (.title // "") == "" then "no title" else empty end),
		(if (.uid // "") == "" then "no uid" else empty end),
		(if ([all_panels | select(.type != "row")] | length) == 0 then "no panels" else empty end),
		(all_panels | select(.type != "row" and .type != "text") | . as $p
			| (select(unknown) | "panel \"\($p.title)\": data source \(source), \(expected)"),
			  (.targets[]? | select(unknown) | "panel \"\($p.title)\", query \(.refId): data source \(source), \(expected)")),
		(.templating.list[]? | select(.type == "query" and unknown)
			| "variable \"\(.name)\": data source \(source), \(expected)")
	' "$file")
	uid=$(jq -r '.uid // ""' "$file")
	if [ -n "$uid" ] && printf '%s\n' "$seen" | grep -Fxq "$uid"; then
		problems="${problems:+$problems
}uid \"$uid\" is already used by another dashboard"
	fi
	seen="$seen
$uid"
	if ! grep -Eq "^ *- dashboards/$name\$" "$component/manifests/kustomization.yaml"; then
		problems="${problems:+$problems
}not listed in manifests/kustomization.yaml"
	fi
	if [ -n "$problems" ]; then
		fail "$name" "$problems"
	else
		printf '  [ok]   dashboard %s (uid %s, %s panels, data sources %s)\n' "$name" "$uid" \
			"$(jq '[.panels[] | ., (.panels[]?) | select(.type != "row")] | length' "$file")" \
			"$(jq -r '[.panels[] | ., (.panels[]?) | .targets[]?.datasource.uid] | unique | join(" and ")' "$file")"
	fi
done
if [ "$found" -eq 0 ]; then
	fail "(none)" "no *.json file in $dashboards"
fi

if [ -n "$failures" ]; then
	echo "Invalid dashboards:$failures." >&2
	exit 1
fi
