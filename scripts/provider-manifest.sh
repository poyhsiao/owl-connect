#!/usr/bin/env bash
# Regenerate services/provider_manifest.json from _reference without writing _reference.
#
# The manifest is the compact upstream provider index (service, display name,
# auth types, action/trigger counts) used by `providers:backlog`. Full catalog
# metadata is imported per provider with scripts/catalog-metadata.sh.
set -euo pipefail

repo_root=$(git -C "$(dirname "$0")" rev-parse --show-toplevel)
reference="$repo_root/_reference"
if [[ ! -f "$reference/scripts/generate-catalog.ts" || ! -f "$reference/package.json" ]]; then
  echo "missing catalog generator under _reference ($reference)" >&2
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

work=$(mktemp -d "${TMPDIR:-/tmp}/provider-manifest.XXXXXX")
cleanup() { rm -rf "$work"; }
trap cleanup EXIT

mkdir -p "$work/reference"
cp -R "$reference_real/src" "$reference_real/scripts" "$reference_real/package.json" "$work/reference/"
ln -s "$node_modules" "$work/reference/node_modules"

(cd "$work/reference" && node scripts/generate-catalog.ts >/dev/null)

output="$repo_root/services/provider_manifest.json"
{
  echo '['
  for file in "$work"/reference/catalog/apps/*.json; do
    jq -c '{service,displayName,authTypes,actions:(.actions|length),triggers:(.triggers|length)}' "$file"
  done | sort | awk 'NR>1{print prev","} {prev=$0} END{print prev}'
  echo ']'
} > "$output"
# Keep the manifest in the repository formatter's JSON style.
if [[ -x "$repo_root/node_modules/.bin/vp" ]]; then
  (cd "$repo_root" && ./node_modules/.bin/vp check --fix services/provider_manifest.json >/dev/null)
fi
echo "Wrote $output"
