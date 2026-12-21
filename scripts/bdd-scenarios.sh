#!/usr/bin/env bash
# Print the numbered Scenarios of BDD features. The numbers are exactly the N
# used by `// BDD <feature> scenarios N` bindings.
#
# Usage:
#   scripts/bdd-scenarios.sh connection-lifecycle.feature
#   scripts/bdd-scenarios.sh            # every feature
set -euo pipefail

cd "$(dirname "$0")/.."
features=tests/bdd/features

files=()
for name in "$@"; do
  if [[ -f "$name" ]]; then
    files+=("$name")
  else
    files+=("$features/$name")
  fi
done
if [[ ${#files[@]} -eq 0 ]]; then
  files=("$features"/*.feature)
fi

for file in "${files[@]}"; do
  printf '== %s\n' "${file##*/}"
  awk '/^[[:space:]]*Scenario( Outline)?:/ {
    n++
    line = $0
    sub(/^[[:space:]]*Scenario( Outline)?:[[:space:]]*/, "", line)
    printf "%d: %s\n", n, line
  }' "$file"
done
