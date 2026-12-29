# language: zh-TW

Feature: Trigger 訂閱與 Trigger Policy
  作為 Agent 與第三方系統
  我要以受控的訂閱方式接收 Trigger 事件
  以便 Token 只能訂閱被允許的 Trigger

  參照：GLOSSARY.md（Trigger / Runtime Token Scope）、ADR-0008

  Background:
    Given Workspace「甲」有 Runtime Token 與一個 Trigger

  Scenario: 訂閱必須經 allowedTriggers 授權
    Given 該 Token 的 allowedTriggers 包含該 Trigger
    When Agent 以該 Token 訂閱該 Trigger
    Then 訂閱建立成功
    And 其他 Workspace 看不到該訂閱

  Scenario: 未授權的 Trigger 訂閱被拒
    Given 該 Token 的 allowedTriggers 為空
    When Agent 訂閱該 Trigger
    Then 系統回傳 policy_denied

  Scenario: Workspace Policy 封鎖 Trigger 優先
    Given 甲的 Runtime Policy 封鎖該 Trigger
    When Agent 訂閱該 Trigger
    Then 系統回傳 policy_denied

  Scenario: Webhook 事件只投遞給對應訂閱
    Given 甲與乙各有一個 Trigger 訂閱
    When 外部系統以甲的 HMAC 簽名送出事件
    Then 只有甲的訂閱收到事件
    And 乙的訂閱不受影響

  Scenario: Trigger Run 的輸入與錯誤去識別化
    Given Trigger 執行收到含憑證形狀的輸入或 Provider 錯誤
    When Trigger 執行並記錄 Run
    Then Run 的 Service 為該 Provider
    And Run 的摘要與錯誤訊息不含明文憑證

  Scenario: Trigger checkpoint 持久化且隔離
    Given Trigger 為 poll 類型
    When 排程 job 輪詢並推進 checkpoint
    Then checkpoint 持久化於資料庫
    And checkpoint 只屬於該 Trigger 的 Workspace

  Scenario: Provider Trigger 權限指引依 Provider 回傳
    Given 已就緒的 Provider 宣告 triggerPermissions
    When Runtime Token 查詢該 Provider 的 trigger-permissions
    Then 系統回傳觸發器權限指引與 requiredScopes
    And 未帶 Token 的請求被拒絕

  Scenario: Provider Trigger 事件來源操作受 Token scope 與 Workspace 隔離
    Given Runtime Token 的 allowedTriggers 包含事件來源 Trigger
    When Agent 呼叫 Provider Trigger execute 的 source 操作
    Then 系統以該 Workspace 的 Connection 建立事件來源設定
    And 未授權 Token 或跨 Workspace Token 被拒絕

  Scenario: 事件來源簽章驗證與 challenge
    Given Provider 事件來源已設定簽章密鑰
    When 外部系統以正確簽章送出 challenge 或事件
    Then 系統驗證簽章並回傳 challenge 或正規化事件
    And 錯誤簽章被拒絕為 401

  Scenario: Managed webhook 訂閱 reconcile 建立與重複呼叫冪等
    Given Workspace 有可用的 Provider Connection 與 Runtime Token
    When Agent 以 requestKey 呼叫 reconcile 建立訂閱
    Then 系統在遠端建立 webhook 並持久化訂閱狀態
    And 重複相同 requestKey 不會重複建立遠端 webhook

  Scenario: 訂閱可列出、取消與放棄且遠端清理正確
    Given Workspace 已建立 managed webhook 訂閱
    When 擁有者列出並取消訂閱
    Then 系統刪除遠端 webhook 並將訂閱標記為 deleted
    And 放棄的訂閱保留遠端資源且不可再啟用

  Scenario: 維護工作清除已撤銷 Token 的訂閱
    Given 訂閱擁有者的 Runtime Token 已撤銷
    When maintenance job 執行
    Then 系統清理遠端 webhook 並將訂閱標記為 deleted

  Scenario: Trigger 訂閱歸屬建立它的 Runtime Token
    Given 同一 Workspace 有兩個 Runtime Token
    When 另一個 Token 操作第一個 Token 建立的訂閱
    Then 系統回傳 trigger_not_found 且不執行
