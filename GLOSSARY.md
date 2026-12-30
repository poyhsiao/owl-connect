# Glossary — Owl Connect（Laravel for Go 重建）

本檔案只定義領域語言，不含實作細節。術語一旦在此定案，全系統（含 migration、handler、前端頁面）統一使用，不得混用同義詞。

## 身分與隔離

- **User（使用者帳號）**：能登入系統的人類身分，狀態含 pending（待審核）與 active（已核准）。僅 active 使用者可登入 Console 與使用系統；核准是登入的前提條件（見下方「User 狀態」）。User 本身不直接擁有業務資料，存取權來自其在 Workspace 內的 Membership。
- **Workspace（工作區）**：資料隔離邊界。Connections、OAuth Apps、Runtime Tokens、Runs、Runtime Policy 全部歸屬某一個 Workspace；跨 Workspace 永遠不可見、不可存取（SuperAdmin 亦然）。
- **Membership（成員關係）**：User 與 Workspace 的多對多關聯，攜帶該使用者在此 Workspace 的 Role，決定其權限。一個 User 可同時是多個 Workspace 的成員，角色各自獨立。
- **Platform SuperAdmin（平台超級管理員）**：平台層級的身分旗標（非 Workspace 角色）。僅管理「平台層級」事物：使用者帳號治理、Workspace 清單與停用、角色範本、全域設定；不自動取得任何 Workspace 的業務資料存取權。

## 權限（RBAC）

- **Permission（權限）**：具名、可組合的最小授權單位，形如 `<resource>.<action>`（例：`connections.manage`、`members.invite`）。底層授權判斷一律對 Permission 進行，不對 Role 名稱進行。
- **Role（角色）**：一組 Permission 的具名集合（例：Owner、Admin、Member、Viewer 及自訂角色）。Role 只能定義其歸屬的 Workspace 內的權限授予；平台預設範本角色可被 Workspace Owner 複製後自訂。
- **Runtime Token（執行期權杖）**：Machine principal 的憑證，歸屬單一 Workspace（及其建立者），供 agent / 程式透過 Runtime API（`/v1`、MCP）呼叫。不是人類登入 session，不可登入 Console。

## 註冊與審核

- **User 狀態（User Status）**：`pending` 表示已註冊但未經平台管理員核准，此時不可登入、不可建立 Workspace、不可執行任何動作；`active` 表示已核准，可正常登入與使用。核准權屬於 Platform SuperAdmin，不得委派給 Workspace 角色。
- **審核制註冊（Moderated Registration）**：開放任意人註冊帳號，但新帳號預設 `pending`；未核准前僅能看到「等待審核」畫面。核准後才自動建立個人 Workspace 並成為其 Owner。

## Connector 領域

- **Provider（服務供應者）**：第三方服務的定義（如 github、gmail），含 auth 類型與其 Actions/Triggers 的 catalog。Provider 的 catalog 為平台共享的定義資料，不屬於任何 Workspace。
- **Connection（連接）**：某 Workspace 對某 Provider 的一次憑證持有（api_key / custom_credential / oauth2 / no_auth）。憑證值本身為機密；Connection 只能被其所屬 Workspace 的成員與該 Workspace 的 Runtime Token 使用。Marketplace 快照合成的虛擬 Connection（authType `marketplace`、alias `marketplace_<id>`）不對應資料庫列，僅代表已啟用的 Marketplace Provider 執行路徑。
- **Provider Account（供應者帳號）**：Connection 背後的遠端帳號身分，儲存在 `connections.provider_account_id`，只在 Provider 的身分查詢能取得時寫入（ADR-0012）。LeadIQ 的公開 `Account` 型別只提供方案資訊，因此其 local Connection 的 `provider_account_id` 永遠為 NULL，只驗證憑證。
- **託管連接來源（Hosted Connection Source）**：由外部託管服務代持 OAuth 憑證的連接來源。Connection 的 source 可為 self-hosted（Workspace 自持憑證）或 saas（由 managed_project 代持，本機只存遠端參照）；未設定 managed_project 時維持 self-hosted。
- **Managed Project（託管專案）**：遠端 SaaS 的專案身分，用來代持 saas Connection 的 OAuth 憑證。不是 Workspace，也不是安全隔離邊界。
- **OAuth App（OAuth 應用程式）**：Workspace 自備的 Provider OAuth client 設定，包含 client ID、client secret（密文儲存且不回顯）、requested scopes、可選的 redirect URI 覆寫與 Provider 宣告的額外 client 欄位；每個 (Workspace, Provider) 一筆，由 Console 的 OAuth apps 頁管理。OAuth App 與託管的 OAuth Source 並存，刪除 OAuth App 不刪除既有 Connection。
- **OAuth Source（OAuth 來源）**：Provider service 對應到 managed_project 與 provider 設定的對照，與 OAuth App 並存。
- **Instance Identity（實例身分）**：本部署在 SaaS 端的識別資料，屬部署層級（deployment-level），不歸屬任何 Workspace，也不得出現在任何 Workspace 範圍的查詢結果中（ADR-0012）。
- **Connection Request（連接請求）**：一筆待處理的 Connection 建立/更新請求，分 local 與 saas 兩種 kind；SaaS 請求攜帶 `managed_project_id`、`provider_config_id`、租約（lease）與輪詢時間。歸屬 Workspace。
- **Connection Retirement（連接退役）**：Connection 不再使用後的退役流程與紀錄；退役後憑證不再可用，但稽核紀錄保留。
- **Runtime Token Scope（權杖範圍）**：Runtime Token 對 Connection 與 Proxy 的可存取範圍，是 Runtime Policy 評估的一層（deployment → workspace policy → runtime token grant）。
- **Marketplace Preference（市集偏好）**：Workspace 對 Provider 在市集中是否啟用的偏好（`provider_preferences`），與平台層的 `marketplace_config` 分開。
- **Action（動作）**：Provider 對外暴露的一次執行操作（`<service>.<action>`），具備 input/output schema 與 required scopes。
- **Provider Executor（執行器）**：對應一個 Action 的實際執行邏輯，須以 Go 語言原生實作（遵循 Go 慣例），不得以子程序/JS 引擎執行原 TypeScript 邏輯。
- **Provider Readiness（Provider 就緒）**：Provider 是否可被呼叫的狀態。只有就緒的 Provider 會出現在公開 catalog 並接受執行；未就緒者與不存在無異。
- **Auth-Type Batch（認證類型批次）**：依 Provider 的 auth 類型分批移植的單位（例如 api_key、oauth2、custom_credential）。`Phase N` 僅是歷史里程碑簡稱，不是正式術語。
- **Runtime Policy（執行期政策）**：Workspace 層級的 allow/block 清單，評估順序為 deployment → workspace policy → runtime token grant，任一層 blocked 即拒絕。此政策與 RBAC Permission 是兩套不同機制，名稱不可混用。
- **Deployment Policy（部署政策）**：部署層級的 allow/block 清單，由部署設定注入、不屬於任何 Workspace；是 Runtime Policy 評估的第一層，與 Workspace Policy、Runtime Token Scope 疊加。
- **Egress Policy（對外連線政策）**：對第三方網路目標的允許範圍（公開 HTTPS 與 IP 分類），套用於 Provider、SaaS、Marketplace 與 Mail 的所有對外連線；不同於控制 Action／Connection 授權的 Runtime Policy，部署設定可選擇放寬私人網段，而 SaaS 與 Marketplace 固定只接受公開 HTTPS。
- **Run（執行紀錄）**：一次 Action/Proxy/Trigger 執行的稽核紀錄，歸屬 Workspace，含 caller（http/mcp/web）、成功與否、時間與（去識別化後）結果摘要。
- **Trigger（觸發器）**：Provider 提供的事件來源，操作分 poll（排程輪詢）、webhook receive（入站事件，HMAC 簽名驗證）與 stateful checkpoint（持久化輪詢狀態）。Trigger 的訂閱/管理歸屬 Workspace。
- **綠地重建（Greenfield Rebuild）**：新系統不遷移原專案資料、不相容原憑證與客戶端 wire；原專案僅為行為規格與等價驗證來源。
- **Workspace 時區（Workspace Timezone）**：Workspace 顯示 Run 時間的 IANA 時區；未設定時一律以 UTC 呈現，不隨個別瀏覽器時區變動。
- **瀏覽器建議值（Browser Suggestion）**：前端依瀏覽器語系與時區提供的建議值（如建議語系、建議時區），僅供 Workspace 設定一鍵採用，不自動強制套用。

## 明確排除（容易混淆、但本系統不採用的概念）

- **Tenant**：與 Workspace 同義混用者一律不用；系統統一使用 Workspace。
- **Project**：原專案中 Project 指遠端 SaaS 託管來源的專案（managed_project），與本系統的隔離邊界無關，禁止借用此詞指 Workspace。
- **Account**：禁止用 Account 指代 User、Workspace 或第三方 Provider 帳號；需指第三方帳號時一律寫 Provider Account 並說明是 Connection 背後的遠端帳號。
