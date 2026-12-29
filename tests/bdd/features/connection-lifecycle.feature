# language: zh-TW

Feature: Connection 生命週期（建立請求、版本、退役）
  作為 Workspace Owner
  我要 Connection 的建立、更新與退役都有明確的狀態與稽核紀錄
  以便憑證不會在無紀錄的情況下被替換或繼續使用

  參照：GLOSSARY.md（Connection Request / Connection Retirement）、ADR-0002（託管來源僅預留）、ADR-0012（待定）

  Background:
    Given Workspace「甲」有一個 api_key Connection
    And 甲有一名 Owner 與一名僅具 connections.read 的 Member

  Scenario: Connection 具備 revision，更新後遞增
    Given 該 Connection 的 revision 為 1
    When 甲 Owner 更新該 Connection 的憑證
    Then 該 Connection 的 revision 變為 2
    And Run 紀錄保留舊 revision 的引用

  Scenario: Connection Request 歸屬 Workspace 並可完成
    Given 甲 Owner 發起一筆 local kind 的 Connection Request
    Then 該請求狀態為 initiated 且歸屬 Workspace 甲
    When 憑證送達且 Connection 建立成功
    Then 該請求狀態為 connected
    And 其他 Workspace 無法讀取該請求

  Scenario: 過期或失敗的 Connection Request 不可再使用
    Given 一筆 Connection Request 已過期
    When 使用者嘗試以該請求完成 Connection
    Then 系統拒絕且不建立 Connection
    And 該請求狀態為 expired

  Scenario: 排程工作結清過期 Request
    Given 一筆 initiated 的 Connection Request 已過期且仍帶憑證
    When 排程工作執行
    Then 該請求狀態為 expired
    And 該請求的憑證欄位已清空

  Scenario: 退役後憑證不可再用但稽核保留
    Given 甲 Owner 退役該 Connection
    Then Connection 狀態為 retired
    And 以其呼叫 Runtime API 回傳 connection_inactive
    And 資料庫仍保留該 Connection 的稽核紀錄

  Scenario: 無 connections.write 或 connections.delete 權限的 Member 不能更新或退役
    When 僅具 connections.read 的 Member 更新或退役該 Connection
    Then 系統回傳 403
    And Connection 的 revision 與狀態不變

  Scenario Outline: 跨 Workspace 不可見
    Given 甲的 <resource> 存在
    When 乙的 Member 或乙的 Runtime Token 請求該 <resource>
    Then 系統回傳 404 或空結果

    Examples:
      | resource           |
      | Connection Request        |
      | Connection                |
      | Retirement 紀錄           |
      | Run Connection Reference  |

  Scenario: 有身分查詢的 provider 驗證成功才寫入 provider_account_id
    Given 該 provider 有身分查詢 action
    When 甲 Owner 以有效憑證建立或更新 Connection
    Then Connection 的 provider_account_id 為驗證所得的帳號

  Scenario: 憑證驗證失敗不建立或更新 Connection
    Given 該 provider 有身分查詢 action
    When 甲 Owner 以無效憑證建立或更新 Connection
    Then 系統回傳 connection_credential_invalid
    And Connection 未被建立，既有 Connection 的 revision 不變

  Scenario: 無身分查詢的 provider 仍可建立 Connection
    Given 該 provider 沒有身分查詢 action
    When 甲 Owner 以憑證建立 Connection
    Then Connection 建立成功且 provider_account_id 為 NULL

  Scenario: 背景重新驗證成功清除 reauth_required
    Given 一筆 Connection 標記為 reauth_required
    When 背景重新驗證且 provider 接受憑證
    Then Connection 狀態回到 active

  Scenario: 憑證被拒標記 reauth_required 並保留稽核
    Given 一筆 active 的 Connection
    When 背景重新驗證且 provider 拒絕憑證
    Then Connection 狀態為 reauth_required
    And Connection 與其憑證稽核資料仍保留

  Scenario: 暫時性錯誤不改變狀態
    Given 一筆 active 的 Connection
    When 背景重新驗證遇到暫時性錯誤
    Then Connection 狀態維持 active 並留待下一輪

  Scenario: 背景重新驗證收斂 provider_account_id
    Given 一筆保留舊 provider_account_id 的 Connection
    When 背景重新驗證且 provider 解析出新帳號
    Then Connection 的 provider_account_id 更新為新帳號

  Scenario: Console 顯示 reauth_required
    Given 一筆 Connection 標記為 reauth_required
    When 使用者在 Console 開啟 Connections 頁
    Then 該 Connection 的狀態顯示為 reauth_required

  Scenario: 本機 OAuth2 授權完成建立 oauth2 Connection
    Given 甲已設定 provider 的 OAuth App
    When 甲成員啟動 OAuth2 授權並由 callback 完成
    Then Connection 為 auth_type=oauth2、source=local、status=active、revision=1
    And Connection Request 標記 connected 並保留 revision 引用

  Scenario: 退役連線名稱不可被先前啟動的 OAuth 授權重建
    Given 一筆 OAuth2 授權在連線名稱退役前啟動
    When 退役後 callback 才抵達
    Then 系統拒絕且不建立該名稱的 Connection

  Scenario: OAuth2 身分查詢拒絕時保留原 Connection 與憑證
    Given 甲有一筆 revision 1 的 OAuth2 Connection
    When 同名重新授權的 provider 身分查詢拒絕新憑證
    Then 原 Connection 的 revision、狀態與憑證維持不變
    And 新的 Connection Request 標記 failed

  測試綁定（tests/feature/connection_lifecycle_test.go）：
    - revision 遞增與舊 revision 引用 → TestConnectionRevisionIncrementsAndRunKeepsOldRevision
    - Request 歸屬與完成 → TestConnectionRequestBelongsToWorkspaceAndCompletes
    - 過期 Request → TestExpiredConnectionRequestCannotComplete
    - 排程結清過期 Request → TestExpireConnectionRequestsClearsValue
    - 退役 → TestRetiredConnectionIsInactiveAndKeepsAudit
    - 權限不足 → TestReaderMemberCannotUpdateOrRetire
    - 跨 Workspace → TestConnectionResourcesAreIsolatedAcrossWorkspaces
