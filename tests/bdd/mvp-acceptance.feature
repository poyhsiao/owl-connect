# language: zh-TW

Feature: Phase 0（MVP 核心）端到端驗收
  作為驗收者
  我要用一條端到端流程判定 Phase 0 完成
  而非以頁面或 API 齊全程度主觀宣稱完成

  參照：ADR-0007（驗收判準 1-7）

  Scenario: Phase 0 完成定義（端到端 7 步全綠）
    Given 使用者註冊為 pending 且經 SuperAdmin 核准
    And 個人 Workspace 自動建立且該使用者為 Owner
    When Workspace 內完成角色/權限分配（範本或自訂角色）
    And Workspace 設定自備 OAuth App
    And 建立一個 api_key 類型 Connection
    And 發行 Runtime Token（明文僅顯示一次、只存 hash）
    Then 以該 Token 呼叫一個 no_auth 或 api_key 的已實作 executor action 成功
    And 跨 Workspace 隔離測試全綠：任一 Workspace 的成員/Token 對另一 Workspace 的 Connections、OAuth Apps、Runtime Tokens、Runs、Runtime Policy 皆不可見、不可存取（SuperAdmin 亦然）
