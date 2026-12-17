# ADR-0004：Runtime API 重新設計（不要求與原專案完全相容）

狀態：已接受（Round 3 Q14：A 面不變、B/C 精神——全面以 Go/Laravel for Go 重新實作，wire 不求完全相容）

## 背景

提問為「全面對齊原專案（wire shape、錯誤碼、envelope 不變）」；使用者決策為「不需要完全相容原始專案，應該重新使用當前語言、框架重新實作」。即：功能面對齊（actions/proxy/connections/triggers + MCP 介面面，Q14 的 A 面保留），但 wire 形狀以本框架的慣例重新定義，不背原專案的相容包袱。

## 決策

- Runtime API 的端點面與原專案對應（HTTP actions、proxy、connections、triggers；MCP 介面），但 wire shape（envelope、錯誤碼命名、欄位）以 Laravel for Go 風格重新定義。
- 不提供原 TS SDK / oo CLI 的 wire 相容層；原專案僅作為「行為規格」的參考與逐批比對驗證的來源（Q12=A 的輸出比對仍執行）。
- 與 Q13=B 的組合後果：未就緒項目在新 API 中**不存在**（非錯誤碼、非標示），文件與 backlog 為未就緒狀態的唯一權威來源。API 文件須明文說明此規則，避免誤判為 bug。

## 後果

- Agent/SDK 整合方須使用新 API 文件與新 SDK，不沿用原專案客戶端。
- 上游比對驗證仍需保留（行為等價驗證），但比對層在測試而非生產 wire。
- API 版本策略（`/v1` 前綴與否、breaking change 範圍）待 Round 4 Q19 定案。
