# language: zh-TW

Feature: 部署形態（現行準則，驗證以環境與文件為準）
  作為營運者
  我要在單機 Docker Compose 部署完整系統
  並確保未來遷移 Kubernetes 不改業務程式碼

  參照：ADR-0003（單機 Docker 現行、K8s 相容約束）、ADR-0008（MinIO、Mailpit 為 compose 服務）

  Scenario: 單機部署含 PostgreSQL 與檔案/MinIO、開發期 Mailpit
    Given 營運者以 docker compose 啟動
    Then 服務包含 app、PostgreSQL 與 job worker
    And 檔案儲存經 S3 相容儲存（開發期 MinIO sidecar）
    And 開發/測試期 mail 由 Mailpit 收集（不外寄）

  Scenario: 約束 1-5 作為設計檢查（非功能測試）
    Given 部署為 docker compose 單機形態
    Then app 不依賴本機磁碟狀態，session/cache/queue 為外部儲存
    And 設定全部經環境變數注入
    And migration 可獨立執行（與 app 啟動解耦）
    And 不假設單一程序單例（runtime_policy 屬 Workspace 層級）
    And 此驗證方式為部署盤點與契約檢查，不含 Helm/K8s manifests（ADR-0003 明示現階段不做）
