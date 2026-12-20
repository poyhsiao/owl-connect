#!/usr/bin/env bash
# Generate one provider's catalog metadata from _reference without writing _reference.
#
# Usage: scripts/catalog-metadata.sh <service> <output.json>
#   scripts/catalog-metadata.sh accuweather /tmp/catalog-metadata/accuweather.json
set -euo pipefail

if [[ $# -ne 2 ]]; then
  echo "Usage: $0 <service> <output.json>" >&2
  exit 2
fi

service=$1
output=$2
if [[ ! $service =~ ^[a-z0-9_-]+$ ]]; then
  echo "invalid service name: $service (expected lowercase letters, digits, underscores, hyphens)" >&2
  exit 2
fi

repo_root=$(git -C "$(dirname "$0")" rev-parse --show-toplevel)
reference="$repo_root/_reference"
if [[ ! -d "$reference/src/providers/$service" || ! -f "$reference/scripts/generate-catalog.ts" || ! -f "$reference/package.json" ]]; then
  echo "missing $service or catalog generator under _reference ($reference)" >&2
  exit 1
fi

# Resolve the symlink and only ever read from the real reference tree.
reference_real=$(cd "$reference" && pwd -P)
node_modules=""
for candidate in "$reference/node_modules" "$(dirname "$reference_real")/node_modules" "$repo_root/node_modules"; do
  if [[ -d "$candidate/oxfmt" ]]; then
    node_modules=$(cd "$candidate" && pwd -P)
    break
  fi
done
if [[ -z "$node_modules" ]]; then
  echo "could not find node_modules containing oxfmt; run npm ci or pass a checkout with installed node_modules" >&2
  exit 1
fi

work=$(mktemp -d "${TMPDIR:-/tmp}/catalog-metadata.XXXXXX")
cleanup() { rm -rf "$work"; }
trap cleanup EXIT

mkdir -p "$work/reference"
cp -R "$reference_real/src" "$reference_real/scripts" "$reference_real/package.json" "$work/reference/"
ln -s "$node_modules" "$work/reference/node_modules"

(cd "$work/reference" && node scripts/generate-catalog.ts >/dev/null)
generated="$work/reference/catalog/apps/$service.json"
if [[ ! -f "$generated" ]]; then
  echo "generator did not produce catalog/apps/$service.json" >&2
  exit 1
fi

mkdir -p "$(dirname "$output")"
cp "$generated" "$output"
echo "Wrote $output ($service, metadata only)"
