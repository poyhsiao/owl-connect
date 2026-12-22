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
