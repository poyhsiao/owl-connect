#!/usr/bin/env sh
# 把 scripts/verify.sh 裝成 pre-push hook；worktree 共用主 checkout 的 hooks 目錄。
set -eu

hooks=$(git rev-parse --git-path hooks)
mkdir -p "$hooks"

hook="$hooks/pre-push"
if [ -e "$hook" ] && ! grep -q 'scripts/verify.sh' "$hook"; then
	printf 'refusing to overwrite an existing pre-push hook: %s (move or rename it first)\n' "$hook" >&2
	exit 1
fi

tmp=$(mktemp "$hooks/pre-push.XXXXXX")
cat > "$tmp" <<'HOOK'
#!/usr/bin/env sh
exec sh "$(git rev-parse --show-toplevel)/scripts/verify.sh"
HOOK
chmod +x "$tmp"
mv "$tmp" "$hook"
printf 'installed %s\n' "$hook"
