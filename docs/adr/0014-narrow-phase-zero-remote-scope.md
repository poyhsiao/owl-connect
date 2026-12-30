# ADR-0014：Phase 0 收斂——SaaS 遠端執行與 Marketplace 遠端服務延後

狀態：已接受（2026-12-29，grill-with-docs）；後續更新：2026-12-30 #290 恢復後端遠端能力實作

## 背景

2026-12-29 依 `_reference/` 重新稽核後，`spec/gap-inventory.md` 把 `saas-hosting` 與 `marketplace` 標為「已整合」，但程式實際只做到：

- SaaS：hosted OAuth 流程（`services/saas/saas_oauth.go`）、cleanup（`services/saas/saas_cleanup.go`）、遠端連結管理（`services/saas/saas_remote.go` 只剩 CreateLink/GetRequest/GetAccount/DeleteAccount）。
- Marketplace：provider allowlist 與 Workspace 偏好（`services/catalog/marketplace.go`）。

`_reference` 中另有（見 #290）：SaaS 遠端 action/proxy 執行（`saas-execution-service.ts`）、managed project 設定/探索/來源選擇（`saas-project-routes.ts`）、marketplace discovery/API key 驗證/snapshot/configure/remove/遠端執行（`_reference/src/marketplace/*`、`marketplace-routes.ts`）。這些都依賴外部 hosted SaaS / marketplace 契約，目前沒有可用的遠端服務可對接與驗證。

## 決策

- 2026-12-29 決議：SaaS 遠端執行（executeAction/executeProxy/discover）、managed project configure/discover/source 選擇、marketplace discovery/configure/remote execute 自 Phase 0 移出，明確延後，由 #290 追蹤；2026-12-30 #290 已恢復實作（見後續更新）。
- 已交付的 SaaS OAuth、cleanup 與 provider preference 維持不變。
- 遠端路徑完成前，`source=saas` 的 Connection 不得被交給本機 executor（`services/runtime/runtime.go`、`proxy.go` 要回明確錯誤）。
- Trigger 事件來源（#288）與本機 OAuth2 授權流程（#287）**不是**縮減：依 ADR-0008 Q24 與 ADR-0005/0007 仍是欠帳。

## 後續更新（2026-12-30，#290）

- 恢復並實作原先延後的後端範圍：SaaS 遠端 executeAction/executeProxy/discover、managed project configure/remove/provider-configs、OAuth source get/set；Marketplace discovery/API key 驗證/snapshot/configure/remove/remote execute 與虛擬 Marketplace connection。
- Runtime 對 `source=saas` Connection 一律走遠端路徑或回明確錯誤，不再交給本機 executor（`services/runtime/runtime.go`、`proxy.go`）。
- Console 專頁 UI 維持 ADR-0010 延後；部署層級 management API（`/api/oauth/managed-project`、`/api/oauth/sources/{service}`、`/api/marketplace`）以 SuperAdmin session 驗證，Workspace 的 provider preferences（`/api/provider-preferences`）以 Runtime Token 驗證；表單與專頁不在本次範圍。

## 後果

- `spec/gap-inventory.md` 的 `marketplace` 與 `saas-hosting` 原更正為「部分整合（ADR-0014 延後遠端面）」；#290 後更新為「已整合（Phase 0，不含 Console 專頁）」。
- Console 專頁 UI、managed project／source／Marketplace 設定表單仍依 ADR-0010 延後。
