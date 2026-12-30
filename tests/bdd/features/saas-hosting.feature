# language: zh-TW

Feature: SaaS 託管來源（B1/B2）
  作為 Workspace Owner
  我要能把 OAuth 連線委託給託管服務
  以便不必自行保管每個 Provider 的 OAuth 憑證

  參照：GLOSSARY.md（託管連接來源、Managed Project、Instance Identity）、ADR-0012（已接受；SaaS 部分取代 ADR-0002）、spec 模組 saas-hosting

  Background:
    Given Workspace 與其成員存在
    And 部署可能設有 managed_project、oauth_sources 與 instance_identity

  Scenario: 未啟用託管來源時維持 self-hosted
    Given 系統未設定 managed_project
    When 使用者建立 oauth2 Connection
    Then Connection 來源為 self-hosted
    And 憑證由 Workspace 自持

  Scenario: 啟用託管來源後 OAuth 流程走 SaaS
    Given 系統已設定 managed_project 與 oauth_sources
    When 使用者發起 oauth2 Connection 建立
    Then 系統產生 saas kind 的 Connection Request
    And 請求攜帶 managed_project_id 與 provider_config_id
    And 瀏覽器被導向遠端授權 URL

  Scenario: 輪詢完成後建立 saas Connection
    Given 一筆 saas Connection Request 已完成遠端授權
    When 系統輪詢該請求或收到完成回呼
    Then 建立 source 為 saas 的 Connection
    And Connection 不儲存本機明文憑證
    And 完成後導向已儲存的本站 return URI

  Scenario: instance_identity 不跨 Workspace 洩漏
    Given instance_identity 存在
    When 乙的 Member 請求乙的 Connection 與 Connection Request
    Then 只回傳乙自己的資料
    And 不回傳任何其他 Workspace 的資料或 instance_identity

  Scenario: 清理工作處理孤兒資源
    Given 一筆 saas_cleanup 記錄為 pending
    When 清理 job 執行
    Then 遠端資源釋放後該記錄完成
    And 失敗時保留為 manual 並記錄原因
    And 被取代或退役的遠端帳號也會排入清理

  測試綁定（tests/feature/）：
    - 未啟用託管來源時維持 self-hosted → TestSaasOAuthStartFallsBackToSelfHosted、TestConnectionStaysSelfHostedWithoutManagedProject
    - 啟用託管來源後 OAuth 流程走 SaaS → TestSaasOAuthStartCreatesHostedRequest、TestStoreConnectionRequestUsesHostedSourceWhenConfigured、TestStoreConnectionRequestRejectsExternalReturnURI
    - 輪詢完成後建立 saas Connection → TestSaasOAuthPollCompletesHostedConnection、TestSaasCompletionCallbackPollsAndRedirectsToReturnURI、TestSaasCompletionCallbackIgnoresExternalReturnURI、TestSaasPollReturnsReloadedConnectionAfterRotation、TestSaasPollRetryPreservesProviderAccountID、TestSaasReauthorizationQueuesReplacedRemoteAccount
    - instance_identity 不跨 Workspace 洩漏 → TestInstanceIdentityDoesNotLeakAcrossWorkspaces、TestInstanceIdentityIsADeploymentSingleton
    - 清理工作處理孤兒資源 → TestSaasCleanupReleasesRemoteAccount、TestSaasCleanupMarksUnsafeFailureManual、TestSaasCleanupMarksMissingRemoteRequestManual、TestRetireConnectionQueuesRemoteAccountCleanup、TestExpireRequestsClearsCandidateLeaseAndQueuesSettledRow、TestSaasCleanupResumesAfterPauseExpires、TestSaasCleanupPausesOnUnauthorizedKey

  Scenario: source=saas 的 Connection 遠端執行 Action 與 Proxy
    Given 系統已設定 managed_project 與遠端 provider configuration
    And Workspace 有 source=saas 的 Connection
    When 使用者以 Runtime Token 呼叫 Action 或 Proxy
    Then 系統透過 SaaS 遠端執行，不呼叫本機 executor
    And Run 記錄保留遠端 executionId

  Scenario: source=saas 的 Connection 缺少託管設定時明確拒絕
    Given Workspace 有 source=saas 但缺少 managed_project 的 Connection
    When 使用者呼叫 Action
    Then 系統回傳明確的 oauth_source_not_configured 錯誤
    And 不會呼叫本機 executor

  Scenario: Managed project 設定、探索與 OAuth source 選擇
    Given 平台管理員以 Runtime Token 設定 managed_project
    When 平台管理員查詢 provider-configs 並選擇 service 的 saas source
    Then 回應不包含 project key
    And 仍被使用的 project 不可移除，來源改回 local 後可移除

  Scenario: SaaS 遠端失敗保留失敗分類與 execution metadata
    Given 遠端 SaaS 執行回傳失敗 envelope 與 Retry-After
    When 使用者呼叫 Action
    Then 系統回傳相同錯誤碼、失敗分類、遠端 executionId 與 Retry-After
    And Run 記錄保留失敗分類與遠端 executionId，且不儲存原始遠端訊息
