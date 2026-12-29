# Gap Inventory: `_reference` → Owl Connect

日期：2026-12-20
範圍：#18「整合 `_reference` 功能到 Owl Connect」的最終對照（#28）

權威來源：

- `_reference/` 是行為規格來源（ADR-0009）；本文件逐項標記與它的落差。
- 託管連接來源（SaaS）以 ADR-0012 為準：ADR-0002 的延後決策已被取代（2026-12-20），#25/#26 實作中。
- 部署形態以 ADR-0003 為準：單機 Docker Compose、PostgreSQL；K8s 只預留。
- Console 頁面範圍以 ADR-0010 為準。
- Provider 覆蓋率不在本文件；由 `docs/provider-readiness.md` 追蹤（ADR-0004）。

狀態用語：**已整合** / **部分整合** / **明確延後** / **不適用**。

## 1. 模組總表

| Module id | 狀態 | 依據 |
|---|---|---|
| connection-lifecycle | 部分整合 | #19（PR #34）；本機 OAuth2 授權流程與 OAuth App 管理缺（#287） |
| runtime-access | 部分整合 | #20（PR #35）；Workspace policy 只能讀、無寫入路由；policy 拒絕無 decision evidence（#289） |
| proxy-files | 部分整合 | #21（PR #36）；`source=saas` connection 沒有遠端路徑（ADR-0014/#290） |
| trigger-subscriptions | 部分整合 | #22（PR #37）；只有 subscribe/execute/poll/generic webhook，沒有事件來源與訂閱生命週期（#288） |
| run-audit | 已整合 | #23（PR #34）；run log API（篩選/分頁/detail）缺（#289） |
| marketplace | 部分整合 | #24（PR #34）只有 allowlist 與 preference；discovery/configure/remote 依 ADR-0014 延後（#290） |
| saas-hosting | 部分整合 | #25、#26（PR #40）交付 hosted OAuth 與 cleanup；遠端執行與 project 管理依 ADR-0014 延後（#290）；Console 頁面依 ADR-0010 延後 |
| misc-services | 已整合（mail） | #27（PR #34）、#29、#31；web/deploy 介面決策見 `spec/mail-console-scope.md`（#32）；寄信附件延後，主機網路篩選缺（#291） |

## 2. Upstream migration 對照

| Upstream migration | Module | 狀態 | 說明 |
|---|---|---|---|
| 0001_runtime | 既有 + connection-lifecycle | 部分整合 | connections / runtime_tokens / runs 已整合；`oauth_states` 與本機 OAuth 流程未實作（#287） |
| 0002_run_service | run-audit | 已整合 | Run 記錄 service 與 caller（#23） |
| 0003_action_idempotency | run-audit | 已整合 | Idempotency-Key 重放（#23） |
| 0004_action_run_audit | run-audit | 已整合 | 去識別化摘要與失敗紀錄（#23） |
| 0005_run_retention | run-audit | 已整合 | 保留期限與 prune（#23） |
| 0006_connection_identity | connection-lifecycle | 已整合 | Connection identity（#19） |
| 0007_runtime_policy | runtime-access | 已整合 | Workspace Runtime Policy（#20） |
| 0008_runtime_token_policy | runtime-access | 已整合 | Token grant 疊層（#20） |
| 0009_runtime_token_proxy | runtime-access | 已整合 | Token proxy grant；執行路徑於 #21 |
| 0010_connection_revision | connection-lifecycle | 已整合 | Revision 與 Run 參照（#19） |
| 0011_runtime_token_connection_scope | runtime-access | 已整合 | allowed_connections（#20） |
| 0012_marketplace | marketplace | 已整合 | marketplace_config、provider_preferences（#24）；遠端 marketplace 服務依 ADR-0014 延後（#290） |
| 0013_connection_requests | connection-lifecycle | 已整合 | Connection Request（#19） |
| 0014_saas_project | saas-hosting | 已整合 | #25（PR #40）（ADR-0012） |
| 0015_saas_cleanup_runtime | saas-hosting | 已整合 | #25/#26（PR #40）（ADR-0012） |
| 0016_trigger_policy | runtime-access / trigger-subscriptions | 已整合 | Workspace 與 Token trigger 疊層（#20/#22） |
| 0017_trigger_subscriptions | trigger-subscriptions | 部分整合 | 訂閱歸屬已整合（#22）；`provider_account_id` 驗證與寫入已於 #83/#84 完成。事件來源、managed webhook reconcile、subscription maintenance 未實作（#288） |
| 0018_connection_retirement | connection-lifecycle | 已整合 | 退役與稽核保留（#19） |

## 3. 非 migration 的 upstream 區域

| Upstream 區域 | 狀態 | 說明 |
|---|---|---|
| `src/mail/imap-smtp` | 部分整合 | #27：IMAP/SMTP、STARTTLS；其餘 10 個 action 在 #29，真伺服器冒煙在 #31，web/deploy 介面在 #32。寄信附件依 `spec/mail-imap-decision.md` 延後；IMAP/SMTP 主機網路篩選缺（#291） |
| `src/oauth`、`src/credential-resolver.ts` | 部分整合（僅 hosted） | hosted SaaS OAuth 已整合（ADR-0012）；本機 OAuth App 管理、授權流程、token refresh/revocation 缺（#287） |
| `src/marketplace` | 部分整合 | #24 後端設定（allowlist + preference）；discovery/configure/remote execute 依 ADR-0014 延後（#290）；marketplace 專頁 UI 不在 ADR-0010 的 Phase 0 七頁範圍 |
| `src/saas` | 部分整合 | #25/#26 hosted OAuth 與 cleanup 已整合（ADR-0012）；遠端執行與 project 管理依 ADR-0014 延後（#290） |
| `src/triggers` | 部分整合 | 只有 `services/triggers/triggers.go` 的 subscribe/execute/poll/generic webhook；事件來源與生命週期缺（#288） |
| `web/`（Console） | 已整合（Phase 0，唯讀為主） | ADR-0010 七頁 + 成員/角色/設定；SaaS 設定頁延後。**範圍增補**：`/console/connections`（`resources/js/pages/connections/Connections.tsx`）不在 ADR-0010 的 Phase 0 七頁之內，但是 connection-lifecycle 交付、有測試的營運頁面，明確保留為本次整合的增補範圍。互動缺口見 §6.3 |
| `deploy/helm`、`fly.toml`、`wrangler*` | 不適用 | ADR-0003：單機 Docker Compose 為唯一正式部署，K8s 只預留 |
| `src/server/storage/{d1,sqlite}`、Cloudflare runtime | 不適用 | ADR-0003：PostgreSQL 為唯一支援資料庫 |
| MCP（`src/mcp.ts`、`src/server`） | 部分整合 | HTTP/SSE/stdio transport 已整合；只有 3 個 tool（reference 5 個）、無 policy-aware 過濾、無 `/mcp/tools`（#289） |
| `src/providers` catalog | 不在 #18 範圍 | 由 `docs/provider-readiness.md` 與 catalog-import backlog 追蹤 |
| `examples/`、`docs/`、`scripts/`、`assets/` | 不適用 | Upstream 專案自身素材，不是本系統行為 |

## 4. BDD 綁定稽核

基準稽核（2026-12-20，`tests/bdd/features/*.feature`）：20 個 Feature、80 個 Scenario（Outline 以一個 Scenario 計）—**49 已綁定、15 部分覆蓋、16 未綁定**。BDD 是規格層，不是執行的測試套件；完成度以 `tests/feature/` 與 `services/*_test.go` 的測試結果為準。

### 本票補上的綁定

| Scenario | 補上的測試 |
|---|---|
| runtime-access：Token 過期或撤銷後不可使用（原 PARTIAL，只有撤銷走 HTTP） | `tests/feature/runtime_access_test.go:TestRuntimeAccessExpiredTokenIsRejectedBeforeRun`（401 且不建立 Run） |
| credential-security：OAuth secret 以密文落庫（原 UNBOUND） | `tests/feature/oauth_apps_test.go:TestOAuthSecretIsCiphertextAtRest` |
| workspace-isolation：Run Connection Reference 一列（原 PARTIAL） | `tests/feature/connections_lifecycle_test.go:TestConnectionResourcesAreIsolatedAcrossWorkspaces` 擴充 |

### 其餘未綁定／部分覆蓋的處置

**設計檢查（非可執行測試；由 ADR 與部署設定驗證）**

- runtime-api：`/v1` 非破壞性新增、`/v2` 並行 → ADR-0006 的版本流程。
- deployment-current-state：單機部署、約束 1–5 → ADR-0003；`compose.yaml` 即實作，Feature 自述為設計檢查。
- hosted-source-reserved：self-hosted 預設、設定 managed_project 後可走 hosted、介面可擴充 → ADR-0012（ADR-0002 已被取代）。
- legacy-and-clients：舊資料不遷移 → ADR-0009（綠地重建）。
- provider-batch-migration：批次順序 → provider-readiness 與 catalog-import backlog 的流程。

**明確延後**

- saas-hosting 5 個 Scenario → 已綁定 `tests/feature/saas_*_test.go`（API/服務層，ADR-0012）；Console 頁面依 ADR-0010 延後。

**後續票／backlog**

- connection-lifecycle：`provider_account_id` 的 local connection 同步驗證 → #83；背景重新驗證與 `reauth_required` → #84。
- legacy-and-clients：Phase 0 客戶端範圍（Go CLI/SDK）→ #87。
- triggers-files-mcp：MCP stdio／SSE transport → #86；HTTP streamable 由 `TestMCPExecuteActionUsesRuntimeToken` 覆蓋，stdio 是 SDK transport 的薄封裝（`tests/bdd/bindings.tsv`）。
- console-scope：SaaS 設定頁面（ADR-0010 延後）→ #88。
- provider 覆蓋率：api_key `authorization_bearer` 第一群（Auth-Type Batch）→ #85。

下列項目原列為部分覆蓋，已於 PR #43 綁定，不再位於未綁定基線：mvp-acceptance（`TestPhaseZeroAcceptanceEndToEnd` 走完 7 步）、registration-approval、rbac、workspace-isolation、console-i18n、marketplace。

## 5. 最終驗證

於 `origin/main`（`e9d6e40`）執行（2026-12-20）：

- `scripts/test-db.sh ./...`（即 `go test ./...`，PostgreSQL 17）：全綠
- `go vet ./...`：通過
- 前端 `npm run types:check`、`npm run check`：前次於整合分支通過；本次未變更前端程式碼
- 既有 `rbac_test.go`、`auth_test.go`、`console_super_admin_test.go`：包含在 `go test ./...` 中，全綠

## 更新（2026-12-21）

第 1–4 節是 2026-12-20 的對照基線；之後的進展：

- `src/saas` 不再「進行中」：saas-hosting 的 API/服務層與 Console 設定頁已交付（#88 已關閉）。
- 第 4 節列為後續票的 #83、#84、#85、#86、#87、#88 全部已關閉；`provider_account_id` 的驗證、寫入與背景重驗已實作（`services/credential_validation.go`、`services/connection_transitions.go`）。
- Provider 覆蓋率是唯一仍大的未完成範圍：目前 162 個公開 provider（160 個上游 + 內建 `example`、`mail`）。完整上游表面（1,680 個 provider）由 `services/provider_manifest.json` 與 `docs/catalog-import-backlog.md` 追蹤。
- 第一批 provider 遷移完成（10 個：microsoft_teams_bot、upstash_redis、gatherup、vonage、formstack_documents、qdrant、customerio、cochrane、cloudflare_docs、taiga），全部進入 public catalog；進度由 `docs/catalog-import-backlog.md` 追蹤（現況見 `docs/catalog-import-backlog.md`）。
- 第二批 provider 遷移完成（10 個：odoo、paypal、krispcall、walmart_marketplace、mautic、clickhouse、twilio、cloudflare_email_routing、sage_sales_management、cloudflare_worker）。

## 6. 2026-12-29 重新稽核（對照 `_reference/`）

2026-12-29 以 `_reference/src/` 全量對照 `origin/main`（`3e90c1e8`）；上表已依此更正。決策見 ADR-0014、ADR-0015，工作項見 #287–#292。

### 6.1 欠帳（依 ADR 應做而未做）

| 缺口 | 證據 | 追蹤 |
|---|---|---|
| Trigger 事件來源與生命週期 | 只有 `example_provider.go` 有 `TriggerExecutor`；`services/catalog/catalog_import.go` 丟掉 trigger config schema 與 `triggerPermissions`；只有通用 `X-Owl-Signature` HMAC；缺 `/v1/providers/:service/trigger-permissions`、`/api/trigger-subscriptions*` | #288（ADR-0008 Q24） |
| 本機 OAuth2 授權流程與 OAuth App 管理 | 無 `/oauth/callback`、state/PKCE、code exchange、refresh/revocation；`models/oauth_app.go` 無 CRUD；`oauth_apps.write` 未使用 | #287（ADR-0005/0007） |
| action input JSON-Schema 驗證 | `services/runtime/runtime.go` 的 `dispatchAction` 直接傳 input；`jsonschema-go` 在 `go.mod` 但 production 未使用 | #292 |
| egress 防護未集中 | `DoProviderCall` 預設 `http.DefaultClient`；只有 3 個 provider 檔案使用 `ProviderPolicyClient`；mail dial 無篩選 | #291 |
| Runtime API 缺口 | search、`GET /v1/actions/{id}`、provider setup、`/v1/apps*`、`/v1/connections*`、OpenAPI/docs/agent.md、MCP 5 tools、事件驗證端點、Runtime JWT、policy 寫入 API、run log API、idempotency 驗證、connection alias | #289 |
| oauth2-only providers 就緒狀態 | 56 個列 ready 但無本機授權流程 → 依 ADR-0015 降回 pending（ready 1624 / pending 56） | ADR-0015 |

### 6.2 明確延後（ADR-0014）

- SaaS 遠端執行（executeAction/executeProxy）、managed project 設定/探索/來源選擇
- Marketplace discovery / API key 驗證 / snapshot / configure / remote execute
- 追蹤：#290

### 6.3 Console 互動缺口（未開票）

- 缺：policy editor + tester、token scopes/connection grants 編輯、runs 篩選/分頁/detail、providers 搜尋/詳情/憑證欄位表單、oauth-app 設定表單、actions 詳情/範例/debug runner、overview 趨勢圖、client onboarding（`/console/resources` 目前是檔案清單）、theme、完整 i18n（en/zh-TW 骨架）。
- 刻意縮減：marketplace 頁（ADR-0010/gap-inventory §3）、六語系（ADR-0011）、SaaS 設定頁（ADR-0010）。
- catalog import 丟掉 `auth`、`categories`、homepage/icon、`providerPermissions`、`followUpActions`、`asyncLifecycle`（provider setup 與表單的前置；#289）。

### 6.4 明確不適用（非欠帳）

Cloudflare Workers/D1/KV/R2、Helm/K8s、Fly.io、SQLite、Node headless SDK/npm 套件、本機 filesystem transit、MCP OAuth/consent（ADR-0008 明說不移植）。
