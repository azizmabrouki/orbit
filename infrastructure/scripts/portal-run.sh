#!/bin/sh
# Build the developer portal and serve it on this machine, reading the
# applications of this checkout. Needs Go and Node.js, no cluster. Stop it
# with Ctrl+C. See apps/orbit-portal/README.md.
#
# Usage: portal-run.sh
#   PORT            port to listen on, on 127.0.0.1 (default 8080).
#   ORBIT_REPO_DIR  repository root to read the applications from, instead of
#                   this one.
set -eu

script_dir=$(cd "$(dirname "$0")" && pwd)
repo_root=$(cd "$script_dir/../.." && pwd)
export ORBIT_REPO_DIR="${ORBIT_REPO_DIR:-$repo_root}"

cd "$repo_root/apps/orbit-portal/web"
npm ci --ignore-scripts --no-audit --no-fund
npm run build

cd ..
exec go run .
