# language: zh-TW

Feature: 綠地相容邊界與 Phase 0 客戶端範圍
  作為既有使用者與整合方
  我要在新系統重新建立連接
  並明白舊憑證與舊客戶端不在新系統運作

  參照：ADR-0009（綠地、不遷移、不相容舊 wire；Phase 0 只 core API + MCP）

  Scenario: 舊資料不遷移（綠地）
    Given 原專案既有 Connection／Token／Run 資料
    When 系統初始化
    Then 新系統不匯入舊資料
    And 既有憑證須由使用者在新系統 Workspace 內重新建立

  Scenario: 舊 oct_ token 與 oo CLI/SDK wire 在新系統不運作
    Given 整合方持有原專案 oct_ token 或使用 oo CLI/SDK
    When 其呼叫新系統 /v1
    Then 系統拒絕舊 token
    And 系統不提供 wire 相容層

  Scenario: Phase 0 客戶端範圍（Go CLI/SDK 列 backlog）
    Given Phase 0 交付範圍審查
    Then 產品只交付 core API 與 MCP（agent 面）
    And Go 版 owl CLI 與新 SDK 重新實作列 backlog
    And 兩者不在 Phase 0 驗收範圍（ADR-0007）

  Scenario: Go CLI/SDK 透過 /v1 列出 provider/action 並執行 action
    Given Agent 持有甲的 Runtime Token
    When 以 Go CLI/SDK 呼叫 /v1 providers、actions 與 execute
    Then 回應包含已就緒的 provider 與 action
    And execute 以甲的 Workspace 執行並回傳 action 結果
