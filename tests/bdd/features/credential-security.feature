# language: zh-TW

Feature: 憑證與金鑰安全
  作為 Workspace Owner
  我要讓 OAuth secret 與 Connection 憑證（api_key / oauth token）以密文儲存
  以便資料庫外洩不直接暴露第三方憑證

  參照：ADR-0005（OAuth App 歸 Workspace 自備、應用層加密、`APP_KEY` 衍生主金鑰、token 只存 hash）

  Background:
    Given Workspace「甲」已建立
    And 環境變數 APP_KEY 已設定

  Scenario: Connection 憑證以密文落庫
    When 甲 Owner 建立 Connection（api_key 類型，值為 secret 值）
    Then 資料庫該 Connection 的憑證欄位為密文
    And 資料庫中不出現明文 secret 值

  Scenario: Connection Request 憑證以密文落庫
    When 甲 Owner 發起一筆帶憑證的 local Connection Request
    Then 資料庫該 Request 的 value 欄位為密文
    And 資料庫中不出現明文憑證值
    And 讀回 Request 可還原原始憑證值

  Scenario: Marketplace API key 以密文落庫
    When 管理員設定 Marketplace API key
    Then 資料庫該 API key 欄位為密文
    And 資料庫中不出現明文 API key

  Scenario: OAuth secret 以密文落庫
    When 甲 Owner 在本 Workspace 設定 OAuth App（secret 值）
    Then 資料庫該 OAuth App 的 secret 欄位為密文
    And 資料庫中不出現明文 secret 值

  Scenario: Runtime Token 明文僅顯示一次、資料庫只存 hash
    When 甲 Owner 為甲發行 Runtime Token
    Then 系統顯示明文 token 一次並於建立後不再完整顯示
    And 資料庫該 Token 欄位只存 hash
    And 資料庫中不出現明文 token

  Scenario: APP_KEY 輪替後舊密文可被新金鑰解密（再加密指令）
    Given Connection 的憑證是以舊 APP_KEY 加密的密文
    When 管理員以新 APP_KEY 執行一次性再加密指令
    Then 該憑證改以新 APP_KEY 重加密回寫
    And 用新 APP_KEY 解密可還原原始憑證值
    And Runtime Token 的 hash 不受影響

  Scenario: OAuth2 token 交換錯誤不洩露 secret
    When token endpoint 回傳包含請求 secret 的錯誤訊息
    Then Console 與 Connection Request 的錯誤訊息已將 secret 遮蔽
    And 資料庫與錯誤訊息中不出現明文 secret

  Scenario: OAuth App 驗證失敗不將 secret 寫入 flashed input
    When 甲 Owner 送出含 client_secret 與 secret 額外欄位但驗證失敗的 OAuth App 表單
    Then session 的 flashed old input 不包含 client_secret 與 extra secret 欄位
    And 非 secret 欄位仍保留於 flashed old input

  Scenario: Managed webhook 簽章密鑰以密文落庫
    When Agent 透過 Provider reconcile 建立 managed webhook 訂閱
    Then 資料庫該 Trigger 的 subscription 欄位不包含明文簽章密鑰
    And 收到使用該密鑰簽名的事件時驗證成功
