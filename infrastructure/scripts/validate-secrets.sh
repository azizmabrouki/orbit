#!/bin/sh
# Check that no secret reaches Git unencrypted (ADR-0006, ADR-0018). Needs
# no key and no sops: it reads the files as text.
#
#   1. .sops.yaml names the age recipient(s) secrets are encrypted to.
#   2. Every *.enc.yaml file in the repository is a SOPS document: a sops
#      block with a mac, and age recipients equal to those in .sops.yaml.
#   3. Every value under secretTemplates in a *.enc.yaml file is ciphertext
#      (ENC[...]), and so is every comment there: with the .sops.yaml rule
#      (encrypted_suffix: Templates), sops encrypts the whole list. A
#      trailing comment on a line there ("key: ENC[...] # note") is
#      plaintext: sops never writes one, so it is a hand edit and fails.
#   4. Under gitops/, a file that holds "kind: SopsSecret" is named
#      *.enc.yaml, and no file holds "kind: Secret": Secrets are created in
#      the cluster by sops-secrets-operator, never committed.
#   5. Application secrets (ADR-0019): gitops/apps/<app>/secrets/ holds
#      only <env>.enc.yaml files, each for an environment the application
#      has (gitops/apps/<app>/env/<env>.yaml). Each is a SopsSecret named
#      <app>-secrets, without metadata.namespace (the Application's
#      destination sets it), with exactly one secretTemplates item. That
#      item's name is ciphertext, so it cannot be read without the key:
#      its length must be that of "<app>-secrets" (AES-GCM keeps the
#      length), which catches most mistakes; a wrong name of the same
#      length shows at deploy, as a pod that cannot find its Secret.
#      Whether every key in orbit.yaml's secrets.keys is in each
#      environment's file is checked by validate-apps.sh, which renders
#      the keys with the chart.
#
# A failure names the file, the line and the key, never the value, since
# the value may be a plaintext secret.
#
# Prints one [ok] / [FAIL] line per check, keeps going after a failure, and
# exits non-zero listing every failure. See docs/deployment/secrets.md.
#
# Usage: validate-secrets.sh
#   ORBIT_REPO_DIR  repository root to validate instead of this one (for
#                   testing with temporary copies).
set -eu

script_dir=$(cd "$(dirname "$0")" && pwd)
repo_root=${ORBIT_REPO_DIR:-$(cd "$script_dir/../.." && pwd)}
sops_config="$repo_root/.sops.yaml"
gitops="$repo_root/gitops"

failures=""

ok() { printf '  [ok]   %s\n' "$1"; }

# fail NAME REASON [DETAILS]: report a failure and show the details, indented.
fail() {
	printf '  [FAIL] %s: %s\n' "$1" "$2"
	if [ -n "${3:-}" ]; then
		printf '%s\n' "$3" | sed 's/^/         /'
	fi
	failures="$failures $1"
}

# rel PATH: PATH relative to the repository root.
rel() { printf '%s\n' "${1#"$repo_root"/}"; }

echo "Validating secrets in $repo_root:"

# 1. The recipient(s) in .sops.yaml: the "age:" value of its one creation
# rule, a comma-separated list of age1... public keys.
expected=""
if [ ! -f "$sops_config" ]; then
	fail ".sops.yaml" "not found"
else
	age_lines=$(grep -Ec '^[[:space:]]*(-[[:space:]]+)?age:' "$sops_config" || true)
	expected=$(sed -n 's/^[[:space:]]*\(-[[:space:]]*\)\{0,1\}age:[[:space:]]*//p' "$sops_config" |
		tr -d "\"'" | tr ',' '\n' | sed 's/^[[:space:]]*//; s/[[:space:]]*$//; /^$/d' | sort -u)
	if [ "$age_lines" -ne 1 ] || [ -z "$expected" ]; then
		fail ".sops.yaml" "expected exactly one 'age:' line with the recipient(s)"
		expected=""
	elif printf '%s\n' "$expected" | grep -Evq '^age1[0-9a-z]+$'; then
		fail ".sops.yaml" "an age recipient is not an age1... public key"
		expected=""
	else
		ok ".sops.yaml ($(printf '%s\n' "$expected" | wc -l | tr -d ' ') age recipient(s))"
	fi
fi

# inspect FILE: print one tab-separated record per fact of a SOPS YAML file:
#   SOPS       a top-level "sops:" block exists
#   MAC        <value of sops.mac>
#   RECIPIENT  <recipient of a sops.age item>
#   PLAIN      <line> <key, or "-" for a list item or a comment>
#              a value or comment under secretTemplates that is not ENC[...]
#   COMMENT    <line> <key, or "-" for a list item>
#              a trailing comment after a key or value under secretTemplates
#   TEMPLATES  a secretTemplates key exists
#   ITEM       an item of the secretTemplates list
#   TNAME      <value of an item's name>
#   KIND       <value of the top-level kind>
#   MNAME      <value of metadata.name>
#   MNS        metadata.namespace exists
# secretTemplates may be at any depth (spec.secretTemplates). Its section
# is every following line indented deeper, or at the same indentation and
# starting with "- " (a list written without extra indentation).
inspect() {
	awk '
	function ind(s) { match(s, /^ */); return RLENGTH }
	BEGIN { OFS = "\t" }
	{
		i = ind($0)
		line = substr($0, i + 1)
		blank = (line ~ /^[ \t]*$/)
		if (in_t && !blank && (i < t_ind || (i == t_ind && line !~ /^- /))) in_t = 0
		if (i == 0 && !blank && line !~ /^#/) {
			in_sops = (line ~ /^sops:[ \t]*$/)
			if (in_sops) print "SOPS"
			sops_child = -1
			in_age = 0
			in_meta = (line ~ /^metadata:[ \t]*$/)
			meta_child = -1
			if (line ~ /^kind:/) {
				v = line; sub(/^kind:[ \t]*/, "", v); sub(/[ \t]+(#.*)?$/, "", v)
				gsub(/^["\047]|["\047]$/, "", v)
				print "KIND", v
			}
		}
		if (in_meta && i > 0 && !blank && line !~ /^#/) {
			if (meta_child < 0) meta_child = i
			if (i == meta_child && line ~ /^namespace:/) print "MNS"
			if (i == meta_child && line ~ /^name:/) {
				v = line; sub(/^name:[ \t]*/, "", v); sub(/[ \t]+(#.*)?$/, "", v)
				gsub(/^["\047]|["\047]$/, "", v)
				print "MNAME", v
			}
		}
		if (in_t) {
			if (blank) next
			if (line ~ /^#/) {
				if (line !~ /^#ENC\[.*\][ \t]*$/) print "PLAIN", NR, "-"
				next
			}
			# Items of the list, and the name of each: on the item line
			# ("- name: ...") or a key of the item.
			if (item_ind < 0 && line ~ /^- /) item_ind = i
			if (i == item_ind && line ~ /^- /) {
				print "ITEM"
				if (line ~ /^- name:/) {
					v = line; sub(/^- name:[ \t]*/, "", v); sub(/[ \t]+$/, "", v)
					print "TNAME", v
				}
			} else if (item_ind >= 0 && i == item_ind + 2 && line ~ /^name:/) {
				v = line; sub(/^name:[ \t]*/, "", v); sub(/[ \t]+$/, "", v)
				print "TNAME", v
			}
			# Strip list markers ("- ", "- - ").
			while (line ~ /^-([ \t]|$)/) sub(/^-[ \t]*/, "", line)
			if (line == "") next
			if (match(line, /^("[^"]*"|\047[^\047]*\047|[^:"\047 \t][^:]*):([ \t]|$)/)) {
				key = substr(line, 1, RLENGTH)
				value = substr(line, RLENGTH + 1)
				sub(/:[ \t]*$/, "", key)
				sub(/^[ \t]+/, "", value)
				# A key that opens a mapping or a list has no value, but
				# may not carry a comment either.
				if (value == "") next
				if (value ~ /^#/) { print "COMMENT", NR, key; next }
			} else {
				key = "-"
				value = line
			}
			sub(/[ \t]+$/, "", value)
			if (value ~ /^ENC\[[^]]*\][ \t]+#/) print "COMMENT", NR, key
			else if (value !~ /^ENC\[[^]]*\]$/) print "PLAIN", NR, key
			next
		}
		if (!blank && line ~ /^(- )?secretTemplates:/) {
			print "TEMPLATES"
			in_t = 1
			t_ind = i
			item_ind = -1
			next
		}
		if (in_sops && i > 0 && !blank) {
			if (sops_child < 0) sops_child = i
			if (i == sops_child) {
				in_age = (line ~ /^age:/)
				if (line ~ /^mac:/) {
					v = line; sub(/^mac:[ \t]*/, "", v); print "MAC", v
				}
			} else if (in_age && match(line, /^(- )?recipient:/)) {
				v = substr(line, RLENGTH + 1); sub(/^[ \t]+/, "", v); sub(/[ \t]+$/, "", v)
				gsub(/^["\047]|["\047]$/, "", v)
				print "RECIPIENT", v
			}
		}
	}
	' "$1"
}

tab=$(printf '\t')

# app_secret_problems FILE RECORDS: for an application's secret file,
# gitops/apps/<app>/secrets/<env>.enc.yaml, print what breaks check 5 (one
# line each), given the file's inspect records. Prints nothing for any
# other file.
app_secret_problems() {
	case $1 in
	"$gitops"/apps/*/secrets/*.enc.yaml) ;;
	*) return 0 ;;
	esac
	app_dir=${1%/secrets/*}
	app=${app_dir##*/}
	env=${1##*/}
	env=${env%.enc.yaml}
	want="$app-secrets"
	case $1 in
	"$gitops/apps/$app/secrets/$env.enc.yaml") ;;
	*)
		echo "not directly in gitops/apps/<app>/secrets/"
		return 0
		;;
	esac
	if [ ! -f "$app_dir/env/$env.yaml" ]; then
		echo "no environment $env: gitops/apps/$app/env/$env.yaml does not exist"
	fi
	kind=$(printf '%s\n' "$2" | sed -n "s/^KIND$tab//p")
	if [ "$kind" != SopsSecret ]; then
		echo "kind is \"$kind\", expected SopsSecret"
	fi
	mname=$(printf '%s\n' "$2" | sed -n "s/^MNAME$tab//p")
	if [ "$mname" != "$want" ]; then
		echo "metadata.name is \"$mname\", expected $want"
	fi
	if printf '%s\n' "$2" | grep -qx 'MNS'; then
		echo "metadata.namespace is set: remove it, the Application's destination sets the namespace"
	fi
	items=$(printf '%s\n' "$2" | grep -cx 'ITEM' || true)
	if [ "$items" -ne 1 ]; then
		echo "secretTemplates has $items items, expected exactly one (named $want)"
	else
		tname=$(printf '%s\n' "$2" | sed -n "s/^TNAME$tab//p")
		# The ciphertext of ENC[AES256_GCM,data:<base64>,...] is as long as
		# the plaintext.
		data=$(printf '%s\n' "$tname" | sed -n 's/^ENC\[AES256_GCM,data:\([A-Za-z0-9+\/=]*\),.*\]$/\1/p')
		if [ -z "$data" ]; then
			echo "the secretTemplates item has no encrypted name, expected $want"
		else
			length=$(printf '%s' "$data" | awk '{ n = length($0); p = 0; while (substr($0, n - p, 1) == "=") p++; print n / 4 * 3 - p }')
			if [ "$length" -ne "${#want}" ]; then
				echo "the secretTemplates item's name has $length characters, expected $want (${#want}): it cannot be read without the key, only its length"
			fi
		fi
	fi
}

# 2, 3 and 5. Every *.enc.yaml file in the repository.
enc_files=$(find "$repo_root" -path "$repo_root/.git" -prune -o -type f -name '*.enc.yaml' -print | sort)
while IFS= read -r file; do
	[ -n "$file" ] || continue
	name=$(rel "$file")
	records=$(inspect "$file")
	problems=""
	if ! printf '%s\n' "$records" | grep -qx 'SOPS'; then
		problems="no top-level sops block: the file is not encrypted (run: sops encrypt -i $name)"
	else
		mac=$(printf '%s\n' "$records" | sed -n "s/^MAC$tab//p")
		if ! printf '%s\n' "$mac" | grep -Eq '^ENC\[AES256_GCM,[^]]*\]$'; then
			problems="sops block has no mac (ENC[AES256_GCM,...])"
		fi
		found=$(printf '%s\n' "$records" | sed -n "s/^RECIPIENT$tab//p" | sort -u)
		if [ -z "$found" ]; then
			problems="${problems:+$problems
}sops block has no age recipient"
		elif [ -n "$expected" ] && [ "$found" != "$expected" ]; then
			problems="${problems:+$problems
}age recipients differ from .sops.yaml (run: sops updatekeys $name). Recipients in the file:
$(printf '%s\n' "$found" | sed 's/^/  /')"
		fi
	fi
	if ! printf '%s\n' "$records" | grep -qx 'TEMPLATES'; then
		problems="${problems:+$problems
}no secretTemplates: not a SopsSecret"
	fi
	plain=$(printf '%s\n' "$records" | awk -F '\t' '
	$1 == "PLAIN" {
		if ($3 == "-") printf "line %s: a value or comment under secretTemplates is not encrypted\n", $2
		else printf "line %s: %s is not encrypted (ENC[...])\n", $2, $3
	}
	$1 == "COMMENT" {
		if ($3 == "-") printf "line %s: plaintext trailing comment under secretTemplates (remove it; sops encrypts comments on their own line)\n", $2
		else printf "line %s: plaintext trailing comment after %s (remove it; sops encrypts comments on their own line)\n", $2, $3
	}')
	if [ -n "$plain" ]; then
		problems="${problems:+$problems
}$plain"
	fi
	app_problems=$(app_secret_problems "$file" "$records")
	if [ -n "$app_problems" ]; then
		problems="${problems:+$problems
}$app_problems"
	fi
	if [ -n "$problems" ]; then
		fail "$name" "not a valid encrypted SopsSecret" "$problems"
	else
		case $file in
		"$gitops"/apps/*/secrets/*.enc.yaml)
			ok "$name (encrypted, secretTemplates all ENC[...], recipients match .sops.yaml; one SopsSecret for an existing environment)"
			;;
		*) ok "$name (encrypted, secretTemplates all ENC[...], recipients match .sops.yaml)" ;;
		esac
	fi
done <<EOF
$enc_files
EOF
if [ -z "$enc_files" ]; then
	ok "no *.enc.yaml files"
fi

# 4. Under gitops/: SopsSecret only in *.enc.yaml, never a plain Secret.
kind_re='^[[:space:]]*(-[[:space:]]+)?kind:[[:space:]]*["'"'"']?%s["'"'"']?[[:space:]]*(#.*)?$'
# shellcheck disable=SC2059 # the format is the pattern above
secret_re=$(printf "$kind_re" Secret)
# shellcheck disable=SC2059
sopssecret_re=$(printf "$kind_re" SopsSecret)
bad=""
if [ -d "$gitops" ]; then
	gitops_files=$(find "$gitops" -type f | sort)
	while IFS= read -r file; do
		[ -n "$file" ] || continue
		name=$(rel "$file")
		lines=$(grep -nE "$secret_re" "$file" | cut -d: -f1 | tr '\n' ' ' || true)
		if [ -n "$lines" ]; then
			bad="${bad:+$bad
}$name: kind: Secret at line(s) ${lines% }: commit a SopsSecret (*.enc.yaml) instead"
		fi
		case $file in
		*.enc.yaml) ;;
		*)
			if grep -qE "$sopssecret_re" "$file"; then
				bad="${bad:+$bad
}$name: holds kind: SopsSecret but is not named *.enc.yaml, so .sops.yaml does not encrypt it"
			fi
			;;
		esac
	done <<EOF
$gitops_files
EOF
fi
if [ -n "$bad" ]; then
	fail "gitops/" "plain Secret or misnamed SopsSecret" "$bad"
else
	ok "gitops/ (no kind: Secret; every SopsSecret is in a *.enc.yaml file)"
fi

# 5. An application's secrets/ holds only its encrypted secret files: a
# plaintext copy left next to them fails here, whatever it holds.
stray=""
if [ -d "$gitops/apps" ]; then
	stray=$(find "$gitops/apps" -mindepth 2 -path "$gitops/apps/*/secrets/*" \
		\( -type d -o ! -name '*.enc.yaml' \) -print | sort)
fi
if [ -n "$stray" ]; then
	fail "gitops/apps/*/secrets/" "only <env>.enc.yaml files belong here" \
		"$(printf '%s\n' "$stray" | while IFS= read -r f; do rel "$f"; done)"
else
	ok "gitops/apps/*/secrets/ (only *.enc.yaml files)"
fi

if [ -n "$failures" ]; then
	echo "Invalid:$failures." >&2
	exit 1
fi
echo "Secrets valid."
