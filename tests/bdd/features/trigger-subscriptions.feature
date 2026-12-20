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
