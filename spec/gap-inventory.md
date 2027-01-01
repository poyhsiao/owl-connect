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
| connection-lifecycle | 已整合 | #19（PR #34）；本機 OAuth2 授權流程與 OAuth App 管理已補齊（#293） |
| runtime-access | 部分整合 | #20（PR #35）；Workspace policy 只能讀、無寫入路由；policy 拒絕無 decision evidence（#289） |
| proxy-files | 已整合 | #21（PR #36）；`source=saas` connection 遠端 Proxy 路徑已補齊（#290） |
| trigger-subscriptions | 部分整合 | #22（PR #37）；只有 subscribe/execute/poll/generic webhook，沒有事件來源與訂閱生命週期（#288） |
| run-audit | 已整合 | #23（PR #34）；run log API（篩選/分頁/detail）缺（#289） |
| marketplace | 已整合（Phase 0，不含專頁 UI） | #24（PR #34）allowlist 與 preference；#290 補齊 discovery/API key 驗證/snapshot/configure/remove/remote execute；Marketplace 專頁 UI 仍依 ADR-0010 延後 |
| saas-hosting | 已整合（Phase 0，不含 Console 設定頁 UI） | #25、#26（PR #40）交付 hosted OAuth 與 cleanup；#290 補齊遠端執行（executeAction/executeProxy）、discover、managed project 設定與 source 選擇；Console 專頁 UI 依 ADR-0010 延後 |
| misc-services | 已整合（mail） | #27（PR #34）、#29、#31；web/deploy 介面決策見 `spec/mail-console-scope.md`（#32）；寄信附件延後，主機網路篩選缺（#291） |

## 2. Upstream migration 對照

| Upstream migration | Module | 狀態 | 說明 |
|---|---|---|---|
| 0001_runtime | 既有 + connection-lifecycle | 已整合 | connections / runtime_tokens / runs / `oauth_states` 與本機 OAuth2 流程已整合（#293） |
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
| 0012_marketplace | marketplace | 已整合 | marketplace_config、provider_preferences（#24）；遠端 marketplace 服務（#290） |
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
| `src/oauth`、`src/credential-resolver.ts` | 已整合 | hosted SaaS OAuth（ADR-0012）；本機 OAuth App 管理、授權流程、token refresh/reauth、revocation 已補齊（#293） |
| `src/marketplace` | 已整合（Phase 0 後端） | #24 後端設定（allowlist + preference）；#290 補齊 discovery/API key 驗證/snapshot/configure/remove/remote execute；marketplace 專頁 UI 不在 ADR-0010 的 Phase 0 七頁範圍 |
| `src/saas` | 已整合（Phase 0 後端） | #25/#26 hosted OAuth 與 cleanup 已整合（ADR-0012）；#290 補齊遠端執行與 project 管理 |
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
| action input JSON-Schema 驗證 | `services/runtime/runtime.go` 的 `dispatchAction` 直接傳 input；`jsonschema-go` 在 `go.mod` 但 production 未使用 | #292 |
| egress 防護未集中 | `DoProviderCall` 預設 `http.DefaultClient`；只有 3 個 provider 檔案使用 `ProviderPolicyClient`；mail dial 無篩選 | #291 |
| Runtime API 缺口 | 已由 #289 補齊；其行為差異見 §6.5 | #289（已實作） |

本機 OAuth2（#287）已由 #293（#294–#300）補齊：OAuth App 管理、授權流程、refresh/reauth、revocation 與 56 個 oauth2-only providers 恢復 ready（ready 1680 / pending 0 / blocked 0）。

> 2026-12-31：上表的 #288、#289、#291、#292 均已關閉（#302 `651f8507` trigger 事件來源與訂閱生命週期、#303 `26031744` Runtime API、#305 `4008a451` egress 集中、#306 `bb246ce0` action input JSON Schema）。仍成立的是 §6.3（Console 互動缺口）與本節下方新增的 §7。

### 6.2 明確延後（ADR-0014，已由 #290 補齊）

- SaaS 遠端執行（executeAction/executeProxy）、managed project 設定/探索/來源選擇 → #290 已實作（`services/saas/saas_client.go`、`saas_project.go`、`saas_execution.go`；API `/api/oauth/managed-project`、`/api/oauth/sources/{service}`）
- Marketplace discovery / API key 驗證 / snapshot / configure / remote execute → #290 已實作（`services/catalog/marketplace_service.go`；API `/api/marketplace`、`/api/marketplace/discovery`、`/api/provider-preferences`；Runtime 虛擬 Marketplace connection）
- Console 專頁 UI、managed project／source／Marketplace 設定表單仍依 ADR-0010 延後；Settings 頁維持既有 Workspace-scoped hosted 顯示。

### 6.3 Console 互動缺口（未開票）

- 缺：policy editor + tester、token scopes/connection grants 編輯、runs 篩選/分頁/detail、providers 搜尋/詳情/憑證欄位表單、oauth-app 設定表單、actions 詳情/範例/debug runner、overview 趨勢圖、client onboarding（`/console/resources` 目前是檔案清單）、theme、完整 i18n（en/zh-TW 骨架）。
- 刻意縮減：marketplace 頁（ADR-0010/gap-inventory §3）、六語系（ADR-0011）、SaaS 設定頁（ADR-0010）。
- catalog import 已保留 `auth`、`categories`、homepage/icon、`providerPermissions`、`followUpActions`、`asyncLifecycle`（#289）；Console 表單仍待實作。

### 6.4 明確不適用（非欠帳）

Cloudflare Workers/D1/KV/R2、Helm/K8s、Fly.io、SQLite、Node headless SDK/npm 套件、本機 filesystem transit、MCP OAuth/consent（ADR-0008 明說不移植）。

### 6.5 #289 Runtime API 與 `_reference` 的行為差異

依 ADR-0004（wire shape 以 Laravel for Go 重定義）與 ADR-0006（Workspace 隔離），已實作端點與 `_reference` 的差異如下；所有端點皆有 HTTP feature test 或 MCP 測試，跨 Workspace 查詢皆走 model scope。

| 項目 | 已實作 | 與 `_reference` 的差異 |
|---|---|---|
| Catalog / search / setup | `GET /v1/providers`（`q`、`service`）、`/v1/providers/{service}`、`/v1/providers/{service}/setup`、`/v1/actions`、`/v1/actions/search`（`/api/actions/search` 同源）、`/v1/actions/{actionId}`、`/api/actions/{actionId}` | 回傳裸 JSON（無 `{success,message,data,meta}` envelope）；搜尋為詞項加權子字串比對，非 minisearch 模糊/_stopwords/synonyms；`GET /v1/providers/{service}/setup` 以 Runtime Token 驗證，OAuth client 狀態取自 Workspace OAuth App，不做 SaaS source 覆寫 |
| Apps / connections / requests | `GET /v1/apps`、`/v1/apps/authenticated`、`/v1/apps/services/{service}`、`/v1/connections`、`/v1/connections/by-id/{appId}`、`POST /v1/connections/{service}/connect/api-key`、`/connect/custom-credential`、`GET /v1/connection-requests/{id}` | `id` 為本機數值 ID 字串，`connectionRequestId` 為 opaque state；`x-oo-connector-app-id` 支援數值 ID 或 `provider_account_id`；狀態 `error` 在本模型中無對應值（回空集合）；另支援 `/v1/connections/by-id/{appId}/connect/{api-key,custom-credential}` 重連；OAuth `POST /v1/connections/{service}/connect` 仍走 Console session 流程（API 缺 OAuth flow secret 的 Cookie 綁定，不提供半套回呼） |
| 文件 / OpenAPI | `GET /openapi.json?actionId=`、`GET /docs`、`GET /api/actions/{actionId}/agent.md` | OpenAPI 3.1 由已遷移 catalog 即時生成（非 81 KB 靜態文件）；`/docs` 為離線可用的自有 HTML 參照頁（非 Scalar CDN）；`agent.md` 由 `catalog.RenderActionMarkdown` 與 MCP 共用 |
| MCP | 5 個 tool：`list_apps`、`list_connections`、`search_actions`、`get_action_guide`、`execute_action`；`GET /mcp/tools`；policy-aware capability | 移除舊 `list_actions`/`describe_action`；`search_actions` 回傳每列 `capability.policy` 決策證據而非刪除列；JSON-RPC error 訊息含具體 denial code |
| 事件驗證 | `POST /v1/providers/slackbot/events/verify`、`POST /v1/providers/microsoft_teams_bot/events/verify` | 專用 Token 為 `OWL_RUNTIME_EVENT_VERIFY_TOKEN`；Slack App ID / Signing Secret 由 `OWL_RUNTIME_SLACK_APP_ID`、`OWL_RUNTIME_SLACK_SIGNING_SECRET` 提供（非 OAuth client config extras）；Teams bot appId 由本機 `microsoft_teams_bot` custom_credential 連線取得，Teams 端點另要求 `x-oo-workspace-id` 以將連線查詢限制在單一 Workspace（ADR-0006）；簽章金鑰來源可用 `OWL_RUNTIME_BOTFRAMEWORK_KEYS_URI` 覆寫以利測試；Bot Framework 容許 5 分鐘時鐘誤差 |
| Runtime JWT | `OWL_RUNTIME_JWKS_URI`、`OWL_RUNTIME_JWT_ISSUER`、`OWL_RUNTIME_JWT_AUDIENCE`（三項齊全才啟用；RS256/ES256、kid、iss、aud、exp、nbf） | 環境變數前綴為 `OWL_RUNTIME_*`（非 `OOMOL_CONNECT_*`）；JWT 必須帶正整數 `workspace_id` claim 作為隔離邊界；合成 token 無 grant，採 deny-by-default，須由 Workspace/Deployment allowlist 明確允許 action 與 connection；`/v1`、`/api`、`/mcp`、`/mcp/tools` 共用同一驗證；`exp`/`nbf` 不設時鐘寬限 |
| Policy / grants / evidence | `POST /workspaces/{workspace}/policy`、`POST /workspaces/{workspace}/tokens/{token}/grants`（session + `tokens.manage`）；`GET /api/runtime-policy`（唯讀） | Runtime Token 不可寫 policy/grants；政策寫入路由為 Workspace session API（非 `/api/runtime-policy` PUT）；執行期錯誤仍回 `policy_denied` 以維持 BDD，structured decision（`action_not_allowed`、`action_blocked`、`proxy_not_allowed` 等 + `checks`）出現在 MCP capability、guides 與 `/api/runs[].policy`；Workspace policy 另支援 `allowedConnections` 供合成 JWT 政策允許；token grants 可編輯 `blockedActions`；action 規則允許多段 ID（如 `googledrive.files.get`）；proxy/trigger 規則接受 `*` 與 `<service>.*`；規則白空格/重複以 422 拒絕（reference 會修剪/去重） |
| Run log | `GET /api/runs`（`limit` 1..100、`cursor`、`service`、`actionId`、`caller`、`ok`）、`GET /api/runs/{id}` | keyset cursor 為 base64url(`RFC3339Nano|id`)；`policy` 為 JSONB 欄位；`errorCode` 由去識別化 `error_message` 前綴還原 |
| Idempotency / 連線別名 | Idempotency-Key 非空白且 ≤255 bytes、input 深度 ≤50、指紋含 `connectionId`；body `connectionName`/`alias`/`connectionId`，header `x-oo-connector-alias`、`x-oo-connector-app-id`，query `connectionName`/`alias` | input 深度檢查僅在附 Idempotency-Key 的正規化路徑執行（閾值低於框架 64 層限制，確保自有 `invalid_input` 錯誤可觸發）；`x-oo-connector-app-id` 不存在時不回退 default；alias 與 app id 衝突回 400 `invalid_input` |

## 7. 2026-12-31 重新稽核（對照 `_reference/`）

對照 HEAD `6b76b2c0`（#315 之後）。1680 個上游 provider 全部有 `services/catalog/*.json`；`mail` 12 個 action 與 `_reference/src/mail/imap-smtp/actions.ts` 一致；MCP 5 個 tool 與 `mcp.ts` 一致。

### 7.1 真實缺口（欠帳）

| 缺口 | 證據 | 追蹤 |
|---|---|---|
| 26 個 provider 的 29 個 trigger 沒有 Go trigger executor（catalog 36 個 trigger，只有 7 個有 executor：feishu_app_bot、fireflies、intercom、jira、sentry、slackbot、zoom）。2026-12-31 起未就緒 trigger 不再出現在公開 catalog（`services/catalog/catalog.go` `NewCatalog`），trigger 狀態改由 `docs/provider-readiness.md` Triggers 欄與 `docs/catalog-import-backlog.md` Triggers 區追蹤 | `_reference/src/triggers/sources/*`、各 provider `trigger-*.ts` | #316–#320 |
| trigger 細節：無 per-trigger poll interval（`jobs/poll_triggers.go` 每分鐘全量輪詢）、無 5 頁 delivery drain、`initialState` 還原、`providerScopeAlternatives` 檢查、source metadata schema、projection `expiresAt`、reconcile 清理路徑 URL 驗證、subscription 唯一鍵 | `_reference/src/triggers/common/integration.ts:30`、`subscriptions.ts:91-92,157,219-250`、`sources/operation.ts:67-131` | 隨 trigger 批次 |
| `no_auth` 虛擬 connection 不存在：reference 在無 stored row 時合成 `{authType:no_auth}`、列出虛擬 summary、Console connect 接受 `no_auth`、虛擬 connection 不受 connection grant 限制；Go 一律要 stored row，31 個 `no_auth` provider 正式路徑走不到 | `_reference/src/connection-service.ts:150-153,269-293,347-354,578-580`；`services/runtime/runtime.go:343-401` | #321 |
| - Console 互動缺口（§6.3 仍成立）：policy editor + tester、token scope/connection grant 編輯、runs 篩選/分頁/detail、providers 搜尋/詳情/憑證表單、overview 趨勢圖、`/console/resources` client onboarding、theme、shell 設定；oauth-apps 表單 PARTIAL（actions 詳情/範例/debug runner 已由 #325 補齊，決策見 ADR-0010） | `_reference/web/src/**`；`resources/js/pages/console/Console.tsx` | #322–#327 |
| Mail：寄信附件（`contentUrl`、≤10 個、25 MiB）缺失（`spec/mail-imap-decision.md` 已延後）；連線時 IMAP/SMTP 驗證與 profile 缺失；`replyTo` 型別與 subject 必填不一致 | `_reference/src/mail/imap-smtp/actions.ts:63-75,109,360,397`、`runtime.ts:143-191` | §7.1 未開票 |
| Provider HTTP dispatch seam（`beforeAttempt`/`bindAuthority`/`onDispatch`/`onResult`、dispatch context、deny→429 `rate_limited`）缺失 | `_reference/src/core/provider-http-dispatch.ts:44-230` | 未開票 |
| `action-example`/`pattern-example` 生成缺失，`agent.md` 的 example 為 `{}`、無 policy/connection 段 | `_reference/src/server/actions/action-example.ts`、`pattern-example.ts`、`action-markdown.ts:35-80` | 未開票 |
| Run log：缺 `connectionProfile`、`policy` 只在拒絕時記錄、失敗 run 無 `inputSummary`、摘要存 JSON 字串 | `_reference/src/server/actions/run-log-summary.ts:44-98` | 未開票 |
| Idempotency：key 與 response 明文落庫、深度 50 vs 100、claim 在 policy/catalog 檢查之前 | `_reference/src/server/actions/action-idempotency.ts:35-115` | 未開票 |
| Connection/OAuth：退役/替換未擋活動中 trigger 訂閱、每 connection OAuth client 設定缺失、disconnect 無 `revoke:false`、`profile` 未持久化與讀取時 `reauth_required`、SaaS 遠端 status/comment/profile 不回寫、reconnect 無 target/revision 檢查、`oauth_http.go` 用 `http.DefaultClient`、`/v1/connections/{service}/connect`（OAuth start）與 `connection-requests/{id}/sync` 缺失 | `_reference/src/connection-service.ts:43-56,551-608,648-654`、`oauth-credential-refresh-service.ts:45-50,142`、`saas-oauth-service.ts:234-244`、`connection-request-store.ts:320-335,420` | 未開票（OAuth start 見 §6.5） |
| MCP：無 server instructions；capability 缺 connection/authTypes/execution；`list_connections` 無 profile、無 status 過濾；`execute_action` 回傳形狀不同 | `_reference/src/mcp.ts:39-49,191-555`；`services/mcp/mcp.go` | 未開票 |
| Catalog/API：`/v1/providers` 回完整 schema 而非 summary（無 execution 狀態、scenario、ETag/304）；OpenAPI 路徑清單缺 triggers/files/events/connect；Cache-Control 幾乎未設；`/health`、`/v1/health` 缺失；MCP GET/DELETE 405、OAuth completion HTML 頁缺失；connection input `comment` 欄位與 strict validation | `_reference/src/server/api/cache-policy.ts`、`openapi.ts`、`console-catalog-routes.ts`、`connection-input.ts` | 未開票（wire/envelope 差異依 §6.5） |

### 7.2 刻意差異（非欠帳）

同 §6.4，另加：bare JSON envelope、`/api` 共用 runtime-token 驗證、Inertia 取代 SPA JSON API（reference `/api/connections`、`/api/oauth/configs`、`/api/runtime-tokens` 等沒有對應端點）、embedded catalog 取代 lazy schema 檔、`/v1/files` 取代 `/api/files`、search 無 fuzzy（§6.5）。
