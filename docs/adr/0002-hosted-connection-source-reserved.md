# ADR-0002：託管連接來源僅預留介面，不實作（SaaS hosted source）

狀態：已被 ADR-0012 取代（SaaS 部分；2026-12-20）

## 背景

原專案有一條遠端 SaaS 託管路徑（managed_project、SaaS project key 代持 OAuth 憑證）。新系統定位為自架的多帳號平台；平台不應持有第三方的託管金鑰，且原專案 spec 明言 Project key 才是鑑權憑證、external user ID 不是安全隔離邊界，與多租戶模型衝突。

## 決策

- **不移植** SaaS hosted source 的執行邏輯（不建立 managed_project 單例、不呼叫遠端 SaaS 執行）。
- Connection 的來源（source）保留為抽象介面概念：現行唯一實作是 self-hosted，即憑證由 Workspace 自行持有。介面須設計為日後可新增 hosted 實作而不更動 Workspace 隔離與 RBAC 模型。
- OAuth client（OAuth App）的歸屬層級（平台預設 vs Workspace 自備）尚未定案，待 Round 3 Q15。

## 後果

- 現階段 OAuth2 連接的憑證持有與刷新責任落在 Workspace（或平台預設 OAuth App，依 Q15 結果）。
- 未來若決定接入託管來源，新增的是來源實作與介面方法，不需要改資料隔離邊界。

## 更新（2026-12-21）

- OAuth client 歸屬已定案：Workspace 自備 OAuth App（ADR-0007，Q15=A）；決策節第三點不再待決。
- SaaS 部分的延後決策已由 ADR-0012 取代並交付；現況以 spec/gap-inventory.md 的更新段落與 docs/provider-readiness.md 為準。
