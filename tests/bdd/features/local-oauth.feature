# language: zh-TW

Feature: 本機 OAuth2 授權與 OAuth App 管理
  作為 Workspace 成員
  我要管理本 Workspace 自備的 OAuth App 並以 OAuth2 連線 Provider
  以便不需託管服務也能建立可用的 OAuth2 Connection

  參照：ADR-0005（OAuth App 歸 Workspace、secret 密文）、ADR-0007（MVP）、ADR-0015（oauth2-only provider 待本流程）、GLOSSARY.md（OAuth App / Connection / Connection Request）

  Background:
    Given Workspace「甲」已建立
    And 甲有一名具 oauth_apps.write 的 Owner 與一名僅具 oauth_apps.read 的 Member

  Scenario: 列出 OAuth2 provider 的 OAuth App 設定狀態與 callback URL
    When 甲 Owner 開啟 Console 的 OAuth apps 頁
    Then 頁面列出每個 OAuth2 provider 的 configured／unconfigured 狀態
    And 顯示缺少的欄位與預期的 callback URL（APP_URL/oauth/callback 或設定的覆寫）

  Scenario: 建立 OAuth App 且 secret 以密文落庫、不回顯
    When 甲 Owner 為 provider 建立 OAuth App（client ID、client secret、requested scopes、redirect URI）
    Then OAuth App 以 (Workspace, Provider) 唯一儲存
    And client secret 在資料庫為密文且不出現在 Console 回應中

  Scenario: client ID 不變且未填 secret 時保留舊 secret
    Given 甲的 provider OAuth App 已設定 client secret
    When 甲 Owner 以相同 client ID、空白 secret 更新 requested scopes
    Then 舊 client secret 保留不變
    And 變更 client ID 卻未提供 secret 時更新被拒絕

  Scenario: 刪除 OAuth App 不刪除既有 Connection
    Given 甲的 provider 有 OAuth App 與 Connection
    When 甲 Owner 刪除該 OAuth App
    Then 該 OAuth App 被移除
    And 既有 Connection 仍保留

  Scenario: provider 宣告的額外 client 欄位可設定，secret 欄位加密
    Given provider 宣告了必填或 secret 旗標的額外 client 欄位
    When 甲 Owner 儲存 OAuth App 並填寫這些欄位
    Then 非密文欄位以 JSON 儲存、secret 欄位以密文儲存
    And 缺少必填額外欄位時更新被拒絕且列出 missingFields

  Scenario: 只有 oauth_apps.read 的成員不能變更或刪除 OAuth App
    When 僅具 oauth_apps.read 的 Member 送出建立、更新或刪除 OAuth App
    Then 系統回傳 403
    And OAuth App 不變

  Scenario: 跨 Workspace 的 OAuth App 不可見且不可修改
    Given 乙的 Workspace 已設定 OAuth App
    When 甲 Owner 檢視頁面或嘗試刪除乙的 OAuth App
    Then 乙的 OAuth App 不出現在甲的頁面
    And 刪除乙的 OAuth App 回傳 404
