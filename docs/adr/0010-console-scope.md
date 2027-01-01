# ADR-0010：Console 頁面範圍（Phase 0）

狀態：已接受

## 背景

原專案的 Web Console 提供 overview、providers、oauth-apps、actions、runs、access、resources 頁面，並由管理員核准註冊。重建版本另需 Workspace 隔離與 RBAC，因此每個頁面都要通過 Workspace 成員資格與相對應的 permission。

## 決策

Phase 0 Console 提供上述七個頁面、成員/角色管理與 Workspace 設定頁；註冊核准頁維持既有 `/admin/approvals`，且只有 Platform SuperAdmin 可見。另提供 `/console/deployment` 部署層級頁面，只給 Platform SuperAdmin，顯示部署層級 Instance Identity（唯讀），不含任何 Workspace 資料。所有 Workspace 頁面資料以目前 Workspace 為邊界；SuperAdmin 若非成員不得讀取任何 Workspace 資料。

## 後果

- Console 頁面不直接呼叫 Runtime；Providers/Actions 僅由 Catalog 讀取，Runs 僅由資料庫稽核紀錄讀取。例外：Actions 頁的 debug runner（#325）由 session 驗證後直接呼叫 `Runtime.ExecuteAction`，以負號 sentinel token ID（`runtime.ConsoleDebugTokenID`）帶入 Workspace 與 `web` caller，維持部署→Workspace→token 政策鏈與 Workspace 連線邊界，且須 `connections.write`；Actions 清單與詳情仍只讀 Catalog。
- 角色管理以 permission key 授權，角色名稱只是範本標籤；管理表單要求 `members.manage` 或 `roles.manage`。
- Workspace 切換器沿用既有 membership-only session 路由。
- Instance Identity 是 deployment singleton，只在 deployment 頁面顯示；Workspace 設定頁只顯示該 Workspace 使用的託管專案與 OAuth 來源。
- Access 頁的 policy editor/tester 顯示 deployment 層級 runtime policy 約束（`OWL_RUNTIME_*` 唯讀環境設定）以解釋決策鏈路；該資料不含任何 Workspace 資料，寫入仍限於目前 Workspace 的 Runtime Policy 與 Token grants。
- Providers 頁可有 provider 詳情視圖（`/console/providers/{service}`，並別名 `/providers/{service}`），屬於 providers 頁面的下鑽，不是新增頂層頁面；同樣只讀 Catalog 與所屬 Workspace 的 Connection／OAuth App 設定，讀寫權限維持 `connections.read`／`connections.write`。
