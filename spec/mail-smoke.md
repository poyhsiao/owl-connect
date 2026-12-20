# Mail IMAP/SMTP 冒煙測試（#31）

對真實 IMAP/SMTP 伺服器驗證 TLS、LOGIN、LIST 與寄信。測試檔案為
`services/mail/integration_test.go`，全部以 `MailSmoke` 命名。沒有提供環境變數時
每個測試都會在建立連線前 `t.Skip`，因此 `go test ./...` 不應碰到網路。

## 涵蓋範圍

| 測試 | 驗證 |
| --- | --- |
| `TestMailSmokeListFolders` | 對真實伺服器完成 TLS、LOGIN 與 LIST，且結果含 `INBOX`。 |
| `TestMailSmokeSendEmailWithChineseSubjectAndMultipart` | SMTP 接受中文主旨（MIME 標頭編碼）與同時含 `text`／`html` 的 multipart/alternative 訊息，回傳非空 `Message-ID` 與已接受的收件者。 |
| `TestMailSmokeMapsBadCredential` | 錯誤密碼回傳 `mail_protocol_error`（HTTP 502），訊息不含任一密碼。 |
| `TestMailSmokeMapsNetworkError` | 無法解析／連線的主機回傳 `mail_protocol_error`（HTTP 502），訊息不含密碼。 |

錯誤映射的契約：傳輸層失敗（驗證失敗、連線失敗）統一映射為
`mail_protocol_error`/502；憑證內容本身缺欄位或格式錯誤則是
`connection_credential_invalid`/422。兩者都不得在訊息中回顯明文密碼。
單元層的映射由 `services/mail/mail_test.go` 的
`TestMailProviderMapsTransportError`、`TestMailProviderKeepsProtocolRuntimeError`
與 `TestMailProviderRejectsMissingIMAPHost` 固定。

## 環境變數

| 變數 | 必填 | 說明 |
| --- | --- | --- |
| `OWL_MAIL_TEST_IMAP_HOST` | 是 | IMAP 主機。IMAP 固定使用 993 與 implicit TLS（`MailIMAPPort`）。 |
| `OWL_MAIL_TEST_SMTP_HOST` | 寄信測試 | SMTP 主機。 |
| `OWL_MAIL_TEST_EMAIL` | 是 | 登入帳號與寄件者。 |
| `OWL_MAIL_TEST_PASSWORD` | 是 | 授權碼／應用程式密碼。 |
| `OWL_MAIL_TEST_TO` | 否 | 寄信收件者，預設同 `OWL_MAIL_TEST_EMAIL`。 |
| `OWL_MAIL_TEST_SMTP_PORT` | 否 | SMTP 連接埠，預設 465（implicit TLS）。587／25 走 STARTTLS。 |
| `OWL_MAIL_TEST_SMTP_SECURE` | 否 | `true`／`false`，覆寫是否使用 implicit TLS。 |

只提供 IMAP 相關變數時，寄信測試會再跳過；讀信與錯誤映射測試仍會執行。

## 對真實信箱執行

```sh
OWL_MAIL_TEST_IMAP_HOST=imap.example.com \
OWL_MAIL_TEST_SMTP_HOST=smtp.example.com \
OWL_MAIL_TEST_EMAIL=you@example.com \
OWL_MAIL_TEST_PASSWORD='app-password' \
OWL_MAIL_TEST_TO=inbox@example.com \
go test ./services/mail -run MailSmoke -count=1 -v
```

若伺服器使用 587 STARTTLS，加上 `OWL_MAIL_TEST_SMTP_PORT=587`。

## 本地 GreenMail 流程（不需要真實信箱）

GreenMail 的預設憑證沒有 SAN，Go 的 TLS 驗證不會接受，因此先產生一組只在此次
執行信任的憑證，再掛進容器。`993`／`465` 是 client 使用的埠，對應容器的
IMAPS `3993`／SMTPS `3465`。

```sh
# 1. 產生含 localhost SAN 的自簽憑證與 PKCS#12 keystore。
openssl req -x509 -newkey rsa:2048 -nodes -days 1 \
  -keyout /tmp/greenmail-key.pem -out /tmp/greenmail-cert.pem \
  -subj '/CN=localhost' -addext 'subjectAltName=DNS:localhost,IP:127.0.0.1'
openssl pkcs12 -export -in /tmp/greenmail-cert.pem -inkey /tmp/greenmail-key.pem \
  -out /tmp/greenmail.p12 -name greenmail -passout pass:changeit

# 2. 啟動 GreenMail：使用者 smoke@localhost，密碼 secret，啟用驗證。
docker run --rm -d --name owl-mail-smoke \
  -p 993:3993 -p 465:3465 \
  -v /tmp/greenmail.p12:/home/greenmail/smoke.p12 \
  -e GREENMAIL_OPTS='-Dgreenmail.setup.test.all -Dgreenmail.hostname=0.0.0.0 -Dgreenmail.tls.keystore.file=/home/greenmail/smoke.p12 -Dgreenmail.tls.keystore.password=changeit -Dgreenmail.users=smoke:secret@localhost -Dgreenmail.users.login=email' \
  greenmail/standalone:2.1.0

# 3. 執行冒煙測試（SSL_CERT_FILE 讓 Go 信任步驟 1 的憑證）。
OWL_MAIL_TEST_IMAP_HOST=localhost \
OWL_MAIL_TEST_SMTP_HOST=localhost \
OWL_MAIL_TEST_EMAIL=smoke@localhost \
OWL_MAIL_TEST_PASSWORD=secret \
OWL_MAIL_TEST_TO=inbox@localhost \
SSL_CERT_FILE=/tmp/greenmail-cert.pem \
go test ./services/mail -run MailSmoke -count=1 -v

# 4. 清理。
docker rm -f owl-mail-smoke
```

CI 不依賴 Docker 或任何信箱；上述流程只供本機重現。

## BDD 對應

`tests/bdd/features/misc-services.feature` 的「IMAP 驗證失敗的錯誤映射」與
「無法連線郵件伺服器的錯誤映射」分別對應
`TestMailSmokeMapsBadCredential` 與 `TestMailSmokeMapsNetworkError`；
單元層對應見上一節。
