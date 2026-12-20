# language: zh-TW

Feature: Provider Proxy 執行與暫存檔案
  作為 Agent
  我要以 Connection 憑證透過 proxy 呼叫 Provider API
  並在執行中安全地傳遞檔案
  以便不需取得原始憑證即可完成工作

  參照：ADR-0008（S3 相容儲存）、GLOSSARY.md（Connection / Runtime Policy）

  Background:
    Given Workspace「甲」有 Runtime Token、api_key Connection 與已就緒 Provider

  Scenario: Proxy 以 Connection 憑證呼叫 Provider
    When Agent 以甲的 Token 呼叫 proxy 端點
    Then 系統以該 Connection 憑證向 Provider 發送請求
    And 回應中不包含明文憑證
    And 建立一筆 kind 為 proxy 的 Run

  Scenario: 未允許的 Proxy 被拒絕
    Given 該 Token 的 allowedProxies 為空
    When Agent 呼叫 proxy 端點
    Then 系統回傳 policy_denied

  Scenario: Proxy 回應大小受限制
    Given Provider 回應超過上限
    When Agent 呼叫 proxy 端點
    Then 系統截斷或回傳錯誤，不耗盡記憶體
    And Run 紀錄標示失敗或截斷原因

  Scenario: 暫存檔案存在於 Workspace 專屬前綴
    Given 甲上傳一個檔案作為執行輸入
    When Proxy 執行完成並清理暫存檔案
    Then 暫存檔案寫在甲的專屬前綴
    And 乙 Workspace 不可讀取

  Scenario: 暫存檔案有保留期限
    Given 一筆暫存檔案超過保留期限
    When 清理工作執行
    Then 該暫存檔案被刪除

  Scenario: Proxy 拒絕私有位址
    Given Connection 的 baseUrl 指向 loopback、私有或 link-local 位址
    When Agent 呼叫 proxy 端點
    Then 系統在送出請求前拒絕
    And 回傳 proxy_target_blocked
    And 重新導向的目標位址也會重新檢查
