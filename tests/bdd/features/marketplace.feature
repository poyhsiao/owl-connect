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
