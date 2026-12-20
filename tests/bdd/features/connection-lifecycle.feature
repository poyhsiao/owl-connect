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

  測試綁定（tests/feature/connection_lifecycle_test.go）：
    - revision 遞增與舊 revision 引用 → TestConnectionRevisionIncrementsAndRunKeepsOldRevision
    - Request 歸屬與完成 → TestConnectionRequestBelongsToWorkspaceAndCompletes
    - 過期 Request → TestExpiredConnectionRequestCannotComplete
    - 排程結清過期 Request → TestExpireConnectionRequestsClearsValue
    - 退役 → TestRetiredConnectionIsInactiveAndKeepsAudit
    - 權限不足 → TestReaderMemberCannotUpdateOrRetire
    - 跨 Workspace → TestConnectionResourcesAreIsolatedAcrossWorkspaces
