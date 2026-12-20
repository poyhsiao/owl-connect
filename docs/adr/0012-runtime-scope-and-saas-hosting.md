# ADR-0012：Runtime scope 疊層與 SaaS 託管來源

狀態：已接受（2026-12-20；SaaS 部分取代 ADR-0002）

## 背景

- Runtime Policy 的評估順序（deployment → workspace policy → runtime token grant）在 #20 落地；deployment 層是部署設定，不是資料庫資料。
- ADR-0002 曾決議不移植 SaaS hosted source。使用者於 2026-12-20 決定啟動 #25/#26，因此該決議需要被明確取代，而不是默默繞過。
- 原專案的 managed_project 以 project key 代持 OAuth 憑證。我們接受這個機制，但不接受把 project key 或 external user ID 當成租戶隔離邊界：Workspace 隔離仍由本系統的資料範圍與 RBAC 負責（ADR-0006）。

## 決策

### Runtime scope 疊層

- 順序固定為 deployment policy → workspace policy → runtime token grant；任一層 blocked 即拒絕，allowed 清單為空代表該層不限制（proxy/trigger 的 token grant 例外，見各層語意）。
- Deployment policy 由環境變數注入（`OWL_RUNTIME_*`），不屬於任何 Workspace。
- Connection 範圍同時檢查 Workspace blocked 清單與 Token allowed 清單；Proxy 與 Trigger 先檢查 deployment/workspace，再檢查 Token grant。

### SaaS 託管來源

- Connection 的來源（source）可以是 self-hosted 或 saas；未設定 managed_project 時一律維持 self-hosted，行為不變。
- 引入 managed_project、oauth_sources、instance_identity、saas_cleanup，對齊 `_reference` migration 0014/0015，但所有查詢以 Workspace 為界；instance_identity 不得跨 Workspace 洩漏。
- saas Connection 不在本機保存明文憑證，只保存遠端參照；managed_project 的部署層級秘密以 `crypt.Encrypted` 落庫。
- OAuth 流程產生 kind=saas 的 Connection Request（帶 managed_project_id、provider_config_id），輪詢完成後建立 source=saas 的 Connection；cleanup job 負責釋放遠端資源，失敗時保留人工處理狀態並記錄原因。
- `connections.provider_account_id` 是 Provider 帳號身分，可供訂閱與憑證查找使用；external user ID 永不作為安全隔離邊界。

## 後果

- ADR-0002 的「不實作」決策被取代；其「不更動 Workspace 隔離與 RBAC 模型」的約束保留。
- #25 先完成 schema 與資料模型，#26 再做 OAuth 流程、輪詢與 cleanup；`spec/gap-inventory.md` 的 saas-hosting 狀態隨之更新。
