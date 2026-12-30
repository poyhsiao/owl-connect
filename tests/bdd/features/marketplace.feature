# language: zh-TW

Feature: Marketplace 設定與 Provider 偏好
  作為 Workspace Owner
  我要控制哪些 Provider 在我 Workspace 的市集中可用
  以便成員只看到被允許的 Provider

  參照：GLOSSARY.md（Marketplace Preference）、ADR-0006（Workspace 隔離）、spec 模組 marketplace

  說明：上游 provider_preferences 是全域單列；本專案刻意改為 Workspace 範圍（每列帶 workspace_id），
  以符合票面「甲的偏好不影響乙」。marketplace_config 是平台層設定，不屬於任何 Workspace。

  Scenario: 平台層 marketplace 設定可讀取
    Given 平台管理員設定 marketplace_config
    When 使用者開啟 marketplace
    Then 系統顯示平台設定中啟用的 Provider

  Scenario: Workspace 偏好可停用 Provider
    Given 甲的 provider_preferences 停用 Provider「範例 Provider」
    When 甲的 Member 開啟 marketplace
    Then 「範例 Provider」不顯示
    And 乙 Workspace 不受影響

  Scenario: 偏好歸屬 Workspace
    When 甲 Owner 修改偏好
    Then 只有甲的偏好改變
    And 乙的偏好不變

  Scenario: 設定 Marketplace 後可遠端執行相容 Action
    Given 平台管理員設定 Marketplace discovery 與有效 API key
    When 使用者以未設定本機 Connection 的 Provider 呼叫相容 Action
    Then 系統透過 Marketplace 遠端執行並回傳遠端結果
    And 遠端請求攜帶設定的 API key

  Scenario: Marketplace discovery 與 API key 驗證失敗時不保存設定
    Given Marketplace discovery 內容不符 v1 契約或 API key 驗證失敗
    When 平台管理員儲存 Marketplace 設定
    Then 系統拒絕設定且維持未設定狀態
    And 錯誤回應不包含原始 API key 或上游內容

  Scenario: Marketplace 遠端執行保留商業錯誤
    Given Marketplace 已設定且 Action 回應失敗 envelope
    When 使用者呼叫該 Action
    Then 系統保留遠端 errorCode、message 與 retryAfterSeconds 重試提示
    And 不回傳其他上游 data 內容
