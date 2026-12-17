# language: zh-TW

Feature: Provider 執行器批次遷移與等價驗證
  作為維運者
  我要分批以 Go 重新實作 Provider 執行器並驗證等價
  以便未就緒項目不存在於公開介面、就緒項目行為可信

  參照：ADR-0001（分階段全量、Go 原生、就緒順序）、ADR-0004（比對在測試層）

  Scenario: 批次順序 no_auth → api_key → custom_credential → oauth2
    Given Provider 批次排程
    Then 遷移順序為 no_auth、api_key、custom_credential、oauth2
    And 每批就緒後才出現在 catalog／公開介面

  Scenario: Go 原生 executor 禁用 TS 子程序/JS 引擎（靜態檢查）
    Given 執行器程式碼檢查
    Then 任一 Provider executor 不以子程序執行原 TypeScript
    And 不以 JS 引擎載入原 executor 邏輯

  Scenario: 同輸入輸出等價驗證（測試層，非 wire 相容）
    Given 某 Provider action 已以 Go 實作並有原 TS executor 可比對
    When 測試以同輸入分別執行 TS 與 Go 實作
    Then 測試以輸出等價判定通過
    And 不要求 wire shape 與原專案完全相容
    And 該驗證屬測試非生產 wire
