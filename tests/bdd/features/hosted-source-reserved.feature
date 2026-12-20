# language: zh-TW

Feature: SaaS 託管連接來源
  作為 Workspace Owner
  我要在未設定 managed_project 時維持 self-hosted，設定後可委託託管來源
  以便憑證持有方式不改變 Workspace 隔離與 RBAC 模型

  參照：GLOSSARY.md（託管連接來源）、ADR-0012（已接受；SaaS 部分取代 ADR-0002）、ADR-0006

  Background:
    Given Workspace「甲」與其 Connection 存在

  Scenario: 未設定 managed_project 時 Connection 來源為 self-hosted
    Given 甲建立 oauth2 Connection 且系統未設定 managed_project
    Then Connection 來源標示為 self-hosted
    And 憑證由甲自行持有並負責刷新（平台不代持）

  Scenario: 設定 managed_project 後可走遠端 SaaS 路徑
    Given 系統已設定 managed_project 與對應的 oauth_sources
    When 甲發起 oauth2 Connection 建立
    Then 系統可建立 saas kind 的 Connection Request
    And 系統可呼叫遠端 SaaS 的 OAuth 與 cleanup action
    And managed_project 與 instance_identity 仍不是 Workspace 隔離邊界

  Scenario: 介面可擴充（驗收方式為設計檢查）
    Given 來源抽象介面
    When 新增 hosted 實作
    Then 不需更動 Workspace 隔離與 RBAC 模型
    And 此驗證方式為介面設計檢查，非功能測試

  測試綁定（tests/feature/）：
    - self-hosted 預設 → TestConnectionStaysSelfHostedWithoutManagedProject
    - hosted 路徑 → TestStoreConnectionRequestUsesHostedSourceWhenConfigured、TestSaasOAuthStartCreatesHostedRequest
    - 隔離邊界不變 → TestInstanceIdentityDoesNotLeakAcrossWorkspaces、TestConnectionResourcesAreIsolatedAcrossWorkspaces
