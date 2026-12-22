#!/usr/bin/env sh
# 推送前的靜態與結構檢查；完整測試與資料庫驗證由 CI 負責。
set -eu

cd "$(git rev-parse --show-toplevel)"

# 只檢查應用程式自己的 Go 檔：.agents/.claude 等 skill 目錄帶有非 Go 語法的範例檔，
# 已從 index 刪除但尚未提交的檔案也會出現在 git ls-files。
files=$(git ls-files -co --exclude-standard -- '*.go' | grep -v '^\(\.agents\|\.claude\|\.codex\|\.cursor\)/' | while read -r file; do
	[ -e "$file" ] && printf '%s\n' "$file"
done)
if [ -n "$files" ]; then
	unformatted=$(printf '%s\n' "$files" | tr '\n' '\0' | xargs -0 gofmt -l)
	if [ -n "$unformatted" ]; then
		printf 'gofmt 需要修正：\n%s\n' "$unformatted" >&2
		exit 1
	fi
fi

go vet ./...

# 結構棘輪：ADR-0013 的套件邊界、測試擺放與 provider 對照表
go test ./tests/structure
go test ./services/providers

npm run --silent types:check
npm run --silent check
