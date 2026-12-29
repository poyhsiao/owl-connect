# ADR-0015：oauth2-only Provider 的就緒定義

狀態：已接受（2026-12-29，grill-with-docs）

## 背景

ADR-0001 的 2026-12-22 修訂把含 oauth2 的 provider 暫緩，要求先做授權流程 pilot；但後續批次把 1,680 個 provider 全遷完並列為 ready，其中 56 個 provider 的 `authTypes` 只有 `oauth2`。

本機端沒有 OAuth2 授權流程、OAuth App CRUD、token refresh/revocation（見 #287），這些 provider 無法以正式路徑建立可用的 Connection。GLOSSARY 定義 **Provider Readiness** 為「是否可被呼叫」；手動貼 `accessToken` JSON 不構成正式授權路徑。

## 決策

- `authTypes` 只有 `oauth2` 的 56 個 provider 自 ready 降回 pending。
  - executor 與測試留在 `services/providers/`，但不再註冊於 `services/catalog/catalog.go`，不發布到 catalog。
  - `docs/provider-readiness.md` 的 Status 改為 `pending`（保留 action 清單，方便日後恢復）。
  - `docs/catalog-import-backlog.md` 重生成：ready 1624、pending 56、blocked 0。
- 混合 auth（含 `api_key` / `custom_credential` / `no_auth`）的 provider 維持 ready，可經非 oauth 路徑呼叫。
- #287 完成後，把這 56 個 provider 設回 ready 並重新註冊 catalog。

## 後果

- `go run . providers:readiness` 通過：public 1626（含 builtin `example`、`mail`）、ready imported 1624。
- ADR-0001 的 2026-12-22 修訂（oauth2 另立專案）再次與 backlog 一致。
