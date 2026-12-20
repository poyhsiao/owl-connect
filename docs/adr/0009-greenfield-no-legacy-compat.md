# ADR-0009：綠地系統——不遷移舊資料、不相容舊 token/SDK

狀態：已接受（Round 6 Q27=A、Q28=A、Q29=A、Q30=A+i18n/l10n 框架預留）

## 背景

新系統為 Laravel for Go 重建（原專案為 TypeScript）。使用者已決策 Q14「重新實作、不求 wire 完全相容」、Q12「Go 原生規範重寫」；剩餘問題為舊資料、舊憑證與舊客戶端的去留，以及 Console 的語言與時區策略。

## 決策

### 資料與憑證（Q27=A、Q28=A）

- **不遷移**原專案既有資料（connections、runtime tokens、runs 等）。新系統為綠地；既有憑證由使用者在新系統 Workspace 內重新建立。
- **不相容**舊 Runtime Token（oct_ 憑證）與原 oo CLI/SDK 的 wire：新系統發行新 token；舊客戶端在新系統不運作。理由：舊資料無 Workspace 歸屬，遷移需猜測對應關係；相容層與 Q14/Q4 決策衝突。
- 原專案僅作為行為規格參考與逐批等價驗證來源（ADR-0001/0004），不作為相容承諾對象。

### 客戶端發行範圍（Q29=A）

- Phase 0 只交付 core API 與 MCP（agent 面）。
- Go 版 CLI（`owl` 指令）與新 SDK 的重新實作列入 backlog，待 core API 穩定後再做；不在 Phase 0 驗收範圍（ADR-0007）。

### Console 語系與時區（Q30=A + i18n/l10n 框架預留）

- 現行交付：Console 以英文為主；時間以 Workspace 時區顯示，Workspace 未設定時預設 UTC。
- **i18n/l10n 框架預留**：Phase 0 即納入翻譯框架骨架（前後端皆預留），使未來新增語系不必改架構；完整多語內容翻譯不在 Phase 0 驗收範圍，屬後續工作。
- 框架須能「參考瀏覽器建議」：依瀏覽器語系（Accept-Language / 前端語系偵測）與時區（瀏覽器時區）提供建議值，供使用者在 Workspace 設定中一鍵採用（建議值，非強制套用）。

## 後果

- 綠地帶來最乾淨的 Workspace 歸屬模型；代價是既有使用者須重新建立連接與 token，Console 須明示此轉換成本（文件與 UI 文案）。
- i18n 框架預留的成本前置於 Phase 0，但避免後續國際化時的全域重構；框架選型（前端 i18n 庫、後端翻譯載入方式）於實作任務中依 Laravel for Go／Inertia 慣例定案。
