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

  Scenario: 搜尋信件回傳摘要
    Given mail Connection 可連線 IMAP
    When 成員或 Agent 以資料夾、寄件人、主旨或日期條件搜尋
    Then 系統回傳符合條件的郵件摘要
    And 結果依 UID 由新到舊排序
    And 超過 limit 時提供下一頁游標
    And 不顯示明文密碼

  Scenario: 讀取單封信件不標記已讀
    Given mail Connection 可連線 IMAP
    When 成員或 Agent 讀取指定 UID 的信件
    Then 系統回傳主旨、寄件人、收件人與本文
    And 系統以 PEEK 讀取，不改變 Seen 旗標
    And 附件只回傳中介資料

  Scenario: 下載附件存為 transit file
    Given mail Connection 可連線 IMAP
    When 成員或 Agent 下載指定 UID 的附件
    Then 系統把附件內容存為 Workspace 的 transit file
    And 回傳檔案 id 與下載路徑
    And 不顯示明文密碼

  Scenario: 標記信件已讀或未讀
    Given mail Connection 可連線 IMAP
    When 成員或 Agent 把指定 UID 標記為已讀或未讀
    Then 系統以 UID STORE 增減 Seen 旗標
    And 回傳該訊息目前的 read 狀態

  Scenario: 移動信件
    Given mail Connection 可連線 IMAP
    When 成員或 Agent 把指定 UID 移到目標資料夾
    Then 系統以 UID MOVE 移動訊息
    And 伺服器不支援 MOVE 時改用 COPY、標記刪除與 EXPUNGE
    And 伺服器支援 UID EXPUNGE 時只清除該訊息
    And 伺服器不支援 UID EXPUNGE 時，EXPUNGE 會一併清除其他已刪除訊息
    And 回傳來源、目標與 moved 狀態

  Scenario: 移動信件受 Runtime Policy 限制
    Given 甲的 Runtime Policy 封鎖移動信件 action
    When 成員或 Agent 嘗試移動信件
    Then 系統回傳 policy_denied

  Scenario: 刪除信件
    Given mail Connection 可連線 IMAP
    When 成員或 Agent 刪除指定 UID 的信件
    Then 系統標記刪除並 EXPUNGE 該訊息
    And 回傳 deleted 狀態

  Scenario: 讀取資料夾狀態
    Given mail Connection 可連線 IMAP
    When 成員或 Agent 讀取資料夾狀態
    Then 系統回傳訊息數、未讀數、UIDNEXT 與 UIDVALIDITY
    And 缺少的計數以 null 表示

  Scenario: 回覆信件
    Given mail Connection 可收發信件
    When 成員或 Agent 回覆指定 UID 的信件
    Then 系統以原信寄件者為預設收件人並排除自己的位址
    And 主旨加上 Re: 前綴
    And 訊息包含 In-Reply-To 與 References
    And 引用原信內容
    And 不顯示明文密碼

  Scenario: 轉寄信件
    Given mail Connection 可收發信件
    When 成員或 Agent 轉寄指定 UID 的信件
    Then 系統寄給指定的收件人
    And 主旨加上 Fwd: 前綴
    And 訊息包含轉寄標頭與原信內容
    And 不顯示明文密碼
