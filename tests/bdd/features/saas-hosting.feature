# language: zh-TW

Feature: SaaS 託管來源（B1/B2）
  作為 Workspace Owner
  我要能把 OAuth 連線委託給託管服務
  以便不必自行保管每個 Provider 的 OAuth 憑證

  參照：GLOSSARY.md（Hosted Connection Source）、ADR-0002（現行 self-hosted 唯一實作）、ADR-0012（待定）

  Scenario: 未啟用託管來源時維持 self-hosted
    Given 系統未設定 managed_project
    When 使用者建立 oauth2 Connection
    Then Connection 來源為 self-hosted
    And 憑證由 Workspace 自持

  Scenario: 啟用託管來源後 OAuth 流程走 SaaS
    Given 系統已設定 managed_project 與 oauth_sources
    When 使用者發起 oauth2 Connection 建立
    Then 系統產生 saas kind 的 Connection Request
    And 請求攜帶 managed_project_id 與 provider_config_id

  Scenario: 輪詢完成後建立 saas Connection
    Given 一筆 saas Connection Request 已完成遠端授權
    When 系統輪詢該請求
    Then 建立 source 為 saas 的 Connection
    And Connection 不儲存本機明文憑證

  Scenario: instance_identity 不跨 Workspace 洩漏
    Given instance_identity 存在
    When 乙的 Member 請求
    Then 不回傳任何其他 Workspace 的資料

  Scenario: 清理工作處理孤兒資源
    Given 一筆 saas_cleanup 記錄為 pending
    When 清理 job 執行
    Then 遠端資源釋放後該記錄完成
    And 失敗時保留為 manual 並記錄原因
