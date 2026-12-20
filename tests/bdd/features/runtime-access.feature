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
