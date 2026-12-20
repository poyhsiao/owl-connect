#!/usr/bin/env bash
# List (or remove) git worktrees whose branch is fully merged into origin/main.
#
# Usage:
#   scripts/worktree-prune.sh          # dry run
#   scripts/worktree-prune.sh --apply  # remove merged worktrees and their branches
#
# Worktrees with uncommitted changes are skipped, never forced.
set -euo pipefail

apply=false
if [[ "${1:-}" == "--apply" ]]; then
  apply=true
fi

git fetch --quiet origin main
base=$(git rev-parse origin/main)
current=$(git rev-parse --show-toplevel)

git worktree list --porcelain | awk '
  /^worktree / { path=$2 }
  /^branch /   { print path "\t" $2 }
' | while IFS=$'\t' read -r path ref; do
  [[ "$path" == "$current" ]] && continue
  # Only agent-created worktrees live here; never touch the main checkout or
  # a user's own workspace checkout.
  [[ "$path" == *"/.agents/worktrees/"* ]] || continue
  branch=${ref#refs/heads/}
  [[ "$branch" == "main" ]] && continue
  if ! git merge-base --is-ancestor "$ref" "$base"; then
    continue
  fi
  if $apply; then
    echo "removing $path ($branch)"
    if git worktree remove "$path"; then
      git branch -D "$branch" >/dev/null
    else
      echo "  skipped: worktree has uncommitted changes" >&2
    fi
  else
    echo "would remove $path ($branch)"
  fi
done
