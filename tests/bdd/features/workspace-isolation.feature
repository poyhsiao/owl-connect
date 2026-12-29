# language: zh-TW

Feature: Workspace 資料隔離
  作為任一 Workspace 的使用者或 Runtime Token
  我只能存取自己 Workspace 的資料
  以便各 Workspace 的連接、憑證與執行紀錄互不可見

  參照：ADR-0006（單一 PostgreSQL、`workspace_id` 全域範圍）、ADR-0007（驗收 7）

  Background:
    Given Workspace「甲」與 Workspace「乙」皆存在
    And 甲有一個 Connection（api_key）與一個 OAuth App
    And 乙有一名登入使用者（乙的 Member）

  Scenario Outline: 跨 Workspace 資料在查詢層不可見
    Given 甲的資料包含 <resource>「甲的 <resource>」
    When 乙的 Member 或乙的 Runtime Token 請求該 <resource>
    Then 系統回傳 404 或空結果
    And 系統不洩露甲的資料存在與否

    Examples:
      | resource                 |
      | Connection-rs            |
      | OAuth-App-rs             |
      | OAuth-State-rs           |
      | Runtime-Token-rs         |
      | Run-rs                   |
      | Runtime-Policy-rs        |
      | Provider-Preference      |
      | Connection-Request       |
      | Connection-Retirement    |
      | Run-Connection-Reference |
      | Transit-File             |
      | Trigger-rs               |

  Scenario: 郵件附件的 transit file 不跨 Workspace
    Given 甲與乙都有可連線 IMAP 的 mail Connection 與 Runtime Token
    When 甲的 Runtime Token 下載附件並取得 transit file
    Then 該檔案的儲存路徑以甲的 Workspace 為前綴
    And 乙的 Runtime Token 取得該檔案時回傳 404

  Scenario: SuperAdmin 也看不到 Workspace 資料
    Given Platform SuperAdmin 已登入但不是甲的 Member
    When SuperAdmin 請求甲的 Connection 清單
    Then 系統不回傳甲的 Connection 資料
    And SuperAdmin 角色不自動取得 Workspace 資料存取權

  Scenario: Workspace 切換後頁面只顯示該 Workspace 的資料
    Given 使用者同時是甲與乙的 Member
    When 使用者切換 Workspace 到乙
    Then overview 頁只顯示乙的統計
    And 不顯示甲的 Connections、Tokens 與 Runs

  Scenario: 切換 Workspace 後 OAuth App 表單不保留前一個 Workspace 的輸入
    Given 使用者在甲的 Console OAuth apps 頁編輯了 provider 的 client ID 與 secret
    When 使用者切換 Workspace 到乙
    Then 乙的 OAuth App 表單欄位重設為乙的設定與空白 secret
    And 儲存表單不會把甲的輸入寫入乙
