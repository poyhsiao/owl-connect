# ADR-0003：部署形態——單機 Docker 現行、Kubernetes 相容性預留

狀態：已接受（Round 2 Q9=A、Q10=A + 使用者備註）

## 背景

現階段目標是單機可運行的完整系統；使用者同時要求「考量 Kubernetes 的可能性作為未來擴展準備，但現階段不做」。資料庫採 PostgreSQL 單一資料庫（Q9=A），Workspace 以欄位隔離而非每租戶獨立資料庫。

## 決策

- **現階段**：單機 Docker Compose 部署（app + PostgreSQL + job worker 同機），以 docker compose 作為唯一正式部署路徑。
- **未來擴展**：Kubernetes 列為預留方向，現階段不建立 Helm manifests、不做 K8s 部署驗證。
- 為使未來遷移不需改程式碼，設計須遵守下列約束：
  1. App 無本機磁碟狀態（不以檔案系統存 session、暫存或上傳內容作為必要條件；檔案內容改存 S3 相容儲存，見 ADR-0008）。
  2. Session / cache / queue 外部化（腳手架的資料庫-backed 實作即符合，不引入單機記憶體 store 作為正式路徑）。
  3. 所有設定經環境變數注入（金鑰、DB 連線等），不寫死於程式或鏡像。
  4. Migration 可獨立執行（遷移 job 與 app 啟動解耦），對齊未來 K8s 的 migration job 模式。
  5. 不假設單一程序單例：原專案的 runtime_policy 全域單例改為 Workspace 層級（見 GLOSSARY.md），避免多副本部署下的狀態衝突。

## 後果

- 未來上 K8s 時，變更僅限部署層（manifests、探針、HPA 等），業務程式碼與資料模型不需調整。
- 單機時期仍排除了真實多副本驗證；橫向擴展（如多副本重複排程）待 K8s 階段再驗證。
