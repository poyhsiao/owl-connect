# language: zh-TW

Feature: Runtime API 呼叫與版本策略
  作為以 Runtime Token 呼叫的 Agent / SDK
  我要在 /v1 介面執行已就緒的 action、proxy 與 trigger
  並只看到已就緒 Provider，避免踩到未實作項目

  參照：ADR-0004（端點面對齊、wire 重新定義）、ADR-0006（/v1 語意化）、ADR-0001（未就緒不出現在介面）

  Background:
    Given Workspace「甲」有一個 Runtime Token（歸甲）
    And 甲有一個 api_key Connection
    And 某 no_auth Provider「範例 Provider」已就緒

  Scenario: 以 Runtime Token 呼叫已就緒 action 成功
    When Agent 以甲的 Runtime Token 呼叫 /v1 的「範例 Provider」action
    Then 系統以該 action 的執行器回傳結果
    And 系統建立一筆 Run 紀錄（歸甲，caller 為 http）

  Scenario: 未就緒 Provider/Action 不出現在公開介面
    When Agent 查詢 catalog
    Then 未就緒的 Provider/Action 不出現在清單中
    And 直接呼叫未就緒 action 視同不存在（非「未實作」錯誤碼）
    And 未就緒清單見 docs/provider-readiness.md（唯一權威來源）

  Scenario: Runtime Token 只能使用其 Workspace 的 Connection
    When Agent 以甲的 Runtime Token 呼叫動作並指定乙的 Connection
    Then 系統拒絕且不執行
    And 不回傳乙 Connection 的任何資料

  Scenario: /v1 非破壞性新增（新增欄位/端點）
    Given /v1 端點目前回傳項目集合 A
    When 系統在 /v1 新增一個欄位或端點
    Then 既有 /v1 呼叫端不需修改即可相容

  Scenario: 刪除/改名/改語意開 /v2 並行
    Given 系統要刪除一個 /v1 欄位或改變其語意
    When 系統發佈該變更
    Then 系統同時提供 /v2
    And /v1 在遷移期內仍可呼叫

  Scenario: Action 輸入須通過 inputSchema 驗證才執行
    When Agent 以不符合 Action inputSchema 的輸入呼叫 /v1 action
    Then 系統回傳 invalid_input 與欄位明細，且不呼叫 Provider 執行器
