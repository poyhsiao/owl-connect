# ADR-0013：services 套件邊界與測試擺放政策

狀態：已接受（2026-12-22；使用者已於同日確認；拆分依「遷移順序」分批進行）

## 背景

### 現況

`services` 是單一 Go 套件，所有領域共用同一個編譯單位（截至 2026-12-22 實測）：

| 項目 | 數量 |
|---|---|
| `services` 下的 Go 檔 | 423（206 個測試檔） |
| 其中 provider executor 原始檔 / 測試檔 | 183 / 191 |
| 非 provider、非測試的 Go 檔 | 34 |
| 非測試程式碼行數 | 112,476 |
| 測試程式碼行數 | 41,559 |
| 已註冊的 Provider | 181（179 份 catalog metadata JSON，加上 example、mail） |
| `tests/feature` 測試檔 | 43 |

檔案目前只用檔名分類：`provider_<service>.go` 是 executor，`mail_*.go` 是郵件協定，`saas_*.go` 是託管 OAuth，`connection*_transitions.go` 是連線狀態機，其餘靠命名慣例。`services/catalog/` 是嵌入的 Provider metadata JSON；`services/mail/` 目前只放外部測試（`package services_test`）。

### 問題

- **沒有編譯器層級的邊界。** 任何檔案都能直接使用任何其他檔案的未匯出符號，依賴方向只能靠人工閱讀，循環依賴無法被偵測。
- **領域混雜。** Runtime 執行管線、Provider executor、Connection 狀態機、Mail 協定、SaaS 遠端流程、Workspace 存取控制、檔案儲存、Run 稽核全部在同一個命名空間，符號名稱被迫帶領域前綴（`MailMessageRef`、`SaasRequestInput`）。
- **平行開發互相干擾。** 每個 Provider 票都落在同一個套件；測試檔、helper、共用型別的修改容易衝突。
- **導航成本。** 新人或 agent 必須在 423 個檔名中判斷「這個功能屬於哪裡」，而檔名不是強制規則。
- **測試分層不明。** 單元測試、provider 測試、HTTP feature 測試、BDD 規格散落在 `services/`、`tests/feature/`、`tests/bdd/`，沒有明文政策說明什麼測試放哪裡、為什麼。

### 這張票的範圍

只做設計與決策：本票**不搬任何程式碼或測試**。使用者已確認本 ADR，拆分依「遷移順序」分批進行。

## 決策

### 1. 基本原則

1. **依賴單向。** 每個子套件只能 import 分層表中在其下方的套件；下層不得 import 上層。（`providers` 同層的單向例外見第 3 節。）
2. **子套件不得 import 根 `services`。** 根套件只做 facade 與組裝（composition root）。
3. **子套件不得呼叫 `services.From(ctx)`。** Service locator 只允許出現在 HTTP 層：handlers、middleware、routes、bootstrap，以及 feature 測試。子套件透過建構子與欄位取得協作者。
4. **由使用方定義介面。** 需要其他套件的能力時，在*使用方*宣告最小介面（例如 `runs.ConnectionRevisionPinner`），由提供方結構化滿足，根套件負責注入。這打破「互相需要」的循環，而不是再造第三個套件。
5. **共用詞彙只放 `contract`。** 兩個以上套件共用的型別或錯誤碼才進核心；只有單一領域使用的東西留在該領域。
6. **子套件不提供跨套件的 `DefaultX()`。** 預設組裝集中在根套件的 `New`。子套件只提供純建構子（catalog 的例外見第 2 節）。
7. **不使用 `init()` 或可變的套件層級全域狀態。** 註冊與快取由建構子明確建立。

### 2. 目標套件

| 套件 | 責任（一句話） | 移入的檔案 | 可 import |
|---|---|---|---|
| `services`（根） | Facade：`Services`、`New` 組裝、`From` | `services.go`；組裝用的建構子 | 全部 |
| `services/contract` | 跨套件共用的 Runtime 契約與 wire 錯誤詞彙 | `runtime.go` 的 `RuntimeError`、通用 `Err*`；`catalog.go` 的 `Provider`、`ActionDefinition`、`TriggerDefinition`、`Executor`、`TriggerExecutor`、`TriggerExecuteRequest`、`ExecuteRequest`、`ProxyExecutor`、`ProxyFile`、`ProxyRequest`、`ProxyResponse`；`http_proxy.go` 的 proxy 錯誤碼與 `DefaultProxyMaxResponseBytes`；`credential_validation.go` 的 `CredentialIdentity`、`CredentialValidator`、`IdentityQuerier` | `models` |
| `services/credentials` | 憑證驗證與 Provider 身分查詢 | `credential_validation.go`、`identity_runner.go` 及其測試 | `contract`、`models` |
| `services/providers` | Provider 共用框架：API key 注入、HTTP 呼叫、Cloudflare envelope、MCP client、UUID、proxy helper、example 樣板 | `api_key.go`、`provider_http.go`、`cloudflare.go`、`mcp_client.go`、`uuid.go`、`http_proxy.go`、`example_provider.go`、`provider_test_layout_test.go`；測試專用 helper 在子套件 `providertest/` | `contract`、`credentials`、`models` |
| `services/providers/<domain>` | 10 個依分類拆分的 Provider executor 子套件（見 2.1） | 其餘 `provider_*.go` 與 `provider_*_test.go` 依 2.1 對照表分配 | `providers`、`contract`、`credentials`、`models` |
| `services/catalog` | Provider registry、嵌入 metadata、市集偏好 | `catalog.go`、`catalog_import.go`、`provider_manifest.go`、`marketplace.go`、`catalog/*.json`、`provider_manifest.json`（JSON 與程式同目錄後，embed 路徑改為 `*.json`） | `contract`、`providers`、`providers/<domain>`、`mail`、`models` |
| `services/connections` | Connection 生命週期、狀態機、Connection Request | `connections.go`、`connection_transitions.go`、`connection_request_transitions.go` | `contract`、`credentials`、`models` |
| `services/saas` | 託管 OAuth 流程、遠端 client、清理 | `saas.go`、`saas_oauth.go`、`saas_remote.go`、`saas_cleanup.go` | `contract`、`connections`、`models` |
| `services/files` | 檔案上傳、下載、transit 清理 | `files.go` | `contract`、`models` |
| `services/mail` | IMAP/SMTP 協定與 mail provider | `mail.go`、`mail_imap.go`、`mail_protocol.go`、`mail_smtp_test.go`、`mail_tls_test.go`、`mail_imap_test.go`、`mail_protocol_test.go`，以及 `services/mail/` 現有外部測試 | `contract`、`models` |
| `services/runs` | Run 稽核、摘要、保留政策 | `run_recorder.go`、`run_summary.go`、`run_retention.go` 及其測試 | `contract`、`models` |
| `services/runtime` | Action/Proxy 執行管線、policy、Runtime Token | `runtime.go`、`proxy.go`、`runtime_policy.go`、`runtime_tokens.go` 及其測試 | `contract`、`catalog`、`runs`、`files`、`models` |
| `services/triggers` | Trigger 訂閱、執行、輪詢、webhook | `triggers.go` | `contract`、`catalog`、`runtime`、`runs`、`models` |
| `services/mcp` | MCP server 介面 | `mcp.go` | `contract`、`catalog`、`runtime`、`models` |
| `services/workspace` | Workspace 存取解析與 provision | `workspace_access.go`、`provisioning.go` 及其測試 | `models` |

`uuid.go` 只有 provider 使用，因此歸 `providers` 根（共用 helper）；若未來其他套件需要，再依規則 5 下移到核心。

### 2.1 `providers` 的子套件拆分（第一階段）

使用者於 2026-12-22 決定：第一階段就按分類拆分，而不是維持單一 `providers` 葉節點。

**根 `providers` 只留共用框架：** `api_key.go`、`provider_http.go`（`providerCall`、`doProviderCall`、JSON/多段解析等）、`cloudflare.go`、`mcp_client.go`、`uuid.go`、`http_proxy.go`、`example_provider.go`（新 provider 樣板）、`provider_test_helpers_test.go`、`provider_test_layout_test.go`。子套件需要這些 helper 時 import `providers` 根；根不得 import 任何子套件。

**對照表（唯一權威）。** 每個業務 provider 恰好屬於一個子套件：

| 子套件 | Provider（明列） |
|---|---|
| `providers/ai`（118） | affinda, aisa, aivoov, alt_text_ai, alt_text_generator_ai, anthropic, anthropic_admin, api_route, apiframe, apipie_ai, arcmira, artificial_analysis, assemblyai, attention, baixiao, bigml, bland_ai, bolna, botpress, botsonic, chatbotkit, chatpdf, cheaperinference, chengxin, claid_ai, cloro, cohere, consensus, customgpt, dandelion, deepgram, deepl, deepseek, detect_language, deutschlandgpt, devin, diffbot, docsbot_ai, docsumo, doubao_seedream, doubao_speech, dumplingai, dynapictures, eagle_doc, easy_peasy_ai, edenai, elevenlabs, elevenreader, exa, fal_ai, faraday, fiber_ai, fireflies, flowiseai, freepik, fusion-api, gemini, gladia, glyphic, gptzero, griptape, groqcloud, gumloop, hamsa, happy_scribe, harpa_ai, higgsfield_ai, honeyhive, imagetranslate_ai, jigsawstack, jina_ai, kagi, keenable, kie_ai, klangio, kling, label_studio, lacuna, langbase, langsmith, leonardo_ai, lingvanex_translation_api, litellm, loyjoy, magichour, manus, mem0, metaso, metatextai, microsoft_text_translate, mineru, minimax, mistral_ai, modjo_ai, momentum_io, moorcheh, needle, ocr_web_service, ocrspace, octen, open_hands, openai, openrouter, opper, orcarouter, orimon, otter_ai, photoroom, pod_ai, promptlayer, riveter, stack_ai, trent, typesafe_ai, valyu, voicemaker, wejam_ai, writer |
| `providers/comms`（79） | agent_mail, agora, aircall, atlas_so, avochato, avoma, bark, beamer, bird, bot_star, callerapi, callingly, callpage, chaport, chat_api_for_whatsapp, chatra, chatwork, chorus, circle, clickmeeting, clicksend, commpeak, courier, crisp, daily, data247, demodesk, dialmycalls, dingtalk_bot, discordbot, discourse, dixa, feishu_custom_bot, freshdesk, freshservice, freshstatus, front, gleap, godial, gorgias, gotify, gupshup, heartbeat, heyy, hotspotsystem, httpsms, intuiface, justcall, knock, krispcall, landbot, leexi, line, liveagent, lob, mattermost, microsoft_teams_bot, missive, mobile_text_alerts, mocean, msg91, mumble, mx_toolbox, novu, ntfy, nylas, onesignal_rest_api, proxiedmail, push_by_techulus, pushbullet, pushinator, pushover, realphonevalidation, rocket_chat, tpscheck, twilio, veriphone, vonage, whatsable |
| `providers/devtools`（173） | ably, ably_control, adafruit_io, agentearth, agentql, agenty, airbrake, algolia, amplitude, anchor_browser, anyapi, anydb, anysearch, api_ninjas, apiflash, apify, apiverve, appcircle, appdrag, appledb, appveyor, autom, axiom, baizhi_mcp, better_stack, bitrise, blaze_meter_functional, blaze_meter_performance, blaze_meter_service_virtualization, brave_search, bright_data, browse_ai, browser_use, browserbase, browserless, browserstack, bug_herd, bugbug, bugsnag, buildkite, builtwith, bunnycdn, carbone, cartes, celigo, checkly, circleci, clickhouse, cloudflare_docs, cloudflare_email_routing, cloudflare_worker, cnb, cockroach_labs, codacy, codegen, codemagic, coderabbit, commonninja, configcat, confluent, contentful, contentful_graphql, contentstack_content_delivery, contentstack_content_management, context7, contextdev, coolify, countly, cratedb_cloud, cronitor, cronly, cronlytic, cursor, databricks, datalust, datascope, daytona, deck_co, diffy, digital_ocean, docker_hub, dokploy, dynatrace, e2b, edgeone_makers, elasticsearch, eraser, felt, ffhub, firecrawl, firehydrant, fivetran, flagsmith, flotiq, fluxguard, fly, formspree, framejet, gitea, globalping, govee, grafana, grafana_cloud, gtmetrix, hasdata, healthchecks_io, hex, honeybadger, honeycomb, hookdeck, html_to_image, htmlcsstoimage, humor_api, hyperbrowser, imgix, incident_io, influxdb_cloud, instatus, interzoid, jsonbin, kadoa, keen_io, kernel, keygen, keyzy, komari, laravel_cloud, latchshot, launch_darkly, lifx, linkup, litescrape, logsnag, lokalise, mailosaur, mailtrap, metabase, mezmo, minerstat, mintlify, moesif, mongo_db_atlas_administration, mother_duck, mrscraper, mux, nango, neon, new_relic, ngrok, northflank, npm, octopus_deploy, opengraph_io, openstatus, opsgenie, ossinsight, osv, parsehub, prerender, prtg_classic, pulsetic, qdrant, quickchart, scraperapi, scrapfly, scrapingbee, screenshot_fyi, tailscale, triggercmd, upstash_redis, webvizio, zenscrape, zyte_api |
| `providers/finance`（91） | adobe_commerce, adyen, aifinmarket, alchemy, allratestoday, alpha_vantage, altoviz, anrok, baremetrics, beaconchain, benzinga, bestbuy, big_commerce, bitquery, blocknative, brex, btcpay_server, chargebee, chargeblast, chargify, chartmogul, chaserhq, check, checkout_com, cin7_core, coingecko, coinmarketcal, coinmarketcap, coinranking, credit_repair_cloud, crypto_apis, currencyapi, currencyscoop, daffy, defillama, digistore24, dune, eastmoney_miaoxiang, ecologi, elorus, eodhd_apis, faktoora, fern, fidel_api, finage, financial_modeling_prep, finchina, finlight, fixer, ftshare, fundable, fxbaogao, fxmacrodata, gangtise, gift_up, gildata, givebutter, gumroad, helcim, hithink_finance, holded, indiegogo, intrinio, investoday_mcp, invoice_ninja, jin10, jumpseller, kaleido, lemon_squeezy, lexoffice, loop_returns, loyverse, luno, maple_billing, marketstack, megaventory, metatraderapi, metronome, moneyforward_mcp, moonclerk, more_trees, mx, nasdaq, omise, open_exchange_rates, opensea, ozon, paypal, snipcart, walmart_marketplace, youzan |
| `providers/geo`（31） | accuweather, addressfinder, addresszen, aerisweather, amap, ambee, ambient_weather, arcgis_online, aviationstack, baidu_maps, big_data_cloud, dadata_ru, foursquare, geoapify, geocodio, geokeo, google_address_validation, google_maps, graphhopper, here, iqair_airvisual, luckin_coffee, mapbox, mcdonalds_cn_mcp, meituan, opencage, openweather_api, positionstack, stormglass_io, weatherbit, wttr_in |
| `providers/knowledge`（58） | abstract, api_bible, api_sports, arxiv, bainiu, balldontlie_worldcup, biorxiv_medrxiv, buzzsprout, calendarific, captainbi, census_bureau, clinicalkey, clinicaltrials_gov, cochrane, college_football_data, collegiate, countdown_api, crossref, currents_api, datacite, dealroom, embase, energy_performance_certificates, enigma, europe_pmc, fathom, fengshui, football_data, freeastroapi, geckoboard, gender_api, genderapi_io, genderize, getyoutubetranscript, guru, handelsregister_ai, hashnode, helpscout_docs, highergov, itunes_search, kaggle, listennotes, mediastack, microsoft_clarity, nasa, nationalize, news_api, newscatcher, newsdata_io, numverify, openalex, openfda, openfootball_worldcup, openpagerank, pubmed, trawlingweb, unpaywall, who_gho |
| `providers/marketing`（186） | a_leads, ablefy, abyssale, active_trail, activecampaign, adyntel, aeroleads, affinity, ahrefs, aimfox, airmeet, akta, ambivo, amplemarket, anymail_finder, apollo, appcues, appgrowing_mcp, asin_data_api, autoblogger, autobound, bannerbear, beehiiv, benchmark_email, benchmarkone, bettercontact, bigmailer, bigpicture_io, bing_webmaster, bitly, bouncer, brandfetch, braze, brevo, builder_io, buttondown, callrail, campaign_cleaner, cardly, chatarmin, chattermill, chuhaijiang, clay, clearout, close, companyenrich, conductor, contactout, coresignal, coupontools, crunchbase, crustdata, cufinder, customerio, cutt_ly, cyberimpact, databar_ai, dataforb2b, dataforseo, datagma, dealmachine, dealnews, delighted, demio, descript, discolike, doppler_marketing_automation, drimify, dropcontact, dub, elasticemail, emailable, emaillistverify, emailoctopus, emelia, encharge, enormail, explorium, fairing, fastmoss_mcp, feathery, feedier, fillout, findymail, flexmail, fomo, formcarry, freshsales, full_contact, fullenrich, fundzwatch, g2, gainsight_nxt, gatherup, genpage, getprospect, getresponse, ghost, gosquared, growsurf, harmonic_ai, helloleads, heyreach, high_level, hotjar, hunter, icypeas, indexed, insites, instabot, instantly_ai, ixspy, jiminny, junglescout, justoneapi, keepa, keyword, kickbox, kickofflabs, kit, klaviyo, klazify, klicktipp, kolsprite_mcp, l2s, la_growth_machine, laposta, leadboxer, leadfeeder, leadiq, leadmagic, lemlist, linkfox, linkly, listinggood, listmonk, livesession, logo_dev, loops, luma, lusha, magileads, mailbluster, mailbox_validator, mailboxlayer, mailcheck, mailcoach, mailercloud, mailerlite, mailersend, mailgenius, mailgun, mailjet, mails_so, mailsoftly, mailwizz, mautic, membervault, meta, mixmax, mixpanel, mktindex, moosend, neverbounce, niftyimages, ninjapear, northbeam, nyne_ai, octave, omnisend, one_page_crm, ongage, orbit, ordinal, ortto, passcreator, poper, product_fruits, profileapi, prospeo, reversecontact, sage_sales_management, similarweb_digitalrank_api, terminus_app, the_companies_api, tinyurl |
| `providers/productivity`（216） | 17track, 7_shifts, accredible_certificates, acculynx, acuity_scheduling, aftership, agiled, agility, airfocus, aitable_ai, algo_docs, amara, amazing_marvin, amilia, api2pdf, appstle_subscriptions, aroflo, ashby, assured_platform, autotask, baselinker, baserow, basin, beebole, beeminder, better_proposals, bidsketch, bloomerang, boldsign, boloforms, bookingmood, booqable, boxhero, breathe, breeze, breezy_hr, buildium, businessmap, byteforms, canny, capsule_crm, castingwords, cats, central_station_crm, certifier, cincopa, clari_copilot, classmarker, clickhelp, clockify, cloudconvert, cloudinary, cloudlayer, coda, coderpad, companycam, concord, convertapi, craftmypdf, cronfree, cubox, dachser, dailybot, dart, databox, desktime, detrack, dialpad_wfm, docmosis, docparser, docraptor, docsautomator, docsend_2_pdf, docugenerate, documenso, document360, docuseal, dovetail, dynalist, easy8, easypost, elevio, encodian, envoy, erpnext, esignatures_io, espocrm, evenium, eventee, eventzilla, everhour, eversign, exhibitday, expofp, fast_note_sync, favro, featurebase, fellow, files_com, finerworks, fireberry, firstbase, float, folk, formaloo, formbricks, formsite, formstack, formstack_documents, freshteam, gagelist, gamma, gem, getform, getnote, gigasheet, goody, greenhouse, grist, habitica, hackerrank_work, headout, helpdesk, heyzine, home_assistant, homebox, hr_partner, hrmos_kintai, hub_planner, humaans, humanitix, huodingdong_mcp, imagekit, imgbb, infolobby, intelliprint, issue_badge, it_glue, jamie, jazzhr, jibble, jobnimbus, jotform, karakeep, kenjo, kintone, klipfolio, knack, kobotoolbox, kommo, kontent_ai, kraken_io, kuaidi100, kustomer, lattice, leiga, lessonspace, lever, lightfield, lightspeed_vt, linguapop, livespace, lodgify, loomio, maintainx, make, manatal, markettime, meet_geek, mem, memento_database, memos, mindbody, mingdao, moco, mojo_helpdesk, monica_crm, motion, moxie, n8n, namely, navigatr, neetocal, neetodesk, nethunt, nimble, ninox, nocodb, nocrm_io, nozbe_teams, nusii_proposals, nutrient_document_web_services_api, odoo, oksign, oncehub, onedesk, onfleet, onlyoffice_docspace, oomnitza, oomol_console, optimoroute, pretix, printavo, printify, process_street, processplan, productboard, productive, productlane, projectmanager, proworkflow, route4me, signaturely, streak, taiga, talenthr |
=======
| `providers/ai`（115） | affinda, aisa, aivoov, alt_text_ai, alt_text_generator_ai, anthropic, anthropic_admin, api_route, apiframe, apipie_ai, arcmira, artificial_analysis, assemblyai, attention, baixiao, bigml, bland_ai, bolna, botpress, botsonic, chatbotkit, chatpdf, cheaperinference, chengxin, claid_ai, cloro, cohere, consensus, customgpt, dandelion, deepgram, deepl, deepseek, detect_language, deutschlandgpt, devin, diffbot, docsbot_ai, docsumo, doubao_seedream, doubao_speech, dumplingai, dynapictures, eagle_doc, easy_peasy_ai, edenai, elevenlabs, elevenreader, exa, fal_ai, faraday, fiber_ai, fireflies, flowiseai, freepik, fusion-api, gemini, gladia, glyphic, gptzero, griptape, groqcloud, gumloop, hamsa, happy_scribe, harpa_ai, higgsfield_ai, honeyhive, imagetranslate_ai, jigsawstack, jina_ai, kagi, keenable, kie_ai, klangio, kling, label_studio, lacuna, langbase, langsmith, leonardo_ai, lingvanex_translation_api, litellm, loyjoy, magichour, manus, mem0, metaso, metatextai, microsoft_text_translate, mineru, minimax, mistral_ai, modjo_ai, momentum_io, moorcheh, needle, ocr_web_service, ocrspace, octen, orimon, photoroom, platerecognizer, ploid, pod_ai, predis_ai, promptlayer, riveter, stack_ai, trent, typesafe_ai, valyu, voicemaker, wejam_ai, writer |
| `providers/comms`（82） | agent_mail, agora, aircall, atlas_so, avochato, avoma, bark, beamer, bird, bot_star, callerapi, callingly, callpage, chaport, chat_api_for_whatsapp, chatra, chatwork, chorus, circle, clickmeeting, clicksend, commpeak, courier, crisp, daily, data247, demodesk, dialmycalls, dingtalk_bot, discordbot, discourse, dixa, feishu_custom_bot, freshdesk, freshservice, freshstatus, front, gleap, godial, gorgias, gotify, gupshup, heartbeat, heyy, hotspotsystem, httpsms, intuiface, justcall, knock, krispcall, landbot, leexi, line, liveagent, lob, mattermost, microsoft_teams_bot, missive, mobile_text_alerts, mocean, msg91, mumble, mx_toolbox, novu, ntfy, nylas, onesignal_rest_api, porteden, postgrid, postmark, proxiedmail, push_by_techulus, pushbullet, pushinator, pushover, realphonevalidation, rocket_chat, tpscheck, twilio, veriphone, vonage, whatsable |
| `providers/devtools`（172） | ably, ably_control, adafruit_io, agentearth, agentql, agenty, airbrake, algolia, amplitude, anchor_browser, anyapi, anydb, anysearch, api_ninjas, apiflash, apify, apiverve, appcircle, appdrag, appledb, appveyor, autom, axiom, baizhi_mcp, better_stack, bitrise, blaze_meter_functional, blaze_meter_performance, blaze_meter_service_virtualization, brave_search, bright_data, browse_ai, browser_use, browserbase, browserless, browserstack, bug_herd, bugbug, bugsnag, buildkite, builtwith, bunnycdn, carbone, cartes, celigo, checkly, circleci, clickhouse, cloudflare_docs, cloudflare_email_routing, cloudflare_worker, cnb, cockroach_labs, codacy, codegen, codemagic, coderabbit, commonninja, configcat, confluent, contentful, contentful_graphql, contentstack_content_delivery, contentstack_content_management, context7, contextdev, coolify, countly, cratedb_cloud, cronitor, cronly, cronlytic, cursor, databricks, datalust, datascope, daytona, deck_co, diffy, digital_ocean, docker_hub, dokploy, dynatrace, e2b, edgeone_makers, elasticsearch, eraser, felt, ffhub, firecrawl, firehydrant, fivetran, flagsmith, flotiq, fluxguard, fly, formspree, framejet, gitea, globalping, govee, grafana, grafana_cloud, gtmetrix, hasdata, healthchecks_io, hex, honeybadger, honeycomb, hookdeck, html_to_image, htmlcsstoimage, humor_api, hyperbrowser, imgix, incident_io, influxdb_cloud, instatus, interzoid, jsonbin, kadoa, keen_io, kernel, keygen, keyzy, komari, laravel_cloud, latchshot, launch_darkly, lifx, linkup, litescrape, logsnag, lokalise, mailosaur, mailtrap, metabase, mezmo, minerstat, mintlify, moesif, mongo_db_atlas_administration, mother_duck, mrscraper, mux, nango, neon, new_relic, ngrok, northflank, npm, octopus_deploy, ossinsight, osv, parsehub, postman, practitest, prerender, prtg_classic, pulsetic, qdrant, quickchart, scraperapi, scrapfly, scrapingbee, screenshot_fyi, tailscale, triggercmd, upstash_redis, webvizio, zenscrape, zyte_api |
| `providers/finance`（93） | adobe_commerce, adyen, aifinmarket, alchemy, allratestoday, alpha_vantage, altoviz, anrok, baremetrics, beaconchain, benzinga, bestbuy, big_commerce, bitquery, blocknative, brex, btcpay_server, chargebee, chargeblast, chargify, chartmogul, chaserhq, check, checkout_com, cin7_core, coingecko, coinmarketcal, coinmarketcap, coinranking, credit_repair_cloud, crypto_apis, currencyapi, currencyscoop, daffy, defillama, digistore24, dune, eastmoney_miaoxiang, ecologi, elorus, eodhd_apis, faktoora, fern, fidel_api, finage, financial_modeling_prep, finchina, finlight, fixer, ftshare, fundable, fxbaogao, fxmacrodata, gangtise, gift_up, gildata, givebutter, gumroad, helcim, hithink_finance, holded, indiegogo, intrinio, investoday_mcp, invoice_ninja, jin10, jumpseller, kaleido, lemon_squeezy, lexoffice, loop_returns, loyverse, luno, maple_billing, marketstack, megaventory, metatraderapi, metronome, moneyforward_mcp, moonclerk, more_trees, mx, nasdaq, omise, ozon, paypal, plisio, polar, polygon_io, precoro, snipcart, walmart_marketplace, youzan |
| `providers/geo`（31） | accuweather, addressfinder, addresszen, aerisweather, amap, ambee, ambient_weather, arcgis_online, aviationstack, baidu_maps, big_data_cloud, dadata_ru, foursquare, geoapify, geocodio, geokeo, google_address_validation, google_maps, graphhopper, here, iqair_airvisual, luckin_coffee, mapbox, mcdonalds_cn_mcp, meituan, opencage, positionstack, postgrid_verify, stormglass_io, weatherbit, wttr_in |
| `providers/knowledge`（57） | abstract, api_bible, api_sports, arxiv, bainiu, balldontlie_worldcup, biorxiv_medrxiv, buzzsprout, calendarific, captainbi, census_bureau, clinicalkey, clinicaltrials_gov, cochrane, college_football_data, collegiate, countdown_api, crossref, currents_api, datacite, dealroom, embase, energy_performance_certificates, enigma, europe_pmc, fathom, fengshui, football_data, freeastroapi, geckoboard, gender_api, genderapi_io, genderize, getyoutubetranscript, guru, handelsregister_ai, hashnode, helpscout_docs, highergov, itunes_search, kaggle, listennotes, mediastack, microsoft_clarity, nasa, nationalize, news_api, newscatcher, newsdata_io, numverify, openfda, openfootball_worldcup, openpagerank, pubmed, trawlingweb, unpaywall, who_gho |
| `providers/marketing`（188） | a_leads, ablefy, abyssale, active_trail, activecampaign, adyntel, aeroleads, affinity, ahrefs, aimfox, airmeet, akta, ambivo, amplemarket, anymail_finder, apollo, appcues, appgrowing_mcp, asin_data_api, autoblogger, autobound, bannerbear, beehiiv, benchmark_email, benchmarkone, bettercontact, bigmailer, bigpicture_io, bing_webmaster, bitly, bouncer, brandfetch, braze, brevo, builder_io, buttondown, callrail, campaign_cleaner, cardly, chatarmin, chattermill, chuhaijiang, clay, clearout, close, companyenrich, conductor, contactout, coresignal, coupontools, crunchbase, crustdata, cufinder, customerio, cutt_ly, cyberimpact, databar_ai, dataforb2b, dataforseo, datagma, dealmachine, dealnews, delighted, demio, descript, discolike, doppler_marketing_automation, drimify, dropcontact, dub, elasticemail, emailable, emaillistverify, emailoctopus, emelia, encharge, enormail, explorium, fairing, fastmoss_mcp, feathery, feedier, fillout, findymail, flexmail, fomo, formcarry, freshsales, full_contact, fullenrich, fundzwatch, g2, gainsight_nxt, gatherup, genpage, getprospect, getresponse, ghost, gosquared, growsurf, harmonic_ai, helloleads, heyreach, high_level, hotjar, hunter, icypeas, indexed, insites, instabot, instantly_ai, ixspy, jiminny, junglescout, justoneapi, keepa, keyword, kickbox, kickofflabs, kit, klaviyo, klazify, klicktipp, kolsprite_mcp, l2s, la_growth_machine, laposta, leadboxer, leadfeeder, leadiq, leadmagic, lemlist, linkfox, linkly, listinggood, listmonk, livesession, logo_dev, loops, luma, lusha, magileads, mailbluster, mailbox_validator, mailboxlayer, mailcheck, mailcoach, mailercloud, mailerlite, mailersend, mailgenius, mailgun, mailjet, mails_so, mailsoftly, mailwizz, mautic, membervault, meta, mixmax, mixpanel, mktindex, moosend, neverbounce, niftyimages, ninjapear, northbeam, nyne_ai, octave, omnisend, one_page_crm, ongage, passcreator, plausible_analytics, plunk, podscribe, poper, postalytics, predictleads, product_fruits, profileapi, prospeo, reversecontact, sage_sales_management, similarweb_digitalrank_api, terminus_app, the_companies_api, tinyurl |
| `providers/productivity`（215） | 17track, 7_shifts, accredible_certificates, acculynx, acuity_scheduling, aftership, agiled, agility, airfocus, aitable_ai, algo_docs, amara, amazing_marvin, amilia, api2pdf, appstle_subscriptions, aroflo, ashby, assured_platform, autotask, baselinker, baserow, basin, beebole, beeminder, better_proposals, bidsketch, bloomerang, boldsign, boloforms, bookingmood, booqable, boxhero, breathe, breeze, breezy_hr, buildium, businessmap, byteforms, canny, capsule_crm, castingwords, cats, central_station_crm, certifier, cincopa, clari_copilot, classmarker, clickhelp, clockify, cloudconvert, cloudinary, cloudlayer, coda, coderpad, companycam, concord, convertapi, craftmypdf, cronfree, cubox, dachser, dailybot, dart, databox, desktime, detrack, dialpad_wfm, docmosis, docparser, docraptor, docsautomator, docsend_2_pdf, docugenerate, documenso, document360, docuseal, dovetail, dynalist, easy8, easypost, elevio, encodian, envoy, erpnext, esignatures_io, espocrm, evenium, eventee, eventzilla, everhour, eversign, exhibitday, expofp, fast_note_sync, favro, featurebase, fellow, files_com, finerworks, fireberry, firstbase, float, folk, formaloo, formbricks, formsite, formstack, formstack_documents, freshteam, gagelist, gamma, gem, getform, getnote, gigasheet, goody, greenhouse, grist, habitica, hackerrank_work, headout, helpdesk, heyzine, home_assistant, homebox, hr_partner, hrmos_kintai, hub_planner, humaans, humanitix, huodingdong_mcp, imagekit, imgbb, infolobby, intelliprint, issue_badge, it_glue, jamie, jazzhr, jibble, jobnimbus, jotform, karakeep, kenjo, kintone, klipfolio, knack, kobotoolbox, kommo, kontent_ai, kraken_io, kuaidi100, kustomer, lattice, leiga, lessonspace, lever, lightfield, lightspeed_vt, linguapop, livespace, lodgify, loomio, maintainx, make, manatal, markettime, meet_geek, mem, memento_database, memos, mindbody, mingdao, moco, mojo_helpdesk, monica_crm, motion, moxie, n8n, namely, navigatr, neetocal, neetodesk, nethunt, nimble, ninox, nocodb, nocrm_io, nozbe_teams, nusii_proposals, nutrient_document_web_services_api, odoo, oksign, oncehub, onedesk, onfleet, onlyoffice_docspace, optimoroute, pointagram, pretix, printavo, printify, process_street, processplan, productboard, productive, productlane, projectmanager, proworkflow, route4me, signaturely, streak, taiga, talenthr |
=======
| `providers/ai`（122） | affinda, aisa, aivoov, alt_text_ai, alt_text_generator_ai, anthropic, anthropic_admin, api_route, apiframe, apipie_ai, arcmira, artificial_analysis, assemblyai, attention, baixiao, bigml, bland_ai, bolna, botpress, botsonic, chatbotkit, chatpdf, cheaperinference, chengxin, claid_ai, cloro, cohere, consensus, customgpt, dandelion, deepgram, deepl, deepseek, detect_language, deutschlandgpt, devin, diffbot, docsbot_ai, docsumo, doubao_seedream, doubao_speech, dumplingai, dynapictures, eagle_doc, easy_peasy_ai, edenai, elevenlabs, elevenreader, exa, fal_ai, faraday, fiber_ai, fireflies, flowiseai, freepik, fusion-api, gemini, gladia, glyphic, gptzero, griptape, groqcloud, gumloop, hamsa, happy_scribe, harpa_ai, higgsfield_ai, honeyhive, imagetranslate_ai, jigsawstack, jina_ai, kagi, keenable, kie_ai, klangio, kling, label_studio, lacuna, langbase, langsmith, leonardo_ai, lingvanex_translation_api, litellm, loyjoy, magichour, manus, mem0, metaso, metatextai, microsoft_text_translate, mineru, minimax, mistral_ai, modjo_ai, momentum_io, moorcheh, needle, ocr_web_service, ocrspace, octen, open_hands, openai, openrouter, opper, orcarouter, orimon, otter_ai, photoroom, pod_ai, promptlayer, qianfan, qwen, riveter, sitespeakai, skyvern, stack_ai, trent, typesafe_ai, valyu, voicemaker, wejam_ai, writer |
| `providers/comms`（84） | agent_mail, agora, aircall, atlas_so, avochato, avoma, bark, beamer, bird, bot_star, callerapi, callingly, callpage, chaport, chat_api_for_whatsapp, chatra, chatwork, chorus, circle, clickmeeting, clicksend, commpeak, courier, crisp, daily, data247, demodesk, dialmycalls, dingtalk_bot, discordbot, discourse, dixa, feishu_custom_bot, freshdesk, freshservice, freshstatus, front, gleap, godial, gorgias, gotify, gupshup, heartbeat, heyy, hotspotsystem, httpsms, intuiface, justcall, knock, krispcall, landbot, leexi, line, liveagent, lob, mattermost, microsoft_teams_bot, missive, mobile_text_alerts, mocean, msg91, mumble, mx_toolbox, novu, ntfy, nylas, onesignal_rest_api, proxiedmail, push_by_techulus, pushbullet, pushinator, pushover, pushsafer, pylon, quo, quriiri, realphonevalidation, rocket_chat, slicktext, tpscheck, twilio, veriphone, vonage, whatsable |
| `providers/devtools`（180） | ably, ably_control, adafruit_io, agentearth, agentql, agenty, airbrake, algolia, amplitude, anchor_browser, anyapi, anydb, anysearch, api_ninjas, apiflash, apify, apiverve, appcircle, appdrag, appledb, appveyor, autom, axiom, baizhi_mcp, better_stack, bitrise, blaze_meter_functional, blaze_meter_performance, blaze_meter_service_virtualization, brave_search, bright_data, browse_ai, browser_use, browserbase, browserless, browserstack, bug_herd, bugbug, bugsnag, buildkite, builtwith, bunnycdn, carbone, cartes, celigo, checkly, circleci, clickhouse, cloudflare_docs, cloudflare_email_routing, cloudflare_worker, cnb, cockroach_labs, codacy, codegen, codemagic, coderabbit, commonninja, configcat, confluent, contentful, contentful_graphql, contentstack_content_delivery, contentstack_content_management, context7, contextdev, coolify, countly, cratedb_cloud, cronitor, cronly, cronlytic, cursor, databricks, datalust, datascope, daytona, deck_co, diffy, digital_ocean, docker_hub, dokploy, dynatrace, e2b, edgeone_makers, elasticsearch, eraser, felt, ffhub, firecrawl, firehydrant, fivetran, flagsmith, flotiq, fluxguard, fly, formspree, framejet, gitea, globalping, govee, grafana, grafana_cloud, gtmetrix, hasdata, healthchecks_io, hex, honeybadger, honeycomb, hookdeck, html_to_image, htmlcsstoimage, humor_api, hyperbrowser, imgix, incident_io, influxdb_cloud, instatus, interzoid, jsonbin, kadoa, keen_io, kernel, keygen, keyzy, komari, laravel_cloud, latchshot, launch_darkly, lifx, linkup, litescrape, logsnag, lokalise, mailosaur, mailtrap, metabase, mezmo, minerstat, mintlify, moesif, mongo_db_atlas_administration, mother_duck, mrscraper, mux, nango, neon, new_relic, ngrok, northflank, npm, octopus_deploy, opengraph_io, openstatus, opsgenie, ossinsight, osv, parsehub, prerender, prtg_classic, pulsetic, qase, qdrant, qlty, quickchart, ragie, railway, scraperapi, scrapfly, scrapingbee, screenshot_fyi, shotstack, signpath, simplelocalize, tailscale, triggercmd, upstash_redis, webvizio, zenscrape, zyte_api |
| `providers/finance`（94） | adobe_commerce, adyen, aifinmarket, alchemy, allratestoday, alpha_vantage, altoviz, anrok, baremetrics, beaconchain, benzinga, bestbuy, big_commerce, bitquery, blocknative, brex, btcpay_server, chargebee, chargeblast, chargify, chartmogul, chaserhq, check, checkout_com, cin7_core, coingecko, coinmarketcal, coinmarketcap, coinranking, credit_repair_cloud, crypto_apis, currencyapi, currencyscoop, daffy, defillama, digistore24, dune, eastmoney_miaoxiang, ecologi, elorus, eodhd_apis, faktoora, fern, fidel_api, finage, financial_modeling_prep, finchina, finlight, fixer, ftshare, fundable, fxbaogao, fxmacrodata, gangtise, gift_up, gildata, givebutter, gumroad, helcim, hithink_finance, holded, indiegogo, intrinio, investoday_mcp, invoice_ninja, jin10, jumpseller, kaleido, lemon_squeezy, lexoffice, loop_returns, loyverse, luno, maple_billing, marketstack, megaventory, metatraderapi, metronome, moneyforward_mcp, moonclerk, more_trees, mx, nasdaq, omise, open_exchange_rates, opensea, ozon, paypal, quaderno, quant_data, skyfire, snipcart, walmart_marketplace, youzan |
| `providers/geo`（32） | accuweather, addressfinder, addresszen, aerisweather, amap, ambee, ambient_weather, arcgis_online, aviationstack, baidu_maps, big_data_cloud, dadata_ru, foursquare, geoapify, geocodio, geokeo, google_address_validation, google_maps, graphhopper, here, iqair_airvisual, luckin_coffee, mapbox, mcdonalds_cn_mcp, meituan, opencage, openweather_api, positionstack, radar, stormglass_io, weatherbit, wttr_in |
| `providers/knowledge`（60） | abstract, api_bible, api_sports, arxiv, bainiu, balldontlie_worldcup, biorxiv_medrxiv, buzzsprout, calendarific, captainbi, census_bureau, clinicalkey, clinicaltrials_gov, cochrane, college_football_data, collegiate, countdown_api, crossref, currents_api, datacite, dealroom, embase, energy_performance_certificates, enigma, europe_pmc, fathom, fengshui, football_data, freeastroapi, geckoboard, gender_api, genderapi_io, genderize, getyoutubetranscript, guru, handelsregister_ai, hashnode, helpscout_docs, highergov, itunes_search, kaggle, listennotes, mediastack, microsoft_clarity, nasa, nationalize, news_api, newscatcher, newsdata_io, numverify, openalex, openfda, openfootball_worldcup, openpagerank, pubmed, qiuxiaoce, qqmusic, trawlingweb, unpaywall, who_gho |
| `providers/marketing`（195） | a_leads, ablefy, abyssale, active_trail, activecampaign, adyntel, aeroleads, affinity, ahrefs, aimfox, airmeet, akta, ambivo, amplemarket, anymail_finder, apollo, appcues, appgrowing_mcp, asin_data_api, autoblogger, autobound, bannerbear, beehiiv, benchmark_email, benchmarkone, bettercontact, bigmailer, bigpicture_io, bing_webmaster, bitly, bouncer, brandfetch, braze, brevo, builder_io, buttondown, callrail, campaign_cleaner, cardly, chatarmin, chattermill, chuhaijiang, clay, clearout, close, companyenrich, conductor, contactout, coresignal, coupontools, crunchbase, crustdata, cufinder, customerio, cutt_ly, cyberimpact, databar_ai, dataforb2b, dataforseo, datagma, dealmachine, dealnews, delighted, demio, descript, discolike, doppler_marketing_automation, drimify, dropcontact, dub, elasticemail, emailable, emaillistverify, emailoctopus, emelia, encharge, enormail, explorium, fairing, fastmoss_mcp, feathery, feedier, fillout, findymail, flexmail, fomo, formcarry, freshsales, full_contact, fullenrich, fundzwatch, g2, gainsight_nxt, gatherup, genpage, getprospect, getresponse, ghost, gosquared, growsurf, harmonic_ai, helloleads, heyreach, high_level, hotjar, hunter, icypeas, indexed, insites, instabot, instantly_ai, ixspy, jiminny, junglescout, justoneapi, keepa, keyword, kickbox, kickofflabs, kit, klaviyo, klazify, klicktipp, kolsprite_mcp, l2s, la_growth_machine, laposta, leadboxer, leadfeeder, leadiq, leadmagic, lemlist, linkfox, linkly, listinggood, listmonk, livesession, logo_dev, loops, luma, lusha, magileads, mailbluster, mailbox_validator, mailboxlayer, mailcheck, mailcoach, mailercloud, mailerlite, mailersend, mailgenius, mailgun, mailjet, mails_so, mailsoftly, mailwizz, mautic, membervault, meta, mixmax, mixpanel, mktindex, moosend, neverbounce, niftyimages, ninjapear, northbeam, nyne_ai, octave, omnisend, one_page_crm, ongage, orbit, ordinal, ortto, passcreator, poper, product_fruits, profileapi, prospeo, quentn, reversecontact, sage_sales_management, sif, signalbase, similarweb_digitalrank_api, simla, simple_analytics, simplesat, simpletexting, skio, slickdeals, terminus_app, the_companies_api, tinyurl |
| `providers/productivity`（224） | 17track, 7_shifts, accredible_certificates, acculynx, acuity_scheduling, aftership, agiled, agility, airfocus, aitable_ai, algo_docs, amara, amazing_marvin, amilia, api2pdf, appstle_subscriptions, aroflo, ashby, assured_platform, autotask, baselinker, baserow, basin, beebole, beeminder, better_proposals, bidsketch, bloomerang, boldsign, boloforms, bookingmood, booqable, boxhero, breathe, breeze, breezy_hr, buildium, businessmap, byteforms, canny, capsule_crm, castingwords, cats, central_station_crm, certifier, cincopa, clari_copilot, classmarker, clickhelp, clockify, cloudconvert, cloudinary, cloudlayer, coda, coderpad, companycam, concord, convertapi, craftmypdf, cronfree, cubox, dachser, dailybot, dart, databox, desktime, detrack, dialpad_wfm, docmosis, docparser, docraptor, docsautomator, docsend_2_pdf, docugenerate, documenso, document360, docuseal, dovetail, dynalist, easy8, easypost, elevio, encodian, envoy, erpnext, esignatures_io, espocrm, evenium, eventee, eventzilla, everhour, eversign, exhibitday, expofp, fast_note_sync, favro, featurebase, fellow, files_com, finerworks, fireberry, firstbase, float, folk, formaloo, formbricks, formsite, formstack, formstack_documents, freshteam, gagelist, gamma, gem, getform, getnote, gigasheet, goody, greenhouse, grist, habitica, hackerrank_work, headout, helpdesk, heyzine, home_assistant, homebox, hr_partner, hrmos_kintai, hub_planner, humaans, humanitix, huodingdong_mcp, imagekit, imgbb, infolobby, intelliprint, issue_badge, it_glue, jamie, jazzhr, jibble, jobnimbus, jotform, karakeep, kenjo, kintone, klipfolio, knack, kobotoolbox, kommo, kontent_ai, kraken_io, kuaidi100, kustomer, lattice, leiga, lessonspace, lever, lightfield, lightspeed_vt, linguapop, livespace, lodgify, loomio, maintainx, make, manatal, markettime, meet_geek, mem, memento_database, memos, mindbody, mingdao, moco, mojo_helpdesk, monica_crm, motion, moxie, n8n, namely, navigatr, neetocal, neetodesk, nethunt, nimble, ninox, nocodb, nocrm_io, nozbe_teams, nusii_proposals, nutrient_document_web_services_api, odoo, oksign, oncehub, onedesk, onfleet, onlyoffice_docspace, oomnitza, oomol_console, optimoroute, pretix, printavo, printify, process_street, processplan, productboard, productive, productlane, projectmanager, proworkflow, qingflow, quickbase, quintadb, quipteams, route4me, signaturely, signwell, simplybook_me, slab, sling, streak, taiga, talenthr |
| `providers/security`（48） | abuseipdb, api_void, auth0_management, bitwarden, censys, certn, cisco_meraki, clerk, control_d, crtsh, dns_filter, doppler, drata, evervault, fraudlabspro, greip, greynoise, haveibeenpwned, hoop, hybrid_analysis, ip2location, ip2proxy, ip2whois, ipdata_co, ipgeolocation_io, ipinfo_io, iplocate, ipqualityscore, ipregistry, ipstack, jumpcloud, juniper_mist, kandji, keeper_scim, knowbe4, lucid_scim, lumos, memberstack, myotp_app, neutrino, next_dns, nightfall_ai, okta, one_password, one_password_events, scanmalware, threatfox, urlhaus |
| `providers/social`（11） | ayrshare, bluesky, devto, forem, giphy, hackernews, linux_do, postiz, twitter, twitter_media, twitter_writes |

**歸屬規則：**

- 歸屬只由這張表決定。**不得**從 `catalog/*.json` 的 `categories` 推導：categories 是多值、可隨時調整的 metadata，改 metadata 不得讓程式碼搬家。
- `example_provider.go` 是新 provider 樣板、不是業務 provider，因此留在根；`provider_http.go` 等檔案是 helper，不是 executor。兩者都不在對照表中。
- Provider 專用的 helper 留在 `providers` 根，不進 `contract`；只有跨領域的契約與錯誤碼才依規則 5 上移。
- 新增 provider 的 PR 必須在同一張表加一列；移動 provider 必須同時改表與搬檔。
- 子套件之間不得互相 import；共用程式碼上移到 `providers` 根，必要時由根套件注入。
- 結構棘輪（B10）檢查 `providers/*/` 的實際檔案與本表一致：無重複、無遺漏、無未登記的 provider。

**為何是 10 個而不是 181 個：** 每個 provider 一個套件會產生 181 個幾乎只有 1–2 個檔的套件，import 路徑變長、編譯單元碎片化、共用 helper 還要再抽一層，review 成本大於隔離收益。單一 `providers` 則讓 181 個 provider 的測試與 helper 繼續互相衝突。10 個分類子套件（每個 6–30 個 provider）是中間點：同領域檔案與擁有者在一起，又不至於把每個 provider 變成一個套件。代價是分類本身有判斷成分，所以用明列對照表固定，而不是用 catalog 的 categories 自動分類；若某分類日後過大，再依第 7 節另開 ADR 細拆。

### 3. 分層與允許的 import 方向

由上而下，上層可依賴下層，下層不得依賴上層：

| 層 | 套件 | 依賴 |
|---|---|---|
| 6（最上） | `services`（根） | 全部 |
| 5 | `mcp`、`triggers` | `runtime`、`catalog`、`runs`、`contract` |
| 4 | `runtime`、`saas` | `catalog`、`files`、`runs`、`connections`（僅 saas）、`contract` |
| 3 | `catalog` | `providers`、`providers/<domain>`、`mail`、`contract` |
| 2 | `providers`（共用 helper）、`providers/<domain>`（10 個）、`connections` | `credentials`、`contract` |
| 1 | `workspace`、`files`、`runs`、`mail`、`credentials` | `contract` |
| 0（最下） | `contract` | `models` |

`models`（`app/models`）是資料模型詞彙，任何層都可 import；它不是 services 的子套件。表中只限制 `app/` 內部套件；標準庫與 `go.laravel.com/*` 等外部套件不受此表限制。

`providers/<domain>` 只能 import `providers` 根；`providers` 根不得 import 任何子套件，子套件之間也互不 import。共用 helper 一律放根，方向永遠是 `providers/<domain>` → `providers`。

分層表把兩者同列在第 2 層；同層內只允許 `providers/<domain>` → `providers` 的單向 import，反向不允許。

**循環如何避免。** 嚴格分層讓「A 需要 B、B 也需要 A」在編譯期直接失敗。遇到時只允許兩種解法：

1. 把真正共用的型別下移到 `contract`。
2. 由使用方定義介面反轉依賴。

已存在的具體案例（也是遷移時的驗收點）：

- `runs.RunRecorder` 需要 `connections.ConnectionService.ReferenceRunRevision`：在 `runs` 定義 `ConnectionRevisionPinner`，`connections` 滿足它，根套件注入。
- `credentials.CatalogCredentialValidator` 需要 catalog 查詢 Provider：在 `credentials` 定義 `ProviderIdentityLookup`，`catalog.Catalog` 滿足它，根套件注入。
- `runtime` 的 proxy 路徑需要檔案 transit：在 `runtime` 定義 `FileTransit`（`Download`、`UploadTransit`），`files.FileService` 滿足它。
- `mail` 需要把附件存成 transit 檔：沿用現有的 `MailTransitUploader` function type，根套件注入 `files`。
- `runtime`、`triggers` 需要寫 Run 稽核：依賴 `runs.RunWriter` 介面，而非具體 recorder。
- `triggers` 需要 `runtime` 的 policy scope 判斷（現行未匯出的 `loadRuntimeScope`）：`runtime` 匯出 `ScopeFor(ctx, token)`，回傳可 `CheckTrigger`、`CheckConnection` 的型別。
- `saas` 需要 `connections` 的 hosted request 狀態機（現行未匯出的 `requestTransitions.*`、`connectionStates.hosted`）：`connections` 必須提供語意化的匯出 hosted-flow API，或把 `saas_oauth.go` 的本地狀態機移入 `connections`；不可把私有 helper 原樣搬過去。

  **HostedFlow 分組的處置（2026-12-22 review）。** `connections.HostedFlow` 目前多數方法是私有 transition 的一對一轉接，但 `Complete` 本身有真實語意：它在一筆交易內延長 lease、寫入 Connection、結清 request。決定保留這個匯出分組並在此記錄：它給 `saas` 一組穩定的 hosted-flow API，私有 transition 仍可自由演進；不把 `saas` 的本地狀態機搬進 `connections`。

**結構棘輪（後續批次的工作項）。** 最終應有一個測試（建議放 `tests/structure/imports_test.go`）解析 `services/` 下所有套件的 import，對照本節的允許矩陣；同時禁止子套件 import `app/services` 或呼叫 `From(`。違反即失敗。這讓本 ADR 的規則從文件變成可執行的約束。

### 4. 留在根套件與核心的東西

**根 `services` 只保留：**

- `Services` 結構（handler 取得的入口集合）。
- `New(env, app)` 組裝，以及 `From(ctx)`。
- 沒有業務邏輯、沒有 provider 實作、沒有 SQL 查詢。

**`contract` 保留的共用詞彙：**

- `RuntimeError` 與跨領域錯誤碼（`action_not_found`、`service_not_found`、`connection_not_found`、`connection_inactive`、`policy_denied`、`invalid_input`、`connection_credential_invalid`、proxy 錯誤碼）。
- Executor 契約：`Executor`、`TriggerExecutor`、`ProxyExecutor` 與其 request/response 型別。
- Provider metadata：`Provider`、`ActionDefinition`、`TriggerDefinition`。
- 憑證契約：`CredentialIdentity`、`CredentialValidator`、`IdentityQuerier`。
- 錯誤建構 helper（現行 `runtimeErr` 改為匯出名稱，例如 `contract.Errorf`）。

**留在領域套件的例子：** mail 專屬錯誤碼（`mail_protocol_error`、`mail_folder_not_found` 等）歸 `mail`；`RunOutcome` 歸 `runs`；`ExecuteActionInput`、`ProxyInput` 歸 `runtime`。

### 5. 測試擺放政策

#### Go 的硬限制（先講清楚）

Go 的測試是套件的一部分：`go test ./x` 會編譯 `x` 目錄下所有 `*_test.go`，測試檔只能是 `package x`（白箱）或 `package x_test`（黑箱），且**必須與被測程式碼同一個目錄**。因此：

- 要測試未匯出的符號，測試只能放在該套件目錄。
- 「把所有測試集中到單一 `tests/` 資料夾」只有在測試**只使用公開 API** 時才可能；那等於放棄所有白箱測試。
- 本專案大量測試直接驗證未匯出的解析器、policy 判斷、錯誤映射（例如 `runtime_policy_test.go`、`mail_imap_test.go`），所以集中化的可行上限很低。

**政策選擇：不為了集中而犧牲白箱測試。** 集中只發生在「跨子系統的 HTTP/feature 測試」這一層。

#### 各類測試的位置

| 測試類別 | 位置 | Package | 可存取 | 例子 |
|---|---|---|---|---|
| 單元（白箱） | 被測套件同目錄 | `foo` | 未匯出符號 | `services/runtime/runtime_policy_test.go` |
| 單元（黑箱） | 被測套件同目錄 | `foo_test` | 僅匯出 API | `services/providers/http_proxy_app_test.go` |
| Provider executor | `services/providers/<domain>/` | `<domain>`（優先）或 `<domain>_test` | 該 provider 的私有 helper | `provider_<service>_test.go`，由結構棘輪強制 |
| 外部服務整合 | 被測套件同目錄，以環境變數跳過 | `foo_test` | 匯出 API | `services/mail/integration_test.go` |
| HTTP / feature | `tests/feature/` | `feature_test` | 整個應用（`tests.New(t)`） | `proxy_files_test.go`、`workspace_isolation_test.go` |
| BDD 規格 | `tests/bdd/features/` | 非 Go 套件（文件） | — | `runtime-access.feature` |
| BDD 綁定棘輪 | `tests/bdd/` | `bdd_test` | 檔案系統 | `bindings_test.go`、`bindings.tsv` |
| 跨套件測試工具 | `tests/` | `tests` | 僅公開 API | `tests.New(t)` |
| 套件內測試工具 | 被測套件同目錄；provider 共用工具放 `providers/providertest` | `foo` 或 `providertest` | 未匯出符號 | `providers/providertest/helpers.go` |
| 測試資料 | `<pkg>/testdata/`（Go 慣例）或 `tests/`（跨套件） | — | — | catalog JSON 不屬測試資料，留在 `catalog` |

**外部測試套件的評估（#181）。** 不以 `package services_test` 作為 Provider 測試的統一慣例：多數 Provider 測試直接驗證未匯出的解析器、錯誤映射與私有 helper，改成黑箱就必須匯出內部符號，違反「不為集中犧牲白箱」。`foo_test` 只用在只測公開 API 的地方（`services/mail` 的外部整合測試、`services/providers` 的結構棘輪），與上表一致。

**明確禁止：**

- 建立 `tests/unit/` 或任何鏡像 `services/` 的測試目錄。
- 為了「集中」把白箱測試改成黑箱，或刪掉未匯出行為的覆蓋。
- 在 `tests/feature` 重測已在單元層覆蓋的純函式。
- 把 BDD 當成已執行的測試套件；BDD 是規格層，聲稱「已驗證」必須指向通過的 Go 測試（見 `tests/bdd/README.md`）。

**Provider 測試的結構棘輪：** 現行 `provider_test_layout_test.go` 要求每個 Provider 有自己的 `provider_<service>_test.go`。拆分後它留在 `providers` 根，遞迴檢查 `providers/*/`（或移到 `tests/structure/`）；同時檢查 2.1 對照表與實際目錄一致。若它需要 `catalog.DefaultCatalog()`，測試改用外部 `providers_test` package，避免 `providers` → `catalog` → `providers` 的測試匯入循環。

### 6. 遷移順序（每批都能獨立保持綠）

每批都是獨立的 stacked PR，合入 `integration/services-structure`；**不得**合入一個依賴尚未合入批次的分支。每批的「綠」定義：`gofmt` 無差異、`go vet ./...`、`go test ./...`（需要資料庫時用 `scripts/test-db.sh ./...`）、`go test ./tests/bdd`。

| 批次 | 內容 | 前置 | 為何可獨立綠 |
|---|---|---|---|
| B1 | `contract`：只搬型別、介面、錯誤值與 helper，全面改為限定名稱 | 無 | 純機械式移動，不改行為；使用者已確認接受此批次，review 只看宣告搬移與 import 行。先行是因為所有後續套件都要能 import 它而不回頭依賴根套件 |
| B2 | 葉節點：`workspace`、`files`、`runs`、`mail`（可拆成 4 個 PR） | B1 | 只依賴核心與 models。`runs` 先把 Connection revision pinning 改為注入介面；`mail` 移除 `UploadTransit` 的 `From(ctx)` 預設值、改由根注入，並把 `services/mail/*_test.go` 改為 `package mail_test` |
| B3 | `credentials`：驗證器改吃 `ProviderIdentityLookup` 介面 | B1 | 介面反轉後不再 import catalog；連線建構子改為注入 validator，根套件組裝 |
| B4 | `providers`：共用 helper 留根，其餘 10 個分類子套件依 2.1 對照表搬移（可每個子套件一個 PR） | B1、B3 | 每個子套件只 import `providers` 根、contract、credentials、models；`catalog` 尚未移動，根套件仍可組裝。少數 provider 內的 `From(ctx).Files`（latchshot、photoroom）改為注入 transit uploader |
| B5 | `catalog`：registry、metadata JSON、manifest、marketplace | B1、B2（mail）、B4（全部子套件） | catalog 單向 import providers 子套件與 mail；providers 不回頭依賴 catalog |
| B6 | `connections`：ConnectionService 與兩個狀態機 | B1、B3 | 只依賴 credentials 介面與 models |
| B7 | `saas` | B6 | SaaS 流程使用 connections 的 transition helper；方向是 saas → connections，不可反向。先定義匯出的 hosted-flow API（或把 `saas_oauth.go` 的本地狀態機移入 connections），再接上遠端 client |
| B8 | `runtime`：執行管線、proxy、policy、token | B1、B2（files、runs）、B5 | 以介面注入 `FileTransit`、`RunWriter`；不 import connections |
| B9 | `triggers`、`mcp` | B8 | 兩者都在 runtime 之上，runtime 不引用它們；`triggers` 使用的 `loadRuntimeScope` 在 B8 一併匯出為 `ScopeFor` |
| B10 | 根套件收尾：`Services` 欄位改型別、刪除殘留 `DefaultX()`、加入 import 方向棘輪 | 全部 | 只改 facade 與測試，不動領域邏輯 |
| B11 | 型別前綴重複改名：`mail.MailMessage` → `mail.Message`、`connections.ConnectionService` → `connections.Service`（gopls rename） | B10 | 純改名、不搬檔；與 B1–B10 的移動分開，diff 只看識別字改名 |

**依賴推理。** 先核心（B1），再沒有下層依賴的葉節點（B2），再憑證（B3），再 provider（B4）與 registry（B5），再連線（B6）與 SaaS（B7），最後執行期（B8）與其上層（B9）、根套件收尾（B10）、改名（B11）。每一批只往「已存在的下層」搬，因此任何時刻的 import graph 都是 DAG。

**B1 的風險。** 這個批次會觸及幾乎所有檔案（`ExecuteRequest` 出現在 373 個檔案、`RuntimeError` 在 87 個）。它是機械式 churn，應在沒有大量 provider 票並行時執行，並用工具（gopls rename / gofmt）而非手改；使用者已確認接受此批次，review 只看「宣告搬移 + import 行」，不得夾帶邏輯修改。

### 7. 未來的規則

**何時開新子套件（全部滿足才開）：**

1. 能用一句話描述單一責任，且與現有其他套件不重疊。
2. 有可命名的領域詞彙（不是 `utils`、`common`、`helpers`、`misc`）。
3. 依賴可單向放入分層表；若需要循環，先證明能用介面反轉。
4. 預期長期存在，且至少有 5 個檔案或 500 行，或它是像 `contract` 一樣的契約核心。
5. 拆出去後，使用方不需要為了取得一個小函式而拖進整個領域依賴。

**不要開新套件的情況：** 只為了減少檔案數、只有 1–2 個檔案、只是把同一領域的檔案換資料夾、或想用第三個套件繞開循環。

**命名：**

- 小寫、單字或簡短複合詞，不加 `services` 前綴（是 `services/mail`，不是 `services/mailservice`）。
- 不在型別名重複套件名：新程式碼用 `mail.Message`，不是 `mail.MailMessage`；既有名稱的改名另開批次（B11），不與搬移混在一起。
- 檔案名 `<domain>_<aspect>.go`；測試 `<subject>_test.go` 同目錄。
- 不用 `internal/` 當預設；只有在同一子樹才可 import 時才使用，且必須在 ADR 說明。

**新檔案放哪：**

- 新 Provider：`providers/<domain>/provider_<service>.go` + `providers/<domain>/provider_<service>_test.go` + `catalog/<service>.json` + `catalog.DefaultCatalog` 註冊一筆；`<domain>` 依 2.1 對照表明列指定，並在同一 PR 更新對照表。
- 執行管線、policy、token：`runtime`。
- Connection 建立/輪替/退役/請求：`connections`。
- 託管 OAuth、遠端 API、清理：`saas`。
- Mail 協定與 mail action：`mail`。
- 檔案儲存與 transit：`files`。
- Run 稽核、摘要、保留：`runs`。
- Workspace 存取與 provision：`workspace`。
- 只有當型別被兩個以上子套件使用時，才加到 `contract`；只被一個套件使用時留在原處。

**Provider 套件的進一步拆分。** 第一階段已依 2.1 拆成 10 個分類子套件。若某分類再出現具體壓力（build 時間、review 衝突、分類擁有者），另開 ADR 細拆；每個 Provider 的歸屬仍必須是**明列的對照表**，不可從 catalog 的多值 `categories` 自動推導（metadata 更新不得讓程式碼搬家）。

## 後果

### 正面

- 依賴方向可見、可測試；循環在編譯期或結構測試就失敗。
- Provider 開發被隔離在 `providers/<domain>`，同領域的 provider 票集中，runtime/connection/mail 的修改不再與 provider 票衝突。
- 測試分層有明文政策：白箱留在程式旁，HTTP 集中在 `tests/feature`，BDD 只當規格。
- 新人或 agent 可以從套件名回答「這段程式屬於哪裡」。

### 成本與風險

- B1 是一次大規模機械式 diff，期間不適合大量並行 provider 票。
- 套件邊界會暴露既有的隱性耦合（例如 `From(ctx)`、`DefaultCatalog()` 在領域程式碼內），必須用介面注入修掉，而不是搬檔就好。
- `go.laravel.com` 的 service container 只認得根 `Services`；子套件不能自行 `From`，組裝全部集中在 `New`，根套件會稍微變大。
- 測試數量不會變少；provider 測試仍近 200 個檔，只是分散在 10 個子套件。
- 2.1 的對照表需要人工維護；新增或移動 provider 時若忘記改表，結構棘輪會失敗。

## 已確認的決策（2026-12-22）

1. **核心套件名稱：`contract`。** 使用者決定取代原本的 `runtimeapi`；本 ADR 已全部改名。
2. **`providers` 第一階段就按分類拆分。** 依 2.1 拆成 10 個子套件；每個 provider 的歸屬是明列對照表，不從 catalog 的 `categories` 推導。
3. **`catalog.DefaultCatalog()` 留在 `catalog`。** 不移到根套件組裝。
4. **B1 接受。** 橫跨幾乎所有檔案的純機械批次可執行；review 只看宣告搬移與 import 行。
5. **型別前綴重複另開批次。** `mail.MailMessage`、`connections.ConnectionService` 的改名放在 B11，不與 B1–B10 的搬移混合。
6. **`ConnectionService` 建構子必須注入 `CredentialValidator`。** 不由服務自己取得驗證器。
7. **`services/mail/` 現有測試目錄成為 `mail` 套件本體。** 外部測試保留在該目錄，改為 `package mail_test`。

本票不新增領域詞彙，因此未修改 `GLOSSARY.md`（套件結構與規則屬實作政策，不是領域語言）。
