# language: zh-TW

Feature: Runtime Token 範圍與 Runtime Policy 疊層
  作為 Workspace Owner
  我要限制每個 Runtime Token 可用的 Connection、Proxy 與 Trigger
  以便 Token 外洩時的影響範圍最小化

  參照：GLOSSARY.md（Runtime Token Scope / Runtime Policy）、ADR-0006、ADR-0012（待定）

  Background:
    Given Workspace「甲」有 Connection「甲-甲」與「甲-乙」
    And 甲有一個 Runtime Token 僅允許 Connection「甲-甲」

  Scenario: Token 只能使用 allowedConnections 內的 Connection
    When Agent 以該 Token 呼叫「甲-甲」的 action
    Then 系統允許執行
    When Agent 以該 Token 呼叫「甲-乙」的 action
    Then 系統回傳 policy_denied

  Scenario: Workspace Policy 封鎖優先於 Token 授權
    Given 甲的 Runtime Policy 封鎖了該 Token 允許的 action
    When Agent 以該 Token 呼叫該 action
    Then 系統回傳 policy_denied
    And 不建立成功的 Run

  Scenario: Token 過期或撤銷後不可使用
    Given 該 Token 已撤銷
    When Agent 以該 Token 呼叫任何端點
    Then 系統回傳 401
    And 不建立 Run

  Scenario: Proxy 存取受 allowedProxies 限制
    Given 該 Token 未允許任何 Proxy
    When Agent 以該 Token 呼叫 proxy 端點
    Then 系統回傳 policy_denied

  Scenario: Workspace Policy 與 Token 授權皆透過列出方式檢視
    When 甲 Owner 開啟 access 頁
    Then 頁面顯示 Workspace Policy 與各 Token 的允許範圍
    And 不顯示其他 Workspace 的 Policy 或 Token

  Scenario: 受限 Token 只能重連 allowedConnections 內的 Connection
    Given 該 Token 僅允許 Connection「甲-甲」
    When Agent 以 by-id 端點重連「甲-乙」的憑證
    Then 系統回傳 policy_denied
    And 「甲-乙」的憑證維持不變

  Scenario: Proxy 封鎖規則 `<service>.*` 涵蓋服務本身
    Given Workspace Policy 封鎖了 Proxy 規則 `<service>.*`
    When Agent 以該 Token 呼叫該服務的 proxy 端點
    Then 系統回傳 policy_denied

  Scenario: 已開啟的 MCP 工作階段重新載入 Token 授權
    Given Agent 已用該 Token 開啟 MCP 工作階段
    When Owner 更新該 Token 的 blockedActions
    Then 後續工具呼叫依最新授權拒絕
    And 不建立成功的 Run

  Scenario: JWT 過期後 MCP 工作階段拒絕工具呼叫
    Given Agent 以未過期的 Runtime JWT 開啟 MCP 工作階段
    When JWT 過期後 Agent 呼叫工具
    Then 系統拒絕且不建立 Run

  Scenario: 合成 JWT 主體須有明確的 Workspace/Deployment allowlist
    Given Agent 以未過期的 Runtime JWT 存取尚未設定 allowlist 的 Workspace
    When Agent 執行 action 或選用 Connection
    Then 系統回傳 policy_denied
    And Workspace Policy 明確允許該 action 與 Connection 後才可執行

  Scenario: Owner 可在 Console 編輯 Workspace Policy
    When 甲 Owner 儲存新的 Workspace Policy 規則
    Then Workspace Policy 更新為新規則
    And 回應包含完整規則清單

  Scenario: Owner 可建立含授權範圍的 Runtime Token
    When 甲 Owner 建立 Runtime Token 並指定 action、proxy 與 connection 授權
    Then 系統儲存所有授權清單

  Scenario: 建立 Runtime Token 時拒絕無效的規則
    When 甲 Owner 以無效的規則建立 Runtime Token
    Then 系統回傳 422
    And 不建立 Token

  Scenario: Owner 可更新 Token 的 grants
    When 甲 Owner 儲存 Token 的 blockedActions 與 allowedConnections
    Then Token 授權更新為新設定
    And 回應包含更新後的授權清單

  Scenario: access 頁提供目前 Workspace 的 policy 脈絡
    When 甲 Owner 開啟 access 頁
    Then 頁面提供目前 Workspace 的 provider 與 connection 選項
    And 頁面顯示部署層規則與每個 Token 的授權清單

  Scenario: tokens 頁提供目前 Workspace 的 token 授權脈絡
    When 甲 Owner 開啟 tokens 頁
    Then 頁面顯示每個 Token 的授權清單與可選 connection
