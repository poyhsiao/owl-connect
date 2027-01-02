# language: zh-TW

Feature: 註冊與帳號審核（pending → 核准）
  作為平台管理員
  我要審核新註冊使用者
  以便只有核准帳號能建立 Workspace 並使用 Owl Connect

  參照：ADR-0007（MVP 驗收 1）、GLOSSARY.md（User pending/active、註冊審核）

  Background:
    Given 平台 SuperAdmin 已登入
    And 資料庫中有一個 pending 使用者「待審使用者」

  Scenario: 使用者註冊後帳號處於 pending
    Given 訪客在註冊頁填寫姓名、Email 與密碼
    When 訪客送出註冊表單
    Then 系統建立一個 pending 使用者
    And 系統寄送一封驗證 Email
    And 該使用者不可登入，登入頁顯示待審核提示

  Scenario: SuperAdmin 核准後自動建立個人 Workspace 並成為 Owner
    When SuperAdmin 在審核頁核准「待審使用者」
    Then 該使用者狀態變為 active
    And 系統自動建立一個歸屬於該使用者的個人 Workspace
    And 該使用者在該 Workspace 的 Membership 角色為 Owner

  Scenario: 一般使用者無法核准自己或其他人的註冊
    Given 一般 Workspace Member 已登入
    When 該使用者開啟註冊審核頁
    Then 該頁面不可見或回傳 403
    And 該使用者不能核准任何 pending 使用者

  Scenario: 非 SuperAdmin 不能存取審核頁
    Given 一個 active 但非 SuperAdmin 的使用者已登入
    When 該使用者開啟註冊審核頁
    Then 系統回傳 403 或導回 dashboard

  Scenario: 未設定 SMTP 時審核以站內 pending 清單代替 Email 通知
    Given 系統未設定 SMTP
    When 一名新使用者完成註冊
    Then 「待審使用者」出現在 SuperAdmin 的站內 pending 清單
    And SuperAdmin 可在此核准該帳號

  Scenario: 登入失敗節流以登入帳號與 IPv6 /64 網路為單位
    Given 一名 active 使用者「甲」已存在
    When 同一 IPv6 /64 網路內的不同位址對「甲」連續五次輸入錯誤密碼
    And 該網路內另一位址以正確密碼嘗試登入
    Then 系統因超過每分鐘五次嘗試而拒絕登入，JSON 回傳 429
