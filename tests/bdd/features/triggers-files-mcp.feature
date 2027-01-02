# language: zh-TW

Feature: Trigger、Webhook、檔案與 MCP 介面
  作為 Agent 與第三方系統
  我要使用已就緒 Provider 的 Trigger、檔案傳輸與 MCP 介面
  以便事件與工具呼叫能以正確授權方式進行

  參照：ADR-0008（Trigger 三操作、S3 相容儲存、MCP 雙 transport、webhook HMAC 簽名）

  Background:
    Given Workspace「甲」有 Runtime Token 與一個已就緒 Provider
    And 該 Provider 的 Trigger 已就緒

  Scenario: webhook receive 以 HMAC 簽名驗證授權（非 Runtime Token）
    Given 外部系統以正確 HMAC 簽名 POST 到該 Trigger 的 receive 端點
    When 系統驗證簽名
    Then 系統接受事件並以綁定的 Workspace/Connection 處理
    And 系統不要求 Runtime Token

  Scenario: webhook 簽名錯誤被拒絕
    Given 外部系統以錯誤 HMAC 簽名 POST 到 receive 端點
    When 系統驗證簽名失敗
    Then 系統拒絕且不處理事件

  Scenario: poll 由排程 job 依 checkpoint 輪詢
    Given Trigger 設定為 poll 類型且已建立持久化 checkpoint
    When 排程 job 到期執行
    Then 系統以該 checkpoint 輪詢並推進 checkpoint
    And Agent 以 Runtime Token 訂閱時，受 allowedTriggers 限制

  Scenario: 檔案內容存 S3 相容儲存並隔離於 Workspace 前綴
    Given 已上傳檔案屬於 Workspace 甲
    When 系統儲存檔案內容
    Then 內容寫入 S3 相容儲存的甲專屬前綴
    And 乙 Workspace 不可讀取該檔案

  Scenario: 非 active 的 Connection 不執行 Trigger
    Given 一筆 Trigger 綁定於 retired 或 reauth_required 的 Connection
    When webhook 觸發該 Trigger
    Then 回應 connection_inactive
    And 不以過期憑證執行 provider action

  Scenario: MCP 雙 transport 沿用 Runtime Token 授權
    Given Agent 透過 HTTP/SSE 或 stdio 連到 MCP 端點
    When Agent 以甲的 Runtime Token 呼叫 MCP 工具
    Then 系統以甲的 Workspace 執行並建立 Run 紀錄
    And 未授權的 Token 在任一 transport 都被拒絕

  Scenario: Provider 事件來源以提供者原生簽章驗證
    Given 外部系統以 Slack、Zoom、Intercom、Sentry 或 Feishu 的原生簽章格式送出事件
    When 系統執行事件來源 receive
    Then 系統驗證簽章並回傳正規化事件或 challenge
    And 無效簽章被拒絕

  Scenario: poll 截斷時以上限事件的 cursor 推導 checkpoint
    Given Provider 一次回傳超過 100 筆事件且上游 nextCursor 已過期
    When 系統正規化 poll 頁面
    Then 頁面保留前 100 筆事件並標記 hasMore
    And checkpoint 指向第 100 筆事件的 cursor

  Scenario: 沒有任何 cursor 時 poll checkpoint 不推進
    Given Provider 回傳的事件與頁面都沒有 cursor
    When 系統正規化 poll 頁面
    Then checkpoint 不推進
