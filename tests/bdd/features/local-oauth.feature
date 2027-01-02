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

  Scenario: 啟動 OAuth2 授權並導向 provider authorization URL
    Given 甲已為 provider 設定 OAuth App
    When 具 connections.write 的成員以 provider 與連線名稱啟動 OAuth 連線
    Then 系統建立 15 分鐘內有效、單次使用的 state（PKCE verifier 加密）
    And 導向 provider authorization URL，帶 client_id、redirect_uri、response_type=code、state、requested scopes、provider 額外 params 與必要時的 PKCE challenge

  Scenario: OAuth2 callback 以 code 換 token 並建立本機 Connection
    Given 甲已啟動一筆 OAuth2 授權
    When provider 導回 /oauth/callback 並附上 code 與 state
    Then 系統以 provider 定義的 token endpoint 協定交換 token
    And 建立 auth_type=oauth2、source=local、status=active、revision=1 的 Connection（或輪替同名 Connection）
    And Connection Request 標記 connected 並清空暫存憑證
    And 瀏覽器導回 local return URI 並以 session flash 顯示成功

  Scenario: OAuth2 callback 不需登入且 state 單次使用
    When 未登入的瀏覽器以未知或已使用的 state 呼叫 /oauth/callback
    Then 系統回傳 invalid_oauth_state 且不建立 Connection
    And provider 拒絕授權時 request 標記 failed 並顯示可讀訊息

  Scenario: 同名 Connection 重新授權使 revision 遞增
    Given 甲已有同名 OAuth2 Connection（revision 1）
    When 甲重新完成該連線名稱的 OAuth2 授權
    Then 同名 Connection 的 revision 變為 2 且憑證更新為新的 token

  Scenario: 依 provider 定義處理 token 協定變體
    Given provider 宣告 tokenRequestFields、tokenRequestFormat、tokenResponseEnvelope 或 authorizationRequestFields
    When 系統建構授權 URL 並交換 token
    Then 參數名稱、JSON／form 格式與回應 envelope 皆依 provider 定義處理
    And 被抑制的標準欄位不出現

  Scenario: authorizationOptions 必填與依賴選項
    When 啟動連線時選擇 provider 宣告的 authorization option
    Then 必填選項與其 requires 依賴一律納入 scope
    And 未知的 option 被拒絕

  Scenario: provider 身分查詢填入 provider_account_id
    Given provider 的 OAuth2 身分查詢可取得帳號
    When OAuth2 callback 完成連線
    Then Connection 的 provider_account_id 為查詢所得帳號
    And 沒有 OAuth2 身分查詢的 provider 維持 NULL

  Scenario: 排程清理過期的 OAuth state
    Given 一筆 oauth_states 已過期
    When 過期清理工作執行
    Then 該 oauth_state 被移除

  Scenario: provider 拒絕授權時 request 失敗且 Console 顯示可讀訊息
    Given 甲已啟動一筆 OAuth2 授權
    When provider 導回 callback 時帶 error=access_denied
    Then Connection Request 標記 failed、error_code=access_denied、error_message 為可讀訊息
    And Console 顯示錯誤訊息且不建立 Connection

  Scenario: token 交換失敗記為 oauth_token_exchange_failed 且不建立 Connection
    Given 甲已啟動一筆 OAuth2 授權
    When provider token endpoint 拒絕交換
    Then Connection Request 標記 failed、error_code=oauth_token_exchange_failed
    And 錯誤訊息與 Console 內容不包含 client secret、code、token 或 verifier

  Scenario: provider 未授予必要 scope 記為 scope_missing
    Given provider 宣告 required 的 authorization option
    When token response 未回報該 scope
    Then Connection Request 標記 failed、error_code=scope_missing
    And 不建立 Connection

  Scenario: 未設定 OAuth App 就啟動授權被拒絕
    When 甲成員在未設定 OAuth App 的 provider 啟動 OAuth 連線
    Then 系統以 oauth_client_config_required 拒絕且不導向 provider
    And 不建立 Connection Request 或 OAuth state

  Scenario: OAuth 連線的 return URI 只接受本站 local path
    When 甲成員以外部 URL 或 scheme-relative URL 作為 return_uri 啟動授權
    Then 系統拒絕該 return_uri 且不建立 Connection Request 或 OAuth state

  Scenario: 退役連線名稱不可被先前啟動的授權重建
    Given 一筆 OAuth2 授權在連線名稱退役前啟動
    When 該名稱的 retirement generation 已遞增後 callback 才抵達
    Then callback 以 connection_retired 失敗且不建立 Connection
    And Connection Request 標記 failed、error_code=connection_retired

  Scenario: OAuth2 身分查詢拒絕時保留原 Connection
    Given 甲的同名 OAuth2 Connection 為 revision 1 且具備憑證
    When 重新授權的 provider 身分查詢拒絕新 token
    Then Connection 的 revision、狀態、provider_account_id 與憑證維持不變
    And 新的 Connection Request 標記 failed 且不建立新 Connection

  Scenario: 過期的 OAuth state 在 callback 被拒絕並由排程清除
    Given 一筆 oauth_state 已過期
    When callback 以該 state 抵達
    Then 系統回傳 invalid_oauth_state 且不建立 Connection
    And 過期清理工作移除該 oauth_state

  Scenario: Runtime 呼叫時自動 refresh 過期的 OAuth2 access token
    Given 一筆 oauth2 Connection 的 access token 距到期 60 秒內且具備 refresh token
    When Runtime Token 呼叫該 Connection 的 Action
    Then 系統以 provider 定義的 refresh_token 協定向 refreshTokenUrl 或 tokenUrl 更新 token
    And 新 token 以密文寫回 Connection、revision 遞增，並以新 access token 完成 Action
    And access／refresh token 與 client secret 不出現在 Run summary、log 或回應

  Scenario: 同一連線並發呼叫只觸發一次 refresh
    Given 一筆過期的 oauth2 Connection 同時被兩個 Runtime 呼叫使用
    When 兩個呼叫同時解析該 credential
    Then 只有一個 refresh 請求送往 provider
    And 兩個呼叫皆以更新後的 access token 成功完成

  Scenario: refresh 回傳 invalid_grant 標記 reauth_required
    Given 一筆過期的 oauth2 Connection
    When provider token endpoint 回傳 400／401 的 invalid_grant
    Then Connection status 變為 reauth_required 且 revision 不變
    And 呼叫回傳 oauth_reauth_required wire error
    And 後續呼叫不再嘗試 refresh 而直接回傳 oauth_reauth_required

  Scenario: 過期且沒有 refresh token 回傳 oauth_token_expired
    Given 一筆 access token 已過期的 oauth2 Connection 且沒有 refresh token
    When Runtime Token 呼叫其 Action
    Then 呼叫回傳 oauth_token_expired
    And 不呼叫 provider token endpoint

  Scenario: 缺少 OAuth App 時 refresh 回傳 oauth_client_config_required
    Given 一筆過期的 oauth2 Connection 但其 OAuth App 已刪除
    When Runtime Token 呼叫其 Action
    Then 呼叫回傳 oauth_client_config_required
    And Connection 維持 active

  Scenario: refresh 暫時性失敗維持 active 並回傳 oauth_token_refresh_failed
    Given 一筆過期的 oauth2 Connection
    When provider token endpoint 暫時失敗
    Then 呼叫回傳 oauth_token_refresh_failed
    And Connection 維持 active、revision 與憑證不變

  Scenario: refresh 以 revision-safe 重試寫回最新 revision
    Given 一筆過期的 oauth2 Connection 在 refresh 進行中發生並行變更
    When refresh 成功
    Then 系統重讀最新 revision 合併新 token 後寫回
    And 並行變更的其他欄位不被覆蓋
    And 成功 refresh 清除先前標記的 reauth_required

  Scenario: refresh 不覆蓋同時完成的新授權
    Given 一筆過期的 oauth2 Connection 在 refresh 進行中完成新的 OAuth2 授權
    When 舊的 refresh 回應返回
    Then 系統偵測授權已變更且不覆蓋新的憑證與 revision
    And 呼叫回傳 oauth_token_refresh_failed 讓呼叫端重試

  Scenario: 對 reauth_required Connection 重新授權後恢復 active
    Given 一筆 status 為 reauth_required 的 oauth2 Connection
    When 使用者重新完成 OAuth2 授權
    Then Connection status 回到 active 且 revision 遞增
    And 憑證更新為新的 access／refresh token

  Scenario: 退役 OAuth2 Connection 時盡力向 provider 撤銷 token
    Given 一筆 oauth2 Connection 且 provider 宣告 revocationUrl
    When Workspace 成員退役該 Connection
    Then 系統以 token endpoint 的認證方式向 revocationUrl 送出 RFC 7009 表單
    And 退役紀錄的 revocation_outcome 記錄 done／failed／unsupported／skipped 並顯示於 Connections 頁
    And 撤銷失敗或逾時不阻擋退役

  Scenario: 混合 oauth2／api_key provider 仍可用 api_key 建立連線請求
    Given 一個同時支援 oauth2 與 api_key 的 provider（例如 airtable）
    When Workspace 成員在 Console 連線表單填入 credential value 並送出
    Then 系統建立 auth_type=api_key 的 local Connection Request
    And 不強制導向 OAuth2 授權頁

  Scenario: oauth2-only provider 透過本機 OAuth2 流程建立連線並執行 action
    Given 一個 auth 只有 oauth2 的已就緒 provider（例如 zoom）
    When Workspace 成員完成 OAuth App 設定、授權回呼與 Runtime action 呼叫
    Then fake token endpoint 交換授權碼並建立 active oauth2 Connection
    And Runtime 以存取 token 呼叫 provider API 並回傳非敏感結果
    And token 與 client secret 不出現在回應或 Run 稽核

  Scenario: OAuth2 callback 只接受啟動授權的同一個瀏覽器
    Given 甲的瀏覽器已啟動一筆 OAuth2 授權
    When 另一個沒有啟動該授權的瀏覽器以相同 state 呼叫 /oauth/callback
    Then 系統回傳 invalid_oauth_state 且不交換 token、不建立 Connection
    And 原瀏覽器仍可用該 state 完成授權

  Scenario: QuickBooks OAuth App 的 environment 決定 API host
    Given QuickBooks OAuth App 設定了 environment=production 或 sandbox（未設定時預設 production）
    When Runtime 執行 QuickBooks action
    Then production 憑證送往 production API host，sandbox 憑證送往 sandbox API host
    And 不支援的 environment 值被拒絕且不發出 provider 請求

  Scenario: 清除已儲存的 OAuth App secret 額外欄位
    Given 甲的 provider OAuth App 已設定 secret 額外欄位
    When 甲 Owner 以相同 client ID 更新並標記清除該 secret 欄位
    Then 該 secret 欄位被清除而 client secret 與其他欄位保留
    And 未標記清除的空白 secret 欄位維持已儲存值

  Scenario: 刷新後的 Connection 身分傳遞至 Runtime 與 Trigger 呼叫端
    Given 呼叫端持有刷新前的 Connection 與其 Provider Account
    When OAuth2 credential 解析取得刷新後的 Connection 身分
    Then Runtime Action、Proxy 與 Trigger 皆以刷新後的 Connection、revision 與 Provider Account 執行
    And 清理流程以刷新後的 Provider Account 核對訂閱歸屬，不再讀取刷新前的 Provider Account
