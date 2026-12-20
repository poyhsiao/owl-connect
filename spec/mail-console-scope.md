# Mail Console 範圍決策（Phase 0）

狀態：已接受
日期：2026-12-20
關聯：ADR-0010（Console 範圍）、ADR-0004（Runtime API）、issue #29 / #32、`tests/bdd/features/misc-services.feature`

本紀錄盤點上游郵件介面，並決定 Phase 0 是否在 Console 新增郵件頁面。ADR-0010 是 Console 頁面範圍的唯一權威；本紀錄不修改它，只把「郵件」這個子領域對照到既有頁面。

## 背景

#27 已實作 `mail.list_folders`、`mail.send_email` 及 policy／Workspace 隔離的 feature 測試。郵件的 web/deploy 介面依 issue 範圍延後，需要明確盤點與決策，避免留下「以後再說」的模糊地帶。

## 盤點證據

### 上游 Web（`_reference/web`）

上游沒有任何郵件專屬頁面、路由或元件。Console 的可見範圍就是 ADR-0010 列出的七個頁面（overview、providers、oauth-apps、actions、runs、access、resources）加上成員／角色與 Workspace 設定。郵件在上游 web 只以兩種形式出現：

- Provider 目錄中的一般條目：`_reference/web/src/model.ts:292`（`gmail`）、`:317`（`mailchimp`）等。
- 分類文案：`_reference/web/src/locales/en.json:279` 的 communication 類別描述（Messaging, email, meetings, docs, drives, and knowledge bases）。

連線設定不是郵件專屬表單，而是 Providers 頁依 provider definition 的 auth 欄位通用渲染（`_reference/web/src/providers-page.tsx:1744-1745` 取得 `credentialFieldsFor(auth)`，`:1820-1824` 以 `custom_credential` 送出）。也就是說，上游的「郵件連線設定」等同「在 Providers 頁對 `generic_imap`、`gmail` 等 provider 建立 Connection」，沒有另一個頁面。

寄信與資料夾瀏覽在上游 web 沒有郵件專屬介面；它們是 provider Actions，由 Actions 頁的通用 Run Action 對話框（`_reference/web/src/actions-page.tsx` 的 `RunActionModal`，POST `/v1/actions/${action.id}`，含 JSON 輸入編輯器與 Connection 選擇器）、Runtime API 或 MCP 呼叫，並在 Runs 留下稽核紀錄。本專案的 Console 依 ADR-0010 沒有這個通用 runner，因此在本專案只能經 Runtime API／MCP 執行。

### 上游 Server（`_reference/src/server` 與郵件核心）

郵件能力集中在 `_reference/src/mail/imap-smtp/` 與各 provider（`generic_imap`、`gmail`、`qq_mail`、`netease_mail` 等），沒有郵件專屬 HTTP 路由；一律走通用的 `/api/connections`、`/api/providers` 與 `/v1/actions/<service>.<action>`（見 `_reference/src/server/connect-server.test.ts` 的通用連線與 action 測試）。

上游 IMAP/SMTP 核心對外提供的 action（`_reference/src/mail/imap-smtp/actions.ts:8-9`）：`send_email`、`list_folders`、`search_emails`、`get_email`、`download_attachment`、`mark_email_read`、`mark_email_unread`、`move_email`、`delete_email`、`get_folder_status`、`reply_email`、`forward_email`。預設連線為 IMAP 993 / SMTP 465，可設定 587（`_reference/src/mail/imap-smtp/config.ts`、`_reference/src/providers/generic_imap/config.ts`）。

`generic_imap` 的連線欄位（`_reference/src/providers/generic_imap/definition.ts`）是 `email`、`password`、`imapHost`、`smtpHost`、`smtpPort`，並以 `list_folders` 作為連線測試 action。這些欄位由 Providers 頁通用表單呈現，不需要郵件專屬 UI。

### 本專案現況

- 連線設定：`/console/connections`（`routes/web.go:78-82`）已提供建立 Connection Request 與更新 credential；`/console/providers` 讀取 catalog。
- 執行：Runtime API `/v1/actions/mail.<action>`（`services/mail.go` 定義 `MailService` 與 12 個 action id：寄信、資料夾與訊息讀取、附件下載、標記已讀／未讀、移動、刪除、資料夾狀態、回覆與轉寄）；MCP 走同一套 action 名稱。
- 稽核：`/console/runs` 顯示 Run 紀錄。
- 權限：`models/permission.go` 沒有郵件專屬 permission；目前以 `connections.read/write`、`runs.read` 與 Runtime Policy 覆蓋。
- BDD：`misc-services.feature` 的郵件場景全部是 runtime 行為（IMAP 憑證、policy 封鎖寄信、Workspace 隔離、STARTTLS、驗證失敗、cc/bcc/replyTo、465 隱式 TLS），沒有任何 Console UI 場景。
- 部署設定：`MAILPIT_ENDPOINT`（`bootstrap/app.go:55-56`、`.env.example:54`）是本系統寄送驗證信等交易郵件的 mailer，與 Workspace 的 mailbox Connection 是兩件事；mailbox 憑證存放在 Connection，不是部署環境變數。

## 決策

**Phase 0 不新增任何郵件 Console 頁面或產品程式碼。**

逐一檢視 issue 提到的三個候選：

| 候選頁面 | 決定 | 理由 |
| --- | --- | --- |
| 連線設定 | 不做 | 已由 `/console/connections`（credential 更新／建立請求）與 `/console/providers` catalog 覆蓋；上游同樣沒有郵件專屬設定頁。 |
| 寄信 | 不做 | 屬 provider Action（`mail.send_email`），由 Runtime API／MCP 呼叫並受 Runtime Policy 管制；Console 不是執行入口。BDD 也只要求 runtime 行為。 |
| 資料夾瀏覽 | 不做 | 同上（`mail.list_folders` 等 read actions）；需要互動式信箱瀏覽器是新的產品範圍，ADR-0010 未包含。 |

主要理由：

1. ADR-0010 明確列出 Phase 0 的 Console 頁面，郵件不在其中；新增頁面需先修訂 ADR。
2. 上游沒有可移植的郵件頁面或元件，唯一可參考的是通用 Providers／Connections 流程。
3. `misc-services.feature` 只描述 runtime 行為，沒有任何 UI 場景，依 issue 要求「若無 BDD 或既有 Console 流程需要，就明確不做」。
4. 新增頁面會需要新的 permission、路由、i18n 字串與前端測試，卻只重複既有通用頁面的能力。

## 後果

- 使用者以 Connections 頁管理 mailbox 憑證，以 Runtime API／MCP 使用寄信與資料夾瀏覽，並在 Runs 頁稽核。
- 沒有新增路由、permission、前端頁面或 i18n 字串；`go test ./...` 與既有 npm 檢查維持不變。
- 若未來要提供互動式信箱瀏覽，應先提出 ADR 修訂 ADR-0010，並定義郵件專屬權限（例如 `mail.read`）與 Runtime Policy 的關係。

## 重新評估的觸發條件

- 上游新增郵件專屬 Console 頁面或 BDD 出現 Console 場景。
- 產品要求「在 Console 內直接收發信」或需要郵件專屬權限。
- Connections 通用表單無法表達 mailbox 的連線測試或欄位驗證需求。
