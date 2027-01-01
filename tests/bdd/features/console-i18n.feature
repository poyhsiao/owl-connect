# language: zh-TW

Feature: Console 頁面、語系與時區
  作為各 Workspace 的使用者
  我要在 Console 中操作而不看到不屬於我的資料
  並以我的時區看懂時間

  參照：ADR-0008（Console 頁面範圍）、ADR-0009（英文為主、Workspace 時區、i18n/l10n 框架預留、瀏覽器建議值）

  Background:
    Given 使用者已登入且是 Workspace「甲」的 Member

  Scenario: Console 頁面範圍（Phase 0）
    When 使用者開啟 Console
    Then 系統提供 overview、providers、oauth-apps、actions、runs、access、resources 頁
    And 系統提供成員/角色（RBAC）管理頁
    And 系統提供 Workspace 切換器
    And 註冊審核頁僅 Platform SuperAdmin 可見

  Scenario: 時間以 Workspace 時區顯示（未設定預設 UTC）
    Given Workspace 甲的時區為 Asia/Taipei，乙的時區未設定
    When 使用者查看甲的 Run 時間
    Then 時間以 Asia/Taipei 顯示
    When 使用者查看乙的 Run 時間
    Then 時間以 UTC 顯示

  Scenario: 瀏覽器建議值供一鍵採用（非強制）
    Given 使用者瀏覽器時區為 Asia/Taipei 且語系為 zh-TW
    When 使用者開啟 Workspace 設定（時區未設定）
    Then 系統以瀏覽器建議值填入時區建議欄
    And 使用者可採用建議值或維持原設定（不強制套用）

  Scenario: i18n 框架骨架存在（完整翻譯非 Phase 0 驗收）
    Given Phase 0 交付
    When 使用者切換至預留語系（若有）
    Then 介面以該語系顯示已翻譯字串
    And 未翻譯字串回退英文且不報錯

  Scenario: SaaS 設定只顯示 Workspace 使用的項目，Instance Identity 限 deployment 層級
    Given Workspace 甲有託管 Connection 指向 managed_project 與 oauth_source
    And Workspace 乙的設定指向其他項目
    When 甲 Member 開啟 Workspace 設定
    Then 只顯示甲使用的 managed_project 與 oauth_source
    And Instance Identity 僅對 Platform SuperAdmin 以 deployment 層級顯示

  Scenario: Console Runs 支援篩選與 URL 狀態
    Given Workspace 甲有多筆不同 action、service、caller 與結果的 Run
    When 甲的 Member 以 action、service、caller、ok 篩選 /console/runs
    Then 篩選條件保存於 URL，且只列出符合條件的 Run

  Scenario: Console Runs 以 cursor 分頁並顯示明細
    Given Workspace 甲有多筆 Run 與一筆失敗的政策拒絕 Run
    When 甲的 Member 載入更多並展開結果
    Then 以 cursor 接續取得後續 Run 並顯示完整輸出結果
    And 每列顯示耗時、Connection/Policy/Token 脈絡、輸入摘要、錯誤碼與 Execution ID 複製
    And 只能讀取 Workspace 甲的 Run

  Scenario: Console Providers 支援搜尋、狀態/分類/scenario 篩選與 discovery/manage 分頁
    Given Workspace 甲有多個已就緒的 provider 與不同連線狀態
    When 甲的 Member 以關鍵字、狀態、分類與 scenario 篩選 /console/providers，並切換 discovery/manage
    Then 頁面只列出符合條件的 provider，且篩選條件保存於 URL，並可逐步顯示更多

  Scenario: Console provider 詳情與連線管理依 Workspace 隔離
    Given 甲與乙各有 provider 連線
    When 甲的 Member 開啟 /console/providers/{service}
    Then 只顯示甲工作區的連線、驗證方式與憑證欄位定義，未就緒或不存在的 provider 回 404

  Scenario: Console 憑證表單依宣告欄位建立與輪替加密連線
    Given provider 宣告 api_key 或 custom_credential 的 text/textarea/json/password 欄位
    When 具 connections.write 的成員以連線名稱與欄位值送出表單
    Then 系統驗證必填欄位，並以欄位對應的 JSON 憑證建立或輪替加密 Connection
