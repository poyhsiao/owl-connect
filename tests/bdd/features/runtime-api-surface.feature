# language: zh-TW

Feature: Runtime API  discovery、文件、事件驗證與治理表面（#289）
  作為 Agent / SDK 與 Workspace Owner
  我要透過搜尋、詳情、setup、apps/connections、文件、MCP、run log 與政策寫入端點操作 Runtime
  並維持 Workspace 隔離與可稽核性

  參照：ADR-0004（端點面與 wire 重新定義）、ADR-0006（Workspace 隔離）、ADR-0013（套件邊界）、spec/gap-inventory.md §6.5

  Background:
    Given Workspace「甲」與 Workspace「乙」各有 Runtime Token
    And catalog 保留 provider 的 auth、categories、homepage/icon、providerPermissions、followUpActions、asyncLifecycle

  Scenario: Agent 可搜尋與檢視 action 詳情及 provider setup
    When Agent 以甲的 Token 查詢 /v1/actions/search、/v1/actions/{actionId} 與 /v1/providers/{service}/setup
    Then 系統回傳符合條件的已就緒 action 與不含憑證的設定表單中繼資料
    And 無效 q 或 limit 被拒絕

  Scenario: Agent 可取得 /openapi.json、/docs 與 action agent.md
    When Agent 以甲的 Token 請求 /openapi.json、/docs 與 /api/actions/{actionId}/agent.md
    Then 系統回傳 OpenAPI 3.1 文件、離線 HTML 參照頁與 action markdown 指南

  Scenario: Agent 可列出 apps、connections 與 connection request 狀態
    When Agent 以甲的 Token 查詢 /v1/apps、/v1/connections 與 /v1/connection-requests/{id}
    Then 系統只回傳甲 Workspace 的資料且不含憑證

  Scenario: Agent 可建立與更新憑證連線
    When Agent 以甲的 Token 呼叫 connect/api-key、connect/custom-credential 與 by-id reconnect
    Then 系統驗證憑證並建立或更新甲的 Connection
    And 回應不洩漏憑證

  Scenario: MCP 提供五個 policy-aware tools 與 /mcp/tools
    When Agent 列出 /mcp/tools 並呼叫 list_apps、list_connections、search_actions、get_action_guide、execute_action
    Then 系統回傳五個工具與體現 policy 決策證據的結果

  Scenario: Slack 與 Teams 事件驗證端點驗證簽章與所屬 Workspace
    When 事件來源以專用驗證 Token 呼叫 Slack 或 Teams 事件驗證端點
    Then 系統只接受簽章有效且 appId 屬於指定 Workspace 的事件

  Scenario: Runtime JWT 可作為 Runtime API 憑證且綁定 Workspace
    When Agent 以 JWKS 驗證通過且帶 workspace_id 的 JWT 呼叫 /v1 與 /mcp
    Then 系統在該 Workspace 範圍內執行並建立 Run 紀錄
    And 其他 Workspace 的資料不可見

  Scenario: Owner 可寫入 Workspace Policy 與 Token grants，Token 不可寫入
    When 甲 Owner 以 session 權限寫入 policy 與 token grants
    Then 政策與授權生效且可編輯 blockedActions
    When Agent 以 Runtime Token 呼叫同一寫入路由
    Then 系統拒絕

  Scenario: Run log 提供篩選、分頁、詳情與 policy 決策證據
    When Agent 以甲的 Token 查詢 /api/runs 與 /api/runs/{id}
    Then 系統只回傳甲的 Run、支援篩選與 cursor 分頁，並在遭拒 Run 上呈現結構化 policy 決策

  Scenario: Idempotency 與連線別名受到驗證
    When Agent 以 Idempotency-Key、alias 或 x-oo-connector-app-id 呼叫 action
    Then 系統驗證 key 長度、input 深度與連線身分，並將 connectionId 納入指紋
    And 未知 connectionId 不回退至 default
