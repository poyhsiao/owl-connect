# language: zh-TW

Feature: Run 稽核與保留
  作為 Workspace Owner
  我要每次執行都有完整的 Run 紀錄並有保留期限
  以便能追溯誰在何時以何種途徑執行了什麼

  參照：GLOSSARY.md（Run）、ADR-0004、ADR-0006

  Background:
    Given Workspace「甲」有一個 Runtime Token 與一個已就緒 action

  Scenario: Run 記錄 caller 與 service
    When Agent 以 HTTP 呼叫該 action
    Then Run 的 caller 為 http
    And Run 記錄該 action 所屬 service
    When Agent 透過 MCP 呼叫該 action
    Then Run 的 caller 為 mcp

  Scenario: 失敗的呼叫也留下 Run
    Given 該 action 因 Connection 失效而失敗
    When Agent 呼叫該 action
    Then Run 狀態為 failed
    And Run 摘要不包含明文憑證

  Scenario: 相同 idempotency key 重放不重複執行
    When Agent 以 idempotency key「k1」呼叫該 action
    And Agent 以相同 key「k1」再次呼叫
    Then 第二次回傳與第一次相同的回應
    And 只存在一筆對應的 Run

  Scenario: Run 依保留期限清理
    Given 一筆 Run 的建立時間早於保留期限
    When 保留清理工作執行
    Then 該 Run 被刪除
    And 未過期的 Run 仍保留

  Scenario: Run 不可跨 Workspace 讀取
    Given 乙 Workspace 存在
    When 乙的 Member 請求甲的 Run
    Then 系統回傳 404 或空結果
