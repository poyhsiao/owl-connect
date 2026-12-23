# Provider 批次紀錄：GitHub Issues 批次（PR #174）

- 日期：2026-12-22
- PR：#174（`integration/github-issues-batch` → `main`）
- 分支：`integration/github-issues-batch`（HEAD `48b7db5`）
- 依據：ADR-0001（全量移植）、ADR-0004（provider readiness 為權威）

## 本批新遷移的 provider（10）

| Provider | Issue |
|---|---|
| avochato | #163 |
| tailscale | #164 |
| stack_ai | #165 |
| ocr_web_service | #166 |
| hotjar | #167 |
| rocket_chat | #168 |
| one_page_crm | #169 |
| flexmail | #170 |
| gagelist | #171 |
| elasticsearch | #172 |

## 已遷移、逐票對照上游後結案（13）

cloudflare_docs（#139）、paypal（#144）、krispcall（#145）、walmart_marketplace（#146）、cloudflare_worker（#150）、cloudflare_email_routing（#152）、fivetran（#156）、unpaywall（#157）、okta（#158）、cubox（#159）、ozon（#160）、twitter（#161）、bitwarden（#162）。

## 後續修正

- baseUrl provider 的私有位址檢查缺口：#140（taiga）、#143（odoo）、#147（mautic）、#148（clickhouse）；主機名稱先解析再檢查（`2b7f801`）。
- 既有 provider 缺少 action 等價測試：#149（twilio）、#151（sage_sales_management）、#153（dataforseo）、#154（youzan）、#155（captainbi）。
- MCP client invalid JSON 與 tool error 對應測試：#138（`5c1fe92`）。
- typed-nil request body 被送出成 JSON `null`：無對應 issue；改為不送 body（`996a546`）。

## 最終計數（2026-12-22 實測）

- `go vet ./...`：通過。
- `go test ./services ./commands ./tests/bdd`：全綠（三包皆不需資料庫）。
- `go run . providers:readiness`：`Public providers: 181; imported assets: 179; ready imported: 179`。
- `go run . providers:readiness --backlog`：`Upstream providers: 1680; ready: 179; pending: 1499; blocked: 2`。
- `docs/catalog-import-backlog.md` 與重新產生的輸出逐字相同。

## 與 #141 預期值的差異

#141 撰寫時預期 151 public／149 imported，backlog 149 ready／1,529 pending／2 blocked。實測為 181／179 與 179／1,499／2：三組對應計數各相差 30，其餘（blocked 2）不變。issue 文字已過時，未依過時數字調整任何文件或程式。

## Provider 批次：api_key 批次 1（20 個，#177）

- 日期：2026-12-22
- Issue：#177（`provider-batch`, `ready-for-agent`）
- 分支：`ticket/177-api-key-batch-1`（基底 `integration/provider-migration`，HEAD `2c36a57`）
- 依據：`spec/provider-migration-plan.md`（Q9/Q15 同質且單純：同一注入形態、無檔案／串流／分頁）

## 本批新遷移的 provider（20）

全部為 `authTypes: ["api_key"]`、單一憑證、API key 走 query parameter，且遷移的 action 無檔案上傳／下載、串流或分頁行為：

| Provider | Service | 注入參數 |
|---|---|---|
| AddressZen | addresszen | `api_key`（key 查詢另以路徑帶入） |
| Calendarific | calendarific | `api_key` |
| Countdown API | countdown_api | `api key` |
| Fixer | fixer | `access_key` |
| GenderAPI.io | genderapi_io | `key` |
| IP2Location.io | ip2location | `key` |
| IPGeolocation.io | ipgeolocation_io | `apiKey` |
| ipstack | ipstack | `access_key` |
| Lingvanex Translation API | lingvanex_translation_api | `key` |
| MailboxValidator | mailbox_validator | `key` |
| OpenCage | opencage | `key` |
| OptimoRoute | optimoroute | `key` |
| Positionstack | positionstack | `access_key` |
| RealPhoneValidation | realphonevalidation | `token` |
| Route4Me | route4me | `api_key` |
| ScraperAPI | scraperapi | `api_key` |
| Scrapfly | scrapfly | `key` |
| ScrapingBee | scrapingbee | `api_key` |
| Weatherbit | weatherbit | `key` |
| Similarweb | similarweb_digitalrank_api | `api_key` |

每個 provider 皆有原生 Go executor（`services/provider_<service>.go`）與 fake server feature test（`services/provider_<service>_test.go`，涵蓋成功、provider 錯誤、輸入驗證、憑證驗證），並已 import catalog metadata、註冊於 `services/catalog.go`、列為 ready。

## 最終計數（2026-12-22 實測）

- `go run . providers:readiness`：`Public providers: 203; imported assets: 201; ready imported: 201`（較批次前 +20）。
- `go run . providers:readiness --backlog`：`Upstream providers: 1680; ready: 201; pending: 1479; blocked: 0`。
- `docs/catalog-import-backlog.md` 與重新產生的輸出逐字相同。
- `go test ./services ./commands ./tests/bdd`：全綠。
- `sh scripts/verify.sh`：通過。
