#!/usr/bin/env sh
# 把 scripts/verify.sh 裝成 pre-push hook；worktree 共用主 checkout 的 hooks 目錄。
set -eu

hooks=$(git rev-parse --git-path hooks)
mkdir -p "$hooks"
cat > "$hooks/pre-push" <<'HOOK'
#!/usr/bin/env sh
exec sh "$(git rev-parse --show-toplevel)/scripts/verify.sh"
HOOK
chmod +x "$hooks/pre-push"
printf 'installed %s/pre-push\n' "$hooks"
