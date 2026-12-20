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
    And 伺服器廣告 AUTH 時以 AUTH PLAIN 驗證
    And 任何輸出都不含明文密碼

  Scenario: SMTP 驗證失敗清楚回報
    Given SMTP 伺服器要求 AUTH PLAIN
    And mail Connection 的 authorizationCode 錯誤
    When 成員或 Agent 寄信
    Then 系統回傳清楚的驗證失敗錯誤
    And 錯誤訊息不含明文密碼

  Scenario: IMAP 驗證失敗的錯誤映射
    Given mail Connection 的 authorizationCode 錯誤
    When 成員或 Agent 要求讀取信箱
    Then 系統回傳 mail_protocol_error
    And 錯誤訊息不含明文密碼

  Scenario: 無法連線郵件伺服器的錯誤映射
    Given mail Connection 指向無法連線的 IMAP 伺服器
    When 成員或 Agent 要求讀取信箱
    Then 系統回傳 mail_protocol_error
    And 錯誤訊息不含明文密碼

  Scenario: 寄信可帶副本與回覆地址
    Given 寄信輸入包含 cc、bcc 與 replyTo
    When 成員或 Agent 寄信
    Then cc 與 bcc 位址都收到 RCPT
    And 訊息標頭包含 Cc 與 Reply-To
    And bcc 位址不出現在標頭

  Scenario: SMTP 465 直接使用隱式 TLS
    Given mail Connection 的 smtpPort 為 465
    When 成員或 Agent 寄信
    Then 系統直接以 TLS 連線 SMTP
    And 不送出 STARTTLS
