# ADR-0008：檔案儲存、Trigger 深度與 MCP Transport

狀態：已接受（Round 5 Q22=A、Q23=B、Q24=A、Q25=A、Q26=A+Mailpit）

## 背景

Phase 0 範圍除核心 runtime 與 RBAC 外，還包含 Console 頁面、檔案操作、Trigger 行為與 MCP 介面——皆為原專案已實作、且與多帳號/RBAC 交互的面。

## 決策

### Console 頁面範圍（Q22=A）

- 對齊原專案 7 頁（overview、providers、oauth-apps、actions、runs、access、resources）並新增：成員/角色（RBAC）管理頁、註冊審核（pending 清單）頁、Workspace 切換器。
- RBAC 頁須支援自訂角色（Q3=C 的落點）；審核頁僅 Platform SuperAdmin 可見（核准權不委派，見 GLOSSARY.md）。

### File / Storage（Q23=B，取代原建議）

- 檔案內容採 **S3 相容儲存**（開發期 MinIO、生產期任意 S3 相容服務皆可）；本機檔案系統不作為檔案內容儲存後端。
- Workspace 隔離落實於儲存前綴（bucket prefix 或 per-workspace prefix 約定，細節實作前定案），與 ADR-0006 的資料隔離同級要求。
- 此決策改變 ADR-0003 約束 1 的表述（已同步修正該 ADR）：單機部署以 MinIO sidecar 提供 S3 相容儲存，仍屬 docker compose 單機形態。

### Trigger / Webhook（Q24=A）

- 三種操作全做，與原專案行為對齊：poll（排程 job 輪詢）、webhook receive（HMAC 簽名驗證的入站端點）、stateful checkpoint（持久化狀態，上限沿用原專案口徑：100 events/page、webhook body 64KiB / JSON 160KiB）。
- Webhook 公開端點以簽名驗證授權（非 Runtime Token），歸屬 Workspace 由簽名綁定的 Connection/Subscription 決定；Runtime Token 的 allowedTriggers（Q4=A）管制的是「以 token 訂閱/管理觸發器」的面，不取代 webhook 簽名驗證。此區分須於實作文件中明示。

### MCP Transport（Q25=A）

- HTTP/SSE 與 stdio 雙 transport；授權沿用 Runtime Token（歸 Workspace，Q4=A）。不移植原專案 Cloudflare 版獨立 MCP OAuth scope 機制（其授權面與新系統 Runtime Token 模型重疊；日後若需外部 IdP 授權 MCP，另行決策）。

### 通知管道（Q26=A + 開發期 Mailpit）

- 註冊審核通知以 Email 為主（站方設定 SMTP）；未設定 SMTP 時以站內通知代替（Console pending 清單）。
- 傳送實作採 Laravel for Go 既有 mail 子系統；`MAIL_MAILER` 等既有環境設定沿用（見 .env.example）。
- **開發/測試期使用 Mailpit** 作為 SMTP 收集容器（docker compose 服務，收件攔截、不外寄）；production 以站方 SMTP 為準。

## 後果

- 單機部署增加一個 MinIO 服務（檔案）與一個 Mailpit 服務（開發期 mail 收集），皆為 compose 服務，不改變 app 的無狀態約束（ADR-0003）。
- Trigger 與 MCP 納入 Phase 0 骨幹範圍；未就緒 Provider 的 triggers 同樣依 Q13=B 不出現在介面中（文件+backlog 追蹤）。
- ADR-0007（MVP 驗收）第 3 點「設定 Workspace 自備 OAuth App」的頁面落點即 Q22 的 oauth-apps 頁；其餘頁面（runs/access 等）的驗收細節隨實作任務拆解時補述。
