# language: zh-TW

Feature: Mail（IMAP/SMTP）整合
  作為 Workspace 成員
  我要能以 Workspace 的 Connection 使用郵件收發
  以便流程可透過同一套憑證與政策處理郵件

  參照：ADR-0001（Provider executor 分階段）

  Scenario: IMAP 收信使用 Connection 憑證
    Given Workspace「甲」有 mail Connection
    When 成員要求讀取信箱
    Then 系統以該 Connection 憑證連線 IMAP
    And 不顯示明文密碼

  Scenario: SMTP 寄信受 Runtime Policy 限制
    Given 甲的 Runtime Policy 封鎖寄信 action
    When 成員或 Agent 嘗試寄信
    Then 系統回傳 policy_denied

  Scenario: 郵件資料不跨 Workspace
    Given 乙 Workspace 存在
    When 乙的成員請求甲的郵件
    Then 系統回傳 404 或空結果
