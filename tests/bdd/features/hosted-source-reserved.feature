# language: zh-TW

Feature: SaaS 託管連接來源（僅預留介面）
  作為 Workspace Owner
  我要以 self-hosted 模式自持憑證建立連接
  以便未來新增 hosted 來源時不改隔離與 RBAC 模型

  參照：ADR-0002（不實作 hosted source、來源為抽象概念、唯一實作 self-hosted）

  Background:
    Given Workspace「甲」與其 Connection 存在

  Scenario: Connection 來源為 self-hosted（憑證由 Workspace 自持）
    Given 甲建立 oauth2 Connection
    Then Connection 來源標示為 self-hosted
    And 憑證由甲自行持有並負責刷新（平台不代持）

  Scenario: 不存在 managed_project 單例與遠端 SaaS 執行路徑
    Given 系统功能盤點
    Then 系統不建立 managed_project 單例
    And 系統不呼叫遠端 SaaS 執行 action

  Scenario: 介面可擴充（驗收方式為設計檢查）
    Given 來源抽象介面
    When 未來新增 hosted 實作
    Then 不需更動 Workspace 隔離與 RBAC 模型
    And 此驗證方式為介面設計檢查，非功能測試
