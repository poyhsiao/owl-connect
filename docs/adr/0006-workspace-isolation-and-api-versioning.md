# ADR-0006：Workspace 隔離資料模型與 Runtime API 版本策略

狀態：已接受（Round 4 Q18=A、Q19=A、Q20=A）

## 背景

多帳號系統的核心是資料隔離邊界的執行方式，以及 Runtime API（Q14 已定為重新設計、功能面對齊原專案）的版本治理方式。原專案無多租戶資料模型可援引，須新定。

## 決策

### Workspace 隔離（Q18=A）

- 單一 PostgreSQL 資料庫、共用資料表；所有 Workspace 歸屬資料表帶 `workspace_id` 欄位。
- 查詢層以全域範圍（global scope）強制注入 `workspace_id` 條件，handler 不得自行忽略；跨 Workspace 存取在查詢層即不可見（非僅在 handler 檢查）。
- 隔離相關索引以 `workspace_id` 為複合索引前綴。
- 不採 schema-per-tenant / database-per-tenant（營運與遷移成本與單機 Docker 現階段目標不符；ADR-0003 已接受此取捨）。

### Runtime API 版本策略（Q19=A）

- Runtime API 使用 `/v1` 前綴並行語意化演進：新增欄位/端點為 non-breaking；刪除/改名/改語意視為 major，開啟 `/v2` 並行提供相應遷移期（遷移期長度待營運定案，屆時另決）。
- 此策略只適用 Runtime API（actions/proxy/connections/triggers + MCP）；Console 內部 API 不做版本承諾。

### 憑證主金鑰輪替（Q20=A）

- 第一階段以一次性再加密指令支援金鑰輪替：新舊金鑰並存期間，解密舊密文並以新金鑰重加密回寫，舊金鑰驗證完成後退役。
- 細節（指令名稱、必須在停機窗口執行與否、Runtime Token hash 不受影響之確認）於實作前於對應任務中定案，不在本 ADR 展開。

## 後果

- 隔離正確性集中於查詢層一處：新增資料表時須把 `workspace_id` 全域範圍納入完成條件（以跨租戶隔離測試驗證，見 Q21）。
- `/v1` 的相容承諾與 Q14「重新設計」並存：重新設計只發生在首次交付（原專案 wire 不相容），交付之後以 `/v1` 規範約束自我演進。
