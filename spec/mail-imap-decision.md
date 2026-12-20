# Mail IMAP 傳輸層決策：擴充內建最小客戶端

- 狀態：已採納
- 對應：issue #29、`misc-services.feature`、`services/mail_protocol.go`

## 背景

`services/mail_protocol.go` 目前以 Go 標準庫實作最小 IMAP/SMTP 客戶端：
IMAP 隱式 TLS 993、`LOGIN`、`LIST`；SMTP 隱式 TLS 465 或 STARTTLS。
issue #29 要求補齊上游 `_reference/src/mail/imap-smtp/actions.ts` 的其餘 10 個
action：`search_emails`、`get_email`、`download_attachment`、`mark_email_read`、
`mark_email_unread`、`move_email`、`delete_email`、`get_folder_status`、
`reply_email`、`forward_email`。

## 決策

擴充 `services/mail_protocol.go` 的內建 IMAP 客戶端（實作集中於
`services/mail_imap.go`），不引入 `emersion/go-imap`。

## 理由

1. 既有 TLS 撥號、`LOGIN`、`LIST` 與 SMTP 憑證處理已在本專案內，換套件要重寫
   並重新驗證既有 5 條 mail BDD，收益有限。
2. 所需命令面很小：`SELECT`/`EXAMINE`、`UID SEARCH`、`UID FETCH`、`UID STORE`、
   `UID MOVE`（含 `COPY` + `\Deleted` + `EXPUNGE` 後備）、`STATUS`。
3. `emersion/go-imap` v1 已進入維護模式，v2 仍在演進；兩者都還要自行對應
   envelope、MIME 與 attachment 中介資料，並自建 TLS 假伺服器測試。
4. 本專案的郵件測試以本機 TLS 假伺服器逐行驗證 wire 行為
   （`services/mail_smtp_test.go`、`tests/feature/mail_starttls_test.go`）。
   自持客戶端能精確斷言送出的命令與 literal 處理。
5. 維持單一 binary、零新增依賴，符合 Runtime Policy 與 Workspace 隔離不需改動的
   前提。

## 後果

- 由本專案負責解析 IMAP literal、`BODYSTRUCTURE` 與 MIME 訊息；以標準庫
  `net/mail`、`mime/multipart` 降低風險。
- 訊息本文有抓取上限（`MailMessageFetchByteLimit`），文字超出預算時回報
  `truncated`。
- 附件下載上限與 transit file 儲存上限一致
  （`MailAttachmentDownloadByteLimit = FileService.MaxFileBytes`），下載後一定
  存得進 Workspace 的 transit file。
- IMAP 客戶端在配置記憶體前即以每次操作的預算拒絕過大的 server literal
  （`imapClient.maxLiteral`）；超出抓取上限的訊息會以 `mail_protocol_error`
  失敗，而不是先完整緩衝再解析。
- 0 byte 的附件無法存成 transit file（`FileService` 要求非空內容），
  `download_attachment` 明確回報 `file_invalid`。
- `download_attachment` 沿用既有的 Workspace transit file 機制，執行時需要
  Runtime Token；憑證永不進入輸出或 log。
- 未實作 `IDLE`、`CONDSTORE`/`QRESYNC`、`XOAUTH2` 與外寄附件（上游以
  `contentUrl` 抓取）。需要時再評估導入成熟套件。
