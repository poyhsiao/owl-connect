# language: zh-TW

Feature: Provider egress 網路政策（SSRF 防護）
  作為部署者
  我要所有 Provider 出口（HTTP、WebSocket、Mail）都套用同一套網路政策
  以便遠端使用者無法把請求導向內部網路或雲端 metadata

  參照：ADR-0006（Workspace 隔離與 /v1 語意）、GLOSSARY.md（Connection / Runtime Policy）

  Scenario: Provider 請求拒絕私有與保留位址
    Given Runtime 綁定 public-only 的網路政策
    When Provider 請求指向私有 IP、IPv6 loopback 或 metadata 位址
    Then 系統在建立連線前拒絕
    And 不回傳解析後的內部 IP

  Scenario: Provider 重新導向每一跳重新檢查
    Given Provider 回應 3xx 重新導向
    When 重新導向目標為私有或保留位址
    Then 系統拒絕該跳
    And 原始請求仍只送出一次

  Scenario: 跨來源重新導向不轉送憑證標頭
    Given Provider 回應導向另一個來源的重新導向
    When 目標通過網路政策檢查
    Then 系統只保留安全標頭清單
    And 移除 Authorization 與自訂憑證標頭

  Scenario: Trusted hosts 允許私有 DNS 但不解除保留位址
    Given 部署設定 OOMOL_CONNECT_EGRESS_TRUSTED_HOSTS
    When 受信任主機解析到私有或 VPN 位址
    Then 系統允許連線
    And 解析到 loopback、link-local 或 metadata 位址時仍拒絕

  Scenario: Mail IMAP/SMTP 連線套用主機網路政策
    Given Mail Connection 的 imapHost 或 smtpHost 指向私有或保留位址
    When 成員或 Agent 驗證或使用該信箱
    Then 系統在 dial 前拒絕
    And 解析後改撥已驗證的 IP，不重新解析主機名稱

  Scenario: Guarded WebSocket 拒絕私有與保留目標
    Given Provider 以 WebSocket 連線至使用者提供的 URL
    When 主機解析為私有、loopback 或保留位址
    Then 系統在握手前拒絕
    And DNS rebinding 無法在驗證後改撥其他位址
