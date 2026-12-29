# ADR-0001：分階段全量移植（核心先行、執行器逐批遷移）

狀態：已接受（Round 1 Q1 + Round 2 Q6=A）

## 背景

原專案包含 1,680 個 Provider、13,856 個 Action。使用者決策為「全部都要做」——最終範圍等同原系統完整移植，並在 Laravel for Go 上以 Go 語言重建（含新增的多帳號隔離與 RBAC，原專案不具備此能力）。

## 決策

採分階段執行此最終目標：

1. **Phase 0（核心）**：多帳號隔離（Workspace/Membership）、RBAC（Permission/Role）、註冊審核、catalog 匯入、Runtime API 骨幹（actions/proxy/connections/triggers 的路由與政策評估）。
2. **Phase 1+（執行器逐批遷移）**：依 Provider 的 auth 類型由簡到難分批——`no_auth` → `api_key` → `custom_credential` → `oauth2`（Q17=A）——以 Go 原生規範逐批重寫（Q12=A）；測試以同輸入比對原 TS executor 與 Go 實作的輸出等價性、只驗證等價不要求 wire 相容（Q14）。
3. **Executor 以 Go 原生實作**（Q12=A）：遵循 Go 慣例重新實作，禁止以子程序或 JS 引擎執行原 TypeScript 邏輯。
4. 未就緒的 Provider/Action **不在 catalog／公開介面中出現**（Q13=B），等同未實作；就緒狀態與待辦清單由文件與 backlog 維護（見下方文件節），不再以執行期錯誤碼或 catalog 標示區分。

## 未就緒清單的文件化（Q13=B 補充）

- 維護一份文件（`docs/provider-readiness.md`，建立時機見 Round 4）列出每個 Provider/Action 的狀態：就緒／未就緒；未就緒者說明原因（auth 類型、相依、驗證環境等）。
- 每個未就緒項目建立對應的 backlog（task board）追蹤項，含驗證方式；該清單即為「何謂全部做完」的驗收標準文件。

## 後果

- 核心交付後即可提供多帳號 + RBAC 平台，Provider 覆蓋率隨批次逐步達到全量。
- 驗證比對需要可重現的測試憑證與沙箱環境（見後續輪次）。
- 每一批的範圍與驗證結果應記錄於對應任務中，不以「已移植」籠統宣稱。

## 修訂（2026-12-22，`spec/provider-migration-plan.md`）

- **oauth2 暫緩**：含 oauth2 的 provider（約 114 個）暫停批次遷移。目前沒有任何 ready 的 oauth2 provider，先做 1–2 個 pilot 打通授權、token 更新與測試策略，再另立專案放量。決策 2 的 `no_auth` → `api_key` → `custom_credential` 順序在此之前仍然有效。
- **blocked 重分類**：`docsend_2_pdf` 與 `imagetranslate_ai` 不再是 blocked。Transit 寫入已存在（`ExecuteRequest.Token`、`FileService.UploadTransit`，前例 `latchshot`、`photoroom`），以既有模式遷移，不需擴充 executor contract。
- **驗證深度**：單一 provider 的完成定義為 Go executor、fake server feature test、catalog import 與 readiness 列為 ready。逐個與原 TS executor 的輸出等價比對不再作為門檻，取代決策 2 中 Q14 的嚴格解讀。

## 修訂（2026-12-29，ADR-0015）

- **oauth2-only 重新列 pending**：56 個 `authTypes` 只有 `oauth2` 的 provider 在本機授權流程完成前不作 ready（ADR-0015）；backlog 為 ready 1624、pending 56。
