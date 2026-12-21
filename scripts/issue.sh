#!/usr/bin/env bash
# Print one GitHub issue compactly: title, labels, body and comments.
#
# Usage:
#   scripts/issue.sh 119
set -euo pipefail

number=${1:?usage: scripts/issue.sh <number>}

gh issue view "$number" --json number,title,labels,body,comments \
  --jq '"#\(.number) \(.title)\nlabels: \(.labels | map(.name) | join(","))\n\n\(.body)\n\n--- comments ---\n" + ([.comments[].body] | join("\n---\n"))'
