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

  Scenario: Console providers 依關鍵字與分類縮小清單
    Given Workspace 甲可見多個 provider
    When 甲的 Member 以關鍵字與分類篩選
    Then 清單只列出符合條件的 provider

  Scenario: Console providers 依連線狀態與使用情境縮小清單
    Given Workspace 甲的 provider 有不同連線狀態與使用情境
    When 甲的 Member 依連線狀態或使用情境篩選
    Then 清單只列出符合條件的 provider

  Scenario: Console providers 區分探索與已連線清單
    Given Workspace 甲有部分 provider 已建立連線
    When 甲的 Member 切換清單視圖
    Then 已連線清單只列出具可用連線的 provider

  Scenario: Console provider 詳情僅顯示所屬 Workspace 的連線與憑證欄位
    Given 甲與乙各有 provider 連線
    When 甲的 Member 開啟該 provider 的詳情
    Then 只顯示甲的連線，以及該 provider 的驗證方式與憑證欄位定義

  Scenario: 未就緒或不存在的 provider 詳情回 404
    Given 甲的 Member 擁有 connections.read 權限
    When 甲的 Member 開啟不存在或未就緒的 provider 詳情
    Then 系統回應 404

  Scenario: Console 憑證表單依宣告欄位建立連線並檢查必填欄位
    Given provider 宣告 api_key 或 custom_credential 憑證欄位
    When 具 connections.write 的成員以連線名稱與欄位值送出表單
    Then 系統驗證必填欄位、拒絕未宣告欄位，並以欄位對應的 JSON 憑證建立加密 Connection
    And 明確選擇本機憑證時不進入託管 OAuth 流程

  Scenario: Console 僅在 revision 相符時輪替既有連線憑證
    Given 甲已建立一筆 provider 連線
    When 具 connections.write 的成員以目前 revision 與新欄位值送出表單
    Then 系統以新的 JSON 憑證輪替該連線、保存所選驗證方式並遞增 revision

  Scenario: Console actions 依關鍵字與 provider 縮小清單並分頁
    Given Workspace 甲可見多個 provider 的 action
    When 甲的 Member 以關鍵字與 provider 篩選 /console/actions，並以顯示更多載入後續頁
    Then 清單只列出符合條件的 action，且不包含甲已停用 provider 的 action

  Scenario: Console 動作詳情顯示參數、用戶端範例與 Agent.md
    Given 甲可見一個宣告輸入 schema 的 action
    When 甲的 Member 選取該 action
    Then 詳情顯示參數、SDK/CLI/cURL/MCP 範例與 agent.md 連結
    And 連線選項只包含甲的連線

  Scenario: Console debug runner 以工作區邊界與政策執行動作
    Given 具 connections.write 的甲 Member 開啟可本機執行的 action
    When 該 Member 輸入 JSON 並執行 debug runner
    Then 系統以工作區邊界與政策執行動作並呈現結果
    And 執行紀錄以 web 為 caller 且只歸屬於甲

  Scenario: Console overview 依工作區時區顯示 30 天呼叫趨勢
    Given Workspace 甲有多筆不同服務與結果的 Run
    When 甲的 Member 開啟 /console/overview
    Then 系統以 Workspace 時區分日顯示最近 30 天的服務呼叫量
    And 只統計 Workspace 甲的 Run

  Scenario: Console overview 顯示近期呼叫與功能狀態
    Given Workspace 甲有多筆不同服務的 Run 與連線
    When 甲的 Member 開啟 /console/overview
    Then 系統顯示最近呼叫的服務、功能狀態與重新整理入口
    And 僅使用 Workspace 甲的資料

  Scenario: Console resources 提供客戶端接入與文件指引
    Given 甲的 Member 開啟 /console/resources
    Then 系統提供依網關地址產生的 MCP、CLI 與 SDK 接入範例
    And 提供文件與 OpenAPI 參考，並保留該工作區的檔案清單
