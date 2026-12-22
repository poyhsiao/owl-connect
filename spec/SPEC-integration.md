# Spec: 整合 _reference（OpenConnector 上游）功能到 Owl Connect — V1

## Objective

把 `_reference/`（原 OpenConnector TypeScript 專案）中「本專案尚未具備」的 runtime 與 SaaS 功能，依 Laravel for Go 架構完整整合進 Owl Connect，並證明既有的 multi-user 與 RBAC 能力在新架構下仍可正常運作。

- 使用者：Owl Connect 的 Workspace 成員（Console）與機器呼叫者（Runtime API `/v1`、MCP `/mcp`）。
- 為什麼：`_reference` 是行為規格來源（ADR-0009）；目前本專案的 runtime 功能僅覆蓋一部分，connection 生命週期、proxy、SaaS 託管來源、marketplace 設定等仍缺。
- 成功長什麼樣：`go test ./...` 全綠；每個新子系統都有跨 Workspace 隔離測試；與 `_reference` 的 gap inventory 逐項標記「已整合 / 明確延後 / 不適用」。

## 能力地圖（Capability Map）

| Module id | 職責 | 依賴 |
|---|---|---|
| connection-lifecycle | Connection identity/revision、connection requests、retirement | 既有 connection/rbac |
| runtime-access | Runtime token proxy、connection/trigger scope、runtime policy 疊層 | connection-lifecycle |
| run-audit | Run service/caller、retention、action run audit、idempotency 補齊 | — |
| proxy-files | Provider proxy 執行路徑與 transit files | runtime-access |
| trigger-subscriptions | Trigger subscriptions 與 trigger policy | runtime-access |
| marketplace | marketplace_config、provider_preferences | — |
| saas-hosting | managed_project、oauth_sources、instance_identity、SaaS OAuth 流程、saas_cleanup | connection-lifecycle, marketplace |
| misc-services | mail（IMAP/SMTP）、web、deploy 等其他 upstream 服務 | 視個別項目 |

建置順序：connection-lifecycle → runtime-access → proxy-files / trigger-subscriptions → run-audit（可並行）→ marketplace → saas-hosting → misc-services。

## Tech Stack

- Go（專案既有版本）、go.laravel.com 框架（版本以 go.mod 為準）、PostgreSQL（唯一支援的資料庫）。
- 前端沿用既有 Inertia + React + TypeScript + Tailwind（本規格僅在需要時新增頁面）。
- `_reference/` 為唯讀規格來源，不修改、不編譯、不執行其 TypeScript。

## Commands

```
Test:  GOCACHE=$PWD/.gocache GOMODCACHE=$PWD/.gomodcache go test ./...
Build: GOCACHE=$PWD/.gocache GOMODCACHE=$PWD/.gomodcache go build ./...
Vet:   GOCACHE=$PWD/.gocache GOMODCACHE=$PWD/.gomodcache go vet ./...
Format: gofmt -w .
```

（沙箱內預設 GOCACHE 不可寫，故必須顯式指定。）

## Project Structure

```
models/             → 領域模型（每個模型一檔，含 TableName/scope 方法）
services/           → 應用服務（領域內聚，透過 services.From(ctx) 取得）
handlers/           → 資源導向 handler（console/、runtime/、mcp/、triggers/ …）
routes/             → web.go / api.go
database/migrations → 前向式 migration（Go schema builder）
tests/feature/      → HTTP 功能測試與隔離測試
docs/adr/           → 架構決策（本規格涉及的決策另立 ADR-0012）
_reference/         → 上游規格來源（symlink，唯讀）
spec/               → 本規格與能力地圖
```

## Code Style

```go
// Connection は workspace 所有；查詢一律經過 scope，不手寫 workspace_id 條件。
func ConnectionForWorkspace(workspaceID int64) func(q *model.Builder[Connection]) *model.Builder[Connection] {
	return func(q *model.Builder[Connection]) *model.Builder[Connection] {
		return q.WhereEq("workspace_id", workspaceID)
	}
}
```

- Handler 保持精簡、資源導向（Index/Show/Store/Update/Destroy）；不新增無關的自訂動詞。
- 新增欄位以「語意名稱 + 預設值」設計，不照抄上游 SQL 的字串型 ID；可用整數主鍵時用整數。
- 憑證與機密一律走 `crypt.Encrypted`，不得以明文落庫或出現在日誌。

## Testing Strategy

- 測試位於 `tests/feature/`，使用 `tests.New(t)` 與 `client`（HTTP 功能測試）。
- 每個新子系統至少一組測試：
  1. 正常路徑（建立/讀取/更新/刪除）
  2. 跨 Workspace 隔離（A Workspace 的成員/Token 無法存取 B Workspace 的資源）
  3. RBAC（無權限成員被拒，具權限成員可通過）
  4. Runtime API 錯誤碼與上游規格一致（如 `policy_denied`、`connection_inactive`）
- 不測試框架本身；不為 migration 寫測試以外的臨時腳本。

## Boundaries

- **Always**：
  - 動手前先讀 `GLOSSARY.md`、相關 ADR、以及 `_reference` 對應原始碼。
  - 每個新資料表都要有 workspace_id（屬於 Workspace 的資源）與查詢 scope。
  - 每次變更前後跑 `go test ./...` 與 `go build ./...`。
  - 機密使用 `crypt.Encrypted`。
- **Ask first**：
  - 變更既有資料表的欄位或刪除 migration。
  - 引入新的 Go 依賴。
  - 改動 RBAC 權限名稱或角色定義。
  - 擴增 Runtime API 的 wire 形狀（錯誤碼、欄位）。
- **Never**：
  - 直接執行或移植 `_reference` 的 TypeScript 邏輯（executor 必須 Go 原生）。
  - 修改 `_reference/` 內容。
  - 讓任何 Workspace 成員（含 SuperAdmin）跨 Workspace 讀取業務資料。
  - 提交明文憑證或 `_reference` 內的 `.env` 值。

## Success Criteria

1. `go test ./...` 全綠（含既有 13 個測試檔與新增測試）。
2. `go build ./...` 與 `go vet ./...` 無錯誤。
3. 每個 module 都有對應的 gap inventory：與 `_reference` 對照後，逐項標記已整合 / 明確延後 / 不適用，並附理由。
4. 每個新子系統都有跨 Workspace 隔離測試。
5. 既有 multi-user 與 RBAC 功能測試（`tests/feature/rbac_test.go`、`auth_test.go`、`console_super_admin_test.go` 等）在整合後仍全綠。
6. 新增的 domain 決策已寫入 GLOSSARY.md 或 ADR-0012。

## Out of Scope (Deferred)

- **Provider executors（各 provider 的實際執行邏輯）**：依 ADR-0001 分階段另案處理（Q4 決策）。
- **Console 前端頁面**：先完成 API/服務層，頁面另案（Q5/B1-B2 決策）。
- **非 PostgreSQL 資料庫支援**：目前只支援 PostgreSQL。
- **`_reference` 的 Cloudflare/D1/SQLite 特定實作**：只作為行為參考，不移植。
- **OAuth 憑證自動 refresh 的完整排程**：若在 B2 完成 OAuth 流程後仍有缺口，另開 delta spec。

## Decisions（原 Open Questions，m00177 已定案）

1. **oauth_apps 與 oauth_sources 並存**：`oauth_apps`（Workspace 自建 OAuth client）與 SaaS 的 `oauth_sources`（service → managed_project_id + provider_config_id 的託管來源對照）不互相取代；connection 以 `source`（local/saas）決定走哪條 OAuth 路徑。
2. **Runtime token proxy 不回抄上游 `ProxyResponse` 格式**：沿用本專案 `/v1` 既有 wire（ADR-0004），只補上游具備的語意（proxy meta、錯誤碼對照）。
3. **misc-services 只做 mail（IMAP/SMTP）**：web/deploy 本質上是 provider executor，延後到 provider executor 那一案（ADR-0001）。
4. **ADR-0012 涵蓋兩塊**：runtime-access 的 scope 疊層（allowed_connections / allowed_triggers / allowed_proxies）與 SaaS 託管來源 schema；標題定為「Runtime scope 疊層與 SaaS 託管來源」。

## Assumptions

1. 只在 PostgreSQL 上執行（Q2 決策）。
2. 上游 SQL 只當規格，schema 以 Laravel for Go 風格重新設計（Q6 決策）。
3. 交付流程為 `/to-spec` → `/to-tickets` → 逐張 `/implement`（Q5 決策）。
4. 本規格只涵蓋 V1：A/B/C 三批的服務與 API 層，前端頁面延後。