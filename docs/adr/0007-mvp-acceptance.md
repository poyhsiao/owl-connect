# ADR-0007：MVP（Phase 0 核心）驗收判準

狀態：已接受（Round 4 Q21=A）

## 背景

ADR-0001 定義分階段全量移植；Phase 0 為核心（多帳號隔離 + RBAC + Runtime API 骨幹）。需一份可逐項勾稽的完成判準，避免以頁面或 API 齊全程度主觀宣稱完成。

## 決策

Phase 0 完成定義為下列端到端流程全部跑通，且全程自動化測試（跨 Workspace 隔離測試必須全綠）：

1. 使用者註冊（pending 狀態）→ SuperAdmin 核准 → 自動建立個人 Workspace 並成為 Owner。
2. Workspace 內角色/權限分配：以 Permission 判斷授權（Owner/Admin/Member/Viewer 範本或自訂角色）。
3. 設定 Workspace 自備 OAuth App（Q15=A）。
4. 建立 Connection（api_key 類型一種）。
5. 發行 Runtime Token（Q4=A：歸屬 Workspace、明文僅顯示一次、只存 hash）。
6. 以 Runtime Token 呼叫一個 action（`no_auth` 或 `api_key` 類型的已實作 executor，Q17=A 順序）。
7. 跨 Workspace 隔離測試全綠：任一 Workspace 的成員/Token 對另一 Workspace 的 Connections、OAuth Apps、Runtime Tokens、Runs、Runtime Policy 皆不可見、不可存取（SuperAdmin 亦然，見 GLOSSARY.md）。

## 後果

- 驗收以流程判準而非頁面/API 清單判準；Console 頁面範圍（對齊原專案哪些頁）由 Round 5 Q22 定案後補入本 ADR。
- Provider 覆蓋率不屬 Phase 0 驗收（屬 Phase 1+，以 provider-readiness 文件與 backlog 追蹤）。
