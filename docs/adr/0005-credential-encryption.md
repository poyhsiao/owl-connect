# ADR-0005：OAuth 歸屬與憑證加密

狀態：已接受（Round 3 Q15=A、Q16=A）

## 背景

OAuth2 Provider 需要 OAuth client 憑證（client_id/secret）；Connection 持有第三方憑證值（api_key/custom_credential/oauth token），皆為敏感資訊。原專案採 SaaS 託管模式（platform 代持），已由 ADR-0002 排除。

## 決策

- **OAuth App 歸屬（Q15=A）**：OAuth client 由 Workspace 自備；SuperAdmin 不持有 OAuth 憑證、不提供平台預設 OAuth App。每個 (Workspace, Provider) 組合各自設定 OAuth App。
- **憑證加密（Q16=A）**：Connection 憑證值與 OAuth secret 以應用層加密（密文）儲存於 PostgreSQL；主金鑰由環境變數注入（`APP_KEY` 衍生），符合 ADR-0003 設定外部化約束。
- **Runtime Token（沿用 Q4=A）**：只存 hash（沿用原專案 oct_ 模式的精神），明文僅建立時顯示一次。

## 後果

- Workspace 需自行建立並填入第三方 OAuth App，才能建立 OAuth2 連接；Console 須提供 Workspace 層級的 OAuth Apps 設定頁（對應原專案 /oauth-apps）。
- 金鑰輪替（APP_KEY 變更時的再加密）屬營運流程，待 Round 4 Q20 定案細節。
- 不採用外部 KMS/Vault，理由：單機 Docker 部署下外部金鑰服務增加營運負擔；密文 + 環境金鑰已滿足目前威脅模型。未來遷 K8s 時以 Secret 注入同一金鑰介面即可。
