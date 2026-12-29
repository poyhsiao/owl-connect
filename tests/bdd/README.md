# BDD 行為規格（驗證標準）

本目錄 `/Users/kimhsiao/Templates/git/kimhsiao/owl-connect/tests/bdd/` 將 grill 共識（ADR-0001～0009）中**可驗證的規則**轉寫為 BDD Feature 規格（Given/When/Then）。ADR 仍是決策權威來源；BDD 是其驗證層——每份 Feature 檔頭「參照」列出對應 ADR。衝突時以 ADR 為準並回改 BDD。

## 檔案對應（ADR → BDD）

| ADR | 主題 | BDD Feature | 驗證方式 |
|---|---|---|---|
| 0001 | 分階段全量、Go 原生 executor、未就緒不出現在介面、批次順序 | `provider-batch-migration.feature`、`runtime-api.feature` | 功能測試 + 靜態檢查 |
| 0002（SaaS 部分已被 0012 取代） | hosted source：ADR-0012 後已實作 SaaS 來源 | `hosted-source-reserved.feature`、`saas-hosting.feature` | 功能測試 + 介面設計檢查 |
| 0003 | 單機 Docker Compose 現行、K8s 相容約束 | `deployment-current-state.feature` | 部署盤點/契約檢查（非功能測試） |
| 0004 | Runtime API 功能對齊、wire 重新定義、不做舊相容層 | `runtime-api.feature`、`legacy-and-clients.feature` | 功能測試 |
| 0005 | OAuth App 歸 Workspace、憑證密文落庫、token 只存 hash | `credential-security.feature` | 功能測試 + 資料庫檢查 |
| 0006 | Workspace 隔離（global scope）、`/v1` 語意化、APP_KEY 輪替 | `workspace-isolation.feature`、`runtime-api.feature`、`credential-security.feature` | 功能測試 |
| 0007 | Phase 0 端到端驗收 7 步 | `mvp-acceptance.feature`（並引用各功能 Feature） | 端到端測試 |
| 0008 | Console 頁面、S3 相容、Trigger 三操作、MCP 雙 transport、通知/Mailpit | `console-i18n.feature`、`triggers-files-mcp.feature`、`registration-approval.feature` | 功能測試 |
| 0009 | 綠地不遷移、舊 token 不相容、Phase 0 客戶端範圍、語系/時區 | `legacy-and-clients.feature`、`console-i18n.feature` | 功能測試 + 文件檢查 |
| （整合規格） | _reference 整合：connection 生命週期、runtime scope、run 稽核、proxy/files、trigger 訂閱、marketplace、SaaS 託管、mail | `connection-lifecycle.feature`、`local-oauth.feature`、`runtime-access.feature`、`run-audit.feature`、`proxy-files.feature`、`trigger-subscriptions.feature`、`marketplace.feature`、`saas-hosting.feature`、`misc-services.feature` | 功能測試 + 隔離測試（對應 spec/SPEC-integration.md 的 module id） |

## 兩個層次（誠實標示）

1. **可執行的行為驗證**（大部分 Feature）：可逐條對應至 Laravel for Go 的 feature 測試（HTTP 呼叫、DB 斷言、跨 Workspace 隔離測試）。實作階段應把每條 Scenario 綁定到測試案例，狀態追蹤於 backlog。個別步驟的確切常數（如 `/v1` 錯誤碼命名）待實作前定案，不得在本層杜撰。
2. **現行準則/設計約束**（標示「驗證方式為…」者，如 deployment 的設計檢查、hosted source 的介面檢查）：屬部署盤點與契約檢查，**不是**功能測試。逐條判定現況或以錯誤設定驗證失敗（例如以舊 APP_KEY 呼叫應失敗），不宣稱 K8s 已驗證。

## 寫作約定

- 每份 Feature 以 `# language: zh-TW` 開頭，Scenario 只含單一行為，步驟採宣告式語言（不綁 UI 實作細節）。
- 檔頭加一行「參照：ADR-xxxx、GLOSSARY.md 術語、（若有）spec 模組 id」；對應 `spec/capability-map.md` integration module 的 feature，檔名用該 module id（如 `runtime-access.feature`），ADR 層級的 feature 不強制。
- 觸發條件（何時必須同步 BDD）在 AGENTS.md；本檔只收寫作約定。
- 重複的跨 Workspace 檢查用 `Scenario Outline` + `Examples`，不為同一規則複製多條 Scenario。
- 跨 Workspace 隔離是核心不變量：任何新資料表/儲存前綴納入時，須同步新增 `workspace-isolation.feature` 的 Examples 列（ADR-0006 後果節）。
- 未就緒 Provider/Action 的「未就緒」判定不在 BDD 內另行定義，以 `docs/provider-readiness.md`（ADR-0001）為唯一權威；`runtime-api.feature` 的 catalog 情景即引用該文件。
- Provider 批次遷移（新增 provider/action）由 `provider-batch-migration.feature` 的通用 Scenario 涵蓋，不為每個 provider 另開 Feature；只有新的 auth 類型、批次順序或可驗證規則改變時才擴充 BDD。
- 本目錄是規格文件，不是已執行的測試套件；實作完成度應以對應測試的執行結果為準，不在此宣稱「已驗證」。

## 綁定棘輪（bindings.tsv）

`tests/bdd/bindings_test.go` 會檢查每條 Scenario 是否被 Go 測試引用：

- 引用方式：測試名稱含 Scenario 名稱，或測試檔註解 `// BDD <feature 檔名> scenarios N-M`（支援 `1-3`、`1,4`）。
- 取得編號：`scripts/bdd-scenarios.sh <feature 檔名>` 會輸出 `N: Scenario 名稱`，直接對應 `scenarios N`；不要人工數。
- 沒有引用時，必須在 `tests/bdd/bindings.tsv` 留下一列 `feature<TAB>scenario<TAB>原因`（設計檢查、延後票、backlog）。
- 新增 Scenario 卻兩者都沒有會讓測試失敗；已綁定的 Scenario 若還留在 `bindings.tsv` 也會失敗，促使清單只減不增。

刻意新增未綁定 Scenario 時，在本機重跑：

```
UPDATE_BDD_BASELINE=1 go test ./tests/bdd -run TestEveryScenarioIsBoundOrBaselined
```
