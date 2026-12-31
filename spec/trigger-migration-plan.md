# Trigger 遷移計畫

- 日期：2026-12-31（grill-with-docs 定案）
- 權威來源：ADR-0001（決策 4：未就緒不出現）、`docs/provider-readiness.md`（Triggers 欄）、`docs/catalog-import-backlog.md`（## Triggers 區）
- 狀態：已定案；執行時以本文件為準

## 現況

- 上游 catalog 共 36 個 trigger、33 個 provider 有 trigger；Go 已註冊 7 個 trigger executor（`feishu_app_bot.on_event`、`fireflies.on_meeting_ready`、`intercom.on_conversation_event`、`jira.on_issue_event`、`sentry.on_issue_alert`、`slackbot.on_event`、`zoom.on_recording_ready`）。
- 2026-12-31 起 `services/catalog/catalog.go` 的 `NewCatalog` 只公開有 `TriggerExecutor` 的 trigger（`Triggers` 與 `TriggerPermissions` 皆清空），未就緒 trigger 等同不存在。
- 尚未遷移：29 個 trigger、26 個 provider。

## 決策摘要

- 分批遷移，先 `integration`（既有 `TriggerExecutor`/`TriggerSource` 模式可重用）再 `poll`。
- 每批 5–6 個 provider、一張 issue（label `provider-batch`）、一個 PR。
- 完成定義：Go `TriggerExecutor` + fake HTTP server feature test（成功、簽章/輸入驗證失敗）+ `mustImportedProviderWithTrigger` 註冊 + `docs/provider-readiness.md` Triggers 欄列為 ready + `docs/catalog-import-backlog.md` 重生成。
- 驗證：`go run . providers:readiness`、`go test ./services ./commands ./tests/feature ./tests/bdd`、`sh scripts/verify.sh`。

## 批次

| 批次 | Issue | 型別 | Provider / Trigger |
|---|---|---|---|
| 1 | #316 | integration | github（`on_repo_event`、`watch_pull_request`）、gitlab（`on_project_event`）、pandadoc（`on_document_event`）、pipedrive（`on_crm_event`）、resend（`on_email_event`） |
| 2 | #317 | integration | stripe（`on_event`）、tally（`on_form_response`）、telegram（`on_update`）、vercel（`on_deployment_event`）、shopify（`on_shop_event`）、woocommerce（`on_store_event`） |
| 3 | #318 | integration | asana（`on_task_event`）、calendly（`on_booking_event`）、clickup（`on_task_event`）、typeform（`on_form_response`）、zendesk（`on_event`）、googledrive（`changes_detected`、`watch_changes`） |
| 4 | #319 | poll | airtable（`on_record_changed`）、gmail（`on_message_received`）、googlecalendar（`on_event_changed`）、googlesheets（`on_row_added`）、linear（`on_issue_changed`） |
| 5 | #320 | poll | notion（`on_database_page_event`）、one_drive（`on_item_changed`）、outlook（`on_message_received`）、slack（`on_message_posted`）、googledrive（`on_file_change`） |

## 已知與 reference 的細節差異（隨批次補）

- per-trigger poll interval（reference `triggers/common/integration.ts:30` `intervalMs`）目前沒有；`jobs/poll_triggers.go` 每分鐘全量輪詢。
- 5 頁 delivery drain、`hasMore` 型別驗證、`initialState` 還原、`providerScopeAlternatives` 檢查、source metadata schema、projection `expiresAt`、reconcile 清理路徑 URL 驗證、subscription 唯一鍵（見 `spec/gap-inventory.md` §7.1）。
