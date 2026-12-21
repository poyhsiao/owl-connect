#!/usr/bin/env bash
# Prepare a fresh git worktree for development. node_modules is gitignored, so
# a new worktree never gets its own copy and scripts/verify.sh fails on push
# with "tsc: command not found". Link the copy from another checkout instead.
#
# Usage: sh scripts/worktree-setup.sh   (run from inside the worktree)
set -euo pipefail

root=$(git rev-parse --show-toplevel)
if [ -e "$root/node_modules" ]; then
	echo "node_modules already present in $root"
	exit 0
fi

while IFS= read -r candidate; do
	if [ -d "$candidate/node_modules" ]; then
		ln -s "$candidate/node_modules" "$root/node_modules"
		echo "linked $root/node_modules -> $candidate/node_modules"
		exit 0
	fi
done < <(git worktree list --porcelain | sed -n 's/^worktree //p')

echo "no node_modules found in any worktree; run npm ci in $root" >&2
exit 1
