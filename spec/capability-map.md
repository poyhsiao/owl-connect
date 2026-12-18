# Capability Map: _reference 整合

| Module id | 職責 | 依賴 |
|---|---|---|
| connection-lifecycle | Connection identity/revision、connection requests、retirement | 既有 connection/rbac |
| runtime-access | Runtime token proxy、connection/trigger scope、runtime policy 疊層 | connection-lifecycle |
| proxy-files | Provider proxy 執行路徑與 transit files | runtime-access |
| trigger-subscriptions | Trigger subscriptions 與 trigger policy | runtime-access |
| run-audit | Run service/caller、retention、action run audit、idempotency 補齊 | — |
| marketplace | marketplace_config、provider_preferences | — |
| saas-hosting | managed_project、oauth_sources、instance_identity、SaaS OAuth 流程、saas_cleanup | connection-lifecycle, marketplace |
| misc-services | mail（IMAP/SMTP）、web、deploy 等其他 upstream 服務 | 視個別項目 |

建置順序：connection-lifecycle → runtime-access → proxy-files / trigger-subscriptions → run-audit（可並行）→ marketplace → saas-hosting → misc-services。

## 對照 upstream migration

- 0001 runtime（connections/oauth_client_configs/oauth_states/runtime_tokens/runs）→ 既有部分 + connection-lifecycle
- 0002 run service、0003 idempotency、0004 action run audit、0005 run retention → run-audit
- 0006 connection identity、0010 connection revision、0013 connection requests、0018 connection retirement → connection-lifecycle
- 0007 runtime policy、0008 runtime token policy、0009 runtime token proxy、0011 runtime token connection scope → runtime-access
- 0012 marketplace → marketplace
- 0014 saas project、0015 saas cleanup runtime → saas-hosting
- 0016 trigger policy、0017 trigger subscriptions → trigger-subscriptions