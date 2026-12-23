# Provider 遷移收尾計畫

- 日期：2026-12-22（grill-with-docs 訪談定案）
- 權威來源：ADR-0001（含同日修訂）、ADR-0004、`docs/provider-readiness.md`、`docs/catalog-import-backlog.md`
- 狀態：已定案；執行時以本文件的決策為準

## 目標與範圍

- 最終目標不變：1,680 個 upstream provider 全部可呼叫（ADR-0001 的 definition of done）。
- 本計畫處理：**oauth2 以外的全部 pending provider**。含 oauth2 的 provider 一律延後（見「oauth2」節）。
- 現況（2026-12-22，`providers:backlog` 實測）：ready 179、pending 1499、blocked 2。
  - 2 個 blocked 已重分類為 pending → pending 1,501。
  - pending 中 `no_auth` 已為 0；auth 分布（有重疊計數）：api_key 1371、oauth2 114、custom_credential 75。
  - 扣除含 oauth2 的 provider 後，本計畫主線約 1,387 個。

## 決策摘要

| # | 主題 | 決策 |
|---|---|---|
| Q1 | 最終範圍 | 維持全量 1,680；不另設近期數字里程碑，逐批推進 |
| Q2 | 遷移方式 | 人工逐批遷移，每批一張 issue、一次 review |
| Q3/Q7 | 2 個 blocked | 依證據重分類為一般 pending；不擴充 executor contract |
| Q4/Q11 | 追蹤 | `docs/catalog-import-backlog.md` 為權威；每批開始時開一張 issue（checklist），批次 PR 合併時關閉 |
| Q6 | 驗證深度 | fake server feature test；不要求真實憑證 |
| Q8 | 排序 | 維持 ADR-0001：no_auth → api_key → custom_credential；每批內按 auth 注入形態分組 |
| Q9/Q15 | 批次大小 | 同質且單純（同一注入形態、無檔案/串流）：20 個；混合或含檔案/二進位/分頁等複雜行為：5–10 個 |
| Q10 | oauth2 | 暫緩，另立專案；先做 1–2 個 pilot |
| Q12 | 完成定義 | Go executor + fake server feature test + catalog import + readiness 列 ready + backlog 重生成 |
| Q13 | 紀錄落點 | 本文件；同步更新 readiness 文件與 ADR-0001 |
| Q14 | ADR 處置 | 直接修訂 ADR-0001 |

## 排序與批次

1. `no_auth`：已完成。
2. `api_key`：下一個階段。批內按注入形態分組（header、bearer、query parameter、basic、raw authorization、custom credential），沿用 Auth-Type Batch 的做法。
3. `custom_credential`。
4. `oauth2`：不在本計畫（見下）。

批次大小依 Q9/Q15 規則；每批名單取自 backlog 的 Pending 表，依序取用，避免跳號。

## 每一批的流程

1. 從 backlog 取下一組 N 個 provider，開一張 issue：範圍清單、驗證命令、完成定義。
2. 逐 provider：
   - 產生 catalog metadata：`scripts/catalog-metadata.sh <service> <out.json>`。
   - 寫 Go executor（`services/provider_<service>.go`）與 feature test（`services/provider_<service>_test.go`，fake server 覆蓋成功、provider 錯誤、輸入驗證）。
   - `catalog:import --file <out.json>`。
   - 在 `docs/provider-readiness.md` 把該 provider 列為 ready（含 actions）。
3. 重生成 backlog：`go run . providers:backlog > docs/catalog-import-backlog.md`。
4. 驗證：`go run . providers:readiness`、`go test ./services ./commands ./tests/bdd`、`sh scripts/verify.sh`。
5. 開 PR；於 `spec/provider-batch-record.md` 追加本批紀錄（新遷移、結案對照、最終計數）；合併後關閉 issue。

## 單一 provider 的完成定義

- Go executor 以原生 Go 實作（不得執行原 TS）。
- fake server feature test：成功路徑、provider 錯誤、輸入驗證。
- catalog metadata 已 import。
- readiness 文件列為 ready。
- backlog 已重生成且與 `providers:backlog` 輸出一致。
- **不做**逐個與原 TS executor 的輸出等價比對（修訂 ADR-0001 中 Q14 的嚴格解讀；等價性由 feature test 以重現的輸入/輸出承擔）。

## 已重分類的 provider

`docsend_2_pdf`（no_auth，PDF bytes）與 `imagetranslate_ai`（api_key，PNG 輸出）：

- Transit 寫入能力已存在：`ExecuteRequest.Token`、`FileService.UploadTransit`，前例為 `latchshot`、`photoroom`（測試以替換 upload 函式覆蓋）。
- 原本的 blocked 理由是 contract 缺口，已不成立；兩者照一般隊列遷移，不需新增注入機制。

## oauth2（另立專案）

- 目前 179 個 ready provider 沒有任何 oauth2 範例。
- 先做 1–2 個 pilot，打通授權流程、token 更新與 fake 測試策略，再決定放量方式。
- 含 oauth2 的 provider（約 114 個，含 api_key/oauth2 等多重 auth）在主專案完成前不動。

## 風險

- 長尾 provider 可能缺 `_reference` 來源或 metadata 生成失敗：批次開始時先檢查，失敗者留在 pending 並記錄原因。
- 多重 auth 的計數重疊：一律以「authTypes 含 oauth2 即延後」為規則。
- 手動批次的人力節奏：完成度以 backlog 的 ready 數與每批 PR 為度量。
