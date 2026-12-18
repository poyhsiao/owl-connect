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

  Scenario: SMTP 587 以 STARTTLS 升級後寄信
    Given mail Connection 的 smtpPort 為 587
    And SMTP 伺服器在明文連線上廣告 STARTTLS
    When 成員或 Agent 寄信
    Then 系統先以明文 EHLO 連線並送出 STARTTLS
    And TLS 握手完成後重新 EHLO 才送出郵件
    And 任何輸出都不含明文密碼

  Scenario: SMTP 465 直接使用隱式 TLS
    Given mail Connection 的 smtpPort 為 465
    When 成員或 Agent 寄信
    Then 系統直接以 TLS 連線 SMTP
    And 不送出 STARTTLS
