# Provider Readiness

Authority for which providers are callable in Owl Connect (ADR-0004).
Only **ready** providers appear in the catalog and accept executions;
anything else is absent — indistinguishable from nonexistent.

| Provider | Service | Auth | Status | Actions |
|---|---|---|---|---|
| Abstract | `abstract` | api_key | ready | `abstract.validate_email` |
| AbuseIPDB | `abuseipdb` | api_key | ready | `abuseipdb.blacklist`, `abuseipdb.check_block`, `abuseipdb.check_ip`, `abuseipdb.get_reports` |
| AccuWeather | `accuweather` | api_key | ready | `accuweather.get_current_conditions`, `accuweather.get_daily_forecast`, `accuweather.get_hourly_forecast`, `accuweather.get_location_by_geoposition`, `accuweather.search_locations` |
| AeroLeads | `aeroleads` | api_key | ready | `aeroleads.get_details_from_linkedin_url` |
| AiVOOV | `aivoov` | api_key | ready | `aivoov.list_voices`, `aivoov.create_audio` |
| AllRatesToday | `allratestoday` | no_auth | ready | `allratestoday.convert`, `allratestoday.get_latest_rates` |
| Alt Text Generator AI | `alt_text_generator_ai` | api_key | ready | `alt_text_generator_ai.generate_alt_text` |
| API2PDF | `api2pdf` | api_key | ready | `api2pdf.markdown_to_pdf` |
| API Route | `api_route` | api_key | ready | `api_route.create_chat_completion`, `api_route.list_models` |
| AppleDB | `appledb` | no_auth | ready | `appledb.get_device`, `appledb.get_os_build`, `appledb.search_devices`, `appledb.search_os_builds` |
| arXiv | `arxiv` | no_auth | ready | `arxiv.get_paper`, `arxiv.get_papers`, `arxiv.list_recent_papers`, `arxiv.search_by_abstract`, `arxiv.search_by_all_fields`, `arxiv.search_by_author`, `arxiv.search_by_title`, `arxiv.search_papers` |
| Ashby | `ashby` | api_key | ready | `ashby.api_key_info`, `ashby.list_jobs`, `ashby.list_candidates`, `ashby.search_candidates` |
| Beebole | `beebole` | api_key | ready | `beebole.execute_graphql` |
| BigPicture.io | `bigpicture_io` | api_key | ready | `bigpicture_io.find_company_by_domain`, `bigpicture_io.find_company_by_ip` |
| bioRxiv and medRxiv | `biorxiv_medrxiv` | no_auth | ready | `biorxiv_medrxiv.get_content_statistics`, `biorxiv_medrxiv.get_preprint`, `biorxiv_medrxiv.get_usage_statistics`, `biorxiv_medrxiv.list_preprints`, `biorxiv_medrxiv.list_published_articles`, `biorxiv_medrxiv.list_publisher_articles` |
| Bitquery | `bitquery` | api_key | ready | `bitquery.run_query` |
| Bitrise | `bitrise` | api_key | ready | `bitrise.list_apps`, `bitrise.list_builds`, `bitrise.get_build`, `bitrise.trigger_build` |
| Bitwarden | `bitwarden` | custom_credential | ready | `bitwarden.get_collection`, `bitwarden.get_group`, `bitwarden.get_group_member_ids`, `bitwarden.get_member`, `bitwarden.get_member_group_ids`, `bitwarden.get_policy`, `bitwarden.get_subscription`, `bitwarden.list_collections`, `bitwarden.list_events`, `bitwarden.list_groups`, `bitwarden.list_members`, `bitwarden.list_policies` |
| Blocknative | `blocknative` | api_key | ready | `blocknative.list_supported_chains`, `blocknative.list_gas_oracles`, `blocknative.get_gas_prices`, `blocknative.get_gas_price_distribution` |
| Bookingmood | `bookingmood` | api_key | ready | `bookingmood.list_bookings`, `bookingmood.list_products`, `bookingmood.query_availability` |
| Brandfetch | `brandfetch` | api_key | ready | `brandfetch.get_brand`, `brandfetch.get_transaction_info` |
| ByteForms | `byteforms` | api_key | ready | `byteforms.list_forms`, `byteforms.get_form`, `byteforms.list_form_responses` |
| CallerAPI | `callerapi` | api_key | ready | `callerapi.get_user_information`, `callerapi.get_phone_number_information` |
| CaptainBI | `captainbi` | custom_credential | ready | `captainbi.get_business_report`, `captainbi.get_product_profit_report`, `captainbi.get_store_profit_report`, `captainbi.list_inventory`, `captainbi.list_product_details`, `captainbi.list_products`, `captainbi.list_refunds`, `captainbi.list_returns`, `captainbi.list_stores` |
| Censys | `censys` | api_key | ready | `censys.get_certificate`, `censys.get_host`, `censys.get_web_property` |
| ChartMogul | `chartmogul` | api_key | ready | `chartmogul.get_account`, `chartmogul.get_customer`, `chartmogul.list_contacts`, `chartmogul.list_customers`, `chartmogul.list_sources` |
| Cheaper Inference | `cheaperinference` | api_key | ready | `cheaperinference.create_chat_completion`, `cheaperinference.create_message`, `cheaperinference.list_models` |
| Claid AI | `claid_ai` | api_key | ready | `claid_ai.edit_image`, `claid_ai.get_edit_task`, `claid_ai.submit_edit_image` |
| ClickHouse | `clickhouse` | custom_credential | ready | `clickhouse.execute_query`, `clickhouse.get_database_schema`, `clickhouse.get_table_schema`, `clickhouse.list_databases`, `clickhouse.list_tables` |
| ClinicalTrials.gov | `clinicaltrials_gov` | no_auth | ready | `clinicaltrials_gov.get_api_version`, `clinicaltrials_gov.get_field_value_statistics`, `clinicaltrials_gov.get_list_field_size_statistics`, `clinicaltrials_gov.get_registry_size_statistics`, `clinicaltrials_gov.get_studies_by_nct_ids`, `clinicaltrials_gov.get_study`, `clinicaltrials_gov.get_study_documents`, `clinicaltrials_gov.get_study_eligibility`, `clinicaltrials_gov.get_study_locations`, `clinicaltrials_gov.get_study_metadata`, `clinicaltrials_gov.get_study_results`, `clinicaltrials_gov.list_enums`, `clinicaltrials_gov.list_search_areas`, `clinicaltrials_gov.search_studies` |
| Cloudflare Docs | `cloudflare_docs` | custom_credential | ready | `cloudflare_docs.get_pages_to_workers_migration_guide`, `cloudflare_docs.search_cloudflare_documentation` |
| Cloudflare Email Routing | `cloudflare_email_routing` | custom_credential | ready | `cloudflare_email_routing.create_routing_rule`, `cloudflare_email_routing.delete_routing_rule`, `cloudflare_email_routing.list_destination_addresses`, `cloudflare_email_routing.list_routing_rules`, `cloudflare_email_routing.update_routing_rule` |
| Cloudflare Worker | `cloudflare_worker` | custom_credential | ready | `cloudflare_worker.cancel_build`, `cloudflare_worker.create_manual_build`, `cloudflare_worker.create_worker`, `cloudflare_worker.delete_worker`, `cloudflare_worker.delete_worker_script`, `cloudflare_worker.delete_worker_script_secret`, `cloudflare_worker.edit_worker`, `cloudflare_worker.get_build`, `cloudflare_worker.get_build_logs`, `cloudflare_worker.get_worker`, `cloudflare_worker.get_worker_script_content`, `cloudflare_worker.get_worker_script_secret`, `cloudflare_worker.get_worker_script_settings`, `cloudflare_worker.list_accounts`, `cloudflare_worker.list_build_triggers`, `cloudflare_worker.list_builds`, `cloudflare_worker.list_worker_script_secrets`, `cloudflare_worker.list_worker_scripts`, `cloudflare_worker.list_workers`, `cloudflare_worker.patch_worker_script_settings`, `cloudflare_worker.put_worker_script_content`, `cloudflare_worker.put_worker_script_secret`, `cloudflare_worker.search_worker_scripts`, `cloudflare_worker.update_worker`, `cloudflare_worker.upload_worker_script` |
| Cochrane | `cochrane` | custom_credential | ready | `cochrane.get_review_metadata`, `cochrane.get_review_roles`, `cochrane.list_review_translations`, `cochrane.list_review_versions` |
| Collegiate Dictionary | `collegiate` | api_key | ready | `collegiate.lookup_word` |
| Consensus | `consensus` | api_key | ready | `consensus.search_papers` |
| Context7 | `context7` | api_key | ready | `context7.search_libraries`, `context7.get_documentation_context` |
| Crossref | `crossref` | no_auth, api_key | ready | `crossref.get_work`, `crossref.get_work_agency`, `crossref.list_works`, `crossref.match_reference`, `crossref.list_changed_works`, `crossref.list_scoped_works`, `crossref.get_resource`, `crossref.list_resources`, `crossref.export_work_citation`, `crossref.list_citation_styles`, `crossref.list_citation_locales` |
| crt.sh | `crtsh` | no_auth | ready | `crtsh.search_certificates` |
| Cubox | `cubox` | custom_credential | ready | `cubox.save_url` |
| Customer.io | `customerio` | custom_credential | ready | `customerio.delete_customer`, `customerio.identify_customer`, `customerio.merge_customers`, `customerio.suppress_customer`, `customerio.track_anonymous_event`, `customerio.track_customer_event`, `customerio.unsuppress_customer` |
| Cuttly | `cutt_ly` | api_key | ready | `cutt_ly.get_link_analytics`, `cutt_ly.shorten_url` |
| DataCite | `datacite` | no_auth, api_key | ready | `datacite.get_doi`, `datacite.list_dois` |
| DataForSEO | `dataforseo` | custom_credential | ready | `dataforseo.backlinks_anchors_live`, `dataforseo.backlinks_list_live`, `dataforseo.backlinks_referring_domains_live`, `dataforseo.backlinks_summary_live`, `dataforseo.get_amazon_asins_task`, `dataforseo.get_amazon_products_task`, `dataforseo.get_amazon_sellers_task`, `dataforseo.get_user_data`, `dataforseo.google_ads_search_volume_live`, `dataforseo.google_domain_rank_overview_live`, `dataforseo.google_keyword_ideas_live`, `dataforseo.google_keyword_overview_live`, `dataforseo.google_keyword_suggestions_live`, `dataforseo.google_keywords_for_site_live`, `dataforseo.google_organic_live_advanced`, `dataforseo.google_relevant_pages_live`, `dataforseo.google_serp_competitors_live`, `dataforseo.list_amazon_tasks_ready`, `dataforseo.submit_amazon_asins_task`, `dataforseo.submit_amazon_products_task`, `dataforseo.submit_amazon_sellers_task` |
| DealNews | `dealnews` | no_auth | ready | `dealnews.list_blog_posts`, `dealnews.list_category_deals`, `dealnews.list_editors_choice_deals`, `dealnews.list_latest_deals`, `dealnews.list_popular_deals` |
| Dealroom | `dealroom` | api_key | ready | `dealroom.search_companies`, `dealroom.search_investors`, `dealroom.search_transactions` |
| DeepL | `deepl` | api_key | ready | `deepl.list_supported_languages`, `deepl.get_usage`, `deepl.translate_text` |
| DeFiLlama | `defillama` | no_auth, api_key | ready | `defillama.get_bridges_bridge_by_id`, `defillama.get_bridges_bridgedaystats_by_timestamp_by_chain`, `defillama.get_bridges_bridges`, `defillama.get_bridges_bridgevolume_by_chain`, `defillama.get_bridges_transactions_by_id`, `defillama.get_categories`, `defillama.get_chain_assets`, `defillama.get_coins_batch_historical`, `defillama.get_coins_block_by_chain_by_timestamp`, `defillama.get_coins_chart_by_coins`, `defillama.get_coins_percentage_by_coins`, `defillama.get_coins_prices_current_by_coins`, `defillama.get_coins_prices_first_by_coins`, `defillama.get_coins_prices_historical_by_timestamp_by_coins`, `defillama.get_dat_institutions`, `defillama.get_dat_institutions_by_symbol`, `defillama.get_emission_by_protocol`, `defillama.get_emissions`, `defillama.get_entities`, `defillama.get_equities_v1_companies_list`, `defillama.get_equities_v1_dimensions`, `defillama.get_equities_v1_earnings_calendar`, `defillama.get_equities_v1_filings`, `defillama.get_equities_v1_industries`, `defillama.get_equities_v1_ohlcv`, `defillama.get_equities_v1_onchain`, `defillama.get_equities_v1_price_history`, `defillama.get_equities_v1_sector`, `defillama.get_equities_v1_sectors`, `defillama.get_equities_v1_sectors_overview`, `defillama.get_equities_v1_statements`, `defillama.get_equities_v1_summary`, `defillama.get_etfs_flows`, `defillama.get_etfs_snapshot`, `defillama.get_fdv_performance_by_period`, `defillama.get_forks`, `defillama.get_hacks`, `defillama.get_historical_liquidity_by_token`, `defillama.get_inflows_by_protocol_by_timestamp`, `defillama.get_lst_rates`, `defillama.get_oracles`, `defillama.get_overview_derivatives`, `defillama.get_overview_dexs`, `defillama.get_overview_dexs_by_chain`, `defillama.get_overview_fees`, `defillama.get_overview_fees_by_chain`, `defillama.get_overview_open_interest`, `defillama.get_overview_options`, `defillama.get_overview_options_by_chain`, `defillama.get_perp_funding_rates`, `defillama.get_pre_ipo_v1_companies_list`, `defillama.get_pre_ipo_v1_integrations`, `defillama.get_pre_ipo_v1_raises`, `defillama.get_pre_ipo_v1_summary`, `defillama.get_pre_ipo_v1_valuations`, `defillama.get_protocol_by_protocol`, `defillama.get_protocols`, `defillama.get_raises`, `defillama.get_rwa_chain_by_chain`, `defillama.get_rwa_chart_chain_breakdown`, `defillama.get_rwa_chart_chain_by_chain`, `defillama.get_rwa_current`, `defillama.get_rwa_list`, `defillama.get_rwa_stats`, `defillama.get_stablecoins_stablecoin_by_asset`, `defillama.get_stablecoins_stablecoinchains`, `defillama.get_stablecoins_stablecoincharts_all`, `defillama.get_stablecoins_stablecoincharts_by_chain`, `defillama.get_stablecoins_stablecoindominance_by_chain`, `defillama.get_stablecoins_stablecoinprices`, `defillama.get_stablecoins_stablecoins`, `defillama.get_summary_derivatives_by_protocol`, `defillama.get_summary_dexs_by_protocol`, `defillama.get_summary_fees_by_protocol`, `defillama.get_summary_options_by_protocol`, `defillama.get_token_protocols_by_symbol`, `defillama.get_treasuries`, `defillama.get_tvl_by_protocol`, `defillama.get_usage`, `defillama.get_v2_chains`, `defillama.get_v2_chart_by_metric`, `defillama.get_v2_chart_by_metric_category_by_category`, `defillama.get_v2_chart_by_metric_category_by_category_chain_breakdown`, `defillama.get_v2_chart_by_metric_category_by_category_chain_by_chain`, `defillama.get_v2_chart_by_metric_category_by_category_chain_by_chain_protocol_breakdown`, `defillama.get_v2_chart_by_metric_category_by_category_protocol_breakdown`, `defillama.get_v2_chart_by_metric_chain_breakdown`, `defillama.get_v2_chart_by_metric_chain_by_chain`, `defillama.get_v2_chart_by_metric_chain_by_chain_protocol_breakdown`, `defillama.get_v2_chart_by_metric_protocol_breakdown`, `defillama.get_v2_chart_by_metric_protocol_by_protocol`, `defillama.get_v2_chart_by_metric_protocol_by_protocol_chain_breakdown`, `defillama.get_v2_chart_by_metric_protocol_by_protocol_label_breakdown`, `defillama.get_v2_chart_by_metric_protocol_by_protocol_version_breakdown`, `defillama.get_v2_chart_fork_protocol_breakdown`, `defillama.get_v2_chart_fork_protocol_by_protocol`, `defillama.get_v2_chart_oracle`, `defillama.get_v2_chart_oracle_chain_breakdown`, `defillama.get_v2_chart_oracle_chain_by_chain`, `defillama.get_v2_chart_oracle_chain_by_chain_protocol_breakdown`, `defillama.get_v2_chart_oracle_protocol_breakdown`, `defillama.get_v2_chart_oracle_protocol_by_protocol`, `defillama.get_v2_chart_oracle_protocol_by_protocol_chain_breakdown`, `defillama.get_v2_chart_treasury_protocol_by_protocol`, `defillama.get_v2_chart_treasury_protocol_by_protocol_chain_breakdown`, `defillama.get_v2_chart_treasury_protocol_by_protocol_token_breakdown`, `defillama.get_v2_chart_tvl_protocol_by_protocol`, `defillama.get_v2_chart_tvl_protocol_by_protocol_chain_breakdown`, `defillama.get_v2_chart_tvl_protocol_by_protocol_token_breakdown`, `defillama.get_v2_historical_chain_tvl`, `defillama.get_v2_historical_chain_tvl_by_chain`, `defillama.get_v2_metrics_by_metric`, `defillama.get_v2_metrics_by_metric_category_by_category`, `defillama.get_v2_metrics_by_metric_category_by_category_chain_by_chain`, `defillama.get_v2_metrics_by_metric_chain_by_chain`, `defillama.get_v2_metrics_by_metric_protocol_by_protocol`, `defillama.get_v2_metrics_financial_statement_protocol_by_protocol`, `defillama.get_v2_metrics_fork`, `defillama.get_v2_metrics_oracle`, `defillama.get_v2_metrics_treasury_protocol_by_protocol`, `defillama.get_v2_metrics_tvl_protocol_by_protocol`, `defillama.get_yields_v1_chart_by_pool`, `defillama.get_yields_v1_chart_lend_borrow_by_pool`, `defillama.get_yields_v1_pools`, `defillama.get_yields_v1_pools_borrow`, `defillama.get_yields_v2_borrow_markets`, `defillama.get_yields_v2_borrow_markets_by_id_history`, `defillama.get_yields_v2_borrow_routes`, `defillama.get_yields_v2_earn`, `defillama.get_yields_v2_earn_by_id_history`, `defillama.get_yields_v2_earn_query`, `defillama.get_yields_v2_earn_verified`, `defillama.get_yields_v2_earn_verified_by_id`, `defillama.get_yields_v2_earn_verified_by_id_history`, `defillama.get_yields_v2_loops` |
| Diffbot | `diffbot` | api_key | ready | `diffbot.extract_article` |
| DocRaptor | `docraptor` | api_key | ready | `docraptor.create_hosted_document` |
| Documenso | `documenso` | api_key | ready | `documenso.list_envelopes`, `documenso.get_envelope`, `documenso.list_templates`, `documenso.get_template` |
| Doubao Seedream | `doubao_seedream` | api_key | ready | `doubao_seedream.generate_image` |
| Drimify | `drimify` | api_key | ready | `drimify.list_app_data_collections`, `drimify.get_app_data_collection` |
| Dropcontact | `dropcontact` | api_key | ready | `dropcontact.submit_enrichment`, `dropcontact.get_enrichment_result` |
| Eden AI | `edenai` | api_key | ready | `edenai.list_models`, `edenai.create_chat_completion` |
| Encharge | `encharge` | api_key | ready | `encharge.send_email` |
| Europe PMC | `europe_pmc` | no_auth | ready | `europe_pmc.search_publications`, `europe_pmc.get_publication`, `europe_pmc.get_references`, `europe_pmc.get_citations`, `europe_pmc.get_data_links`, `europe_pmc.get_full_text_xml`, `europe_pmc.get_evaluations`, `europe_pmc.check_article_status`, `europe_pmc.get_annotations_by_articles`, `europe_pmc.search_annotations_by_entity`, `europe_pmc.search_annotations_by_relationship`, `europe_pmc.search_annotations_by_provider`, `europe_pmc.search_annotations_by_section_or_type`, `europe_pmc.search_grants` |
| 範例 Provider | `example` | no_auth | ready | `example.echo` |
| Fairing | `fairing` | api_key | ready | `fairing.list_responses` |
| Fivetran | `fivetran` | custom_credential | ready | `fivetran.get_hybrid_deployment_agent`, `fivetran.get_log_service`, `fivetran.get_transformation_project`, `fivetran.list_hybrid_deployment_agents`, `fivetran.list_log_services`, `fivetran.list_transformation_projects` |
| Formstack Documents | `formstack_documents` | custom_credential | ready | `formstack_documents.copy_document`, `formstack_documents.create_document`, `formstack_documents.delete_document`, `formstack_documents.get_document`, `formstack_documents.get_document_fields`, `formstack_documents.list_documents`, `formstack_documents.update_document` |
| FundzWatch | `fundzwatch` | no_auth, api_key | ready | `fundzwatch.add_to_watchlist`, `fundzwatch.get_benefit_plans`, `fundzwatch.get_brokers`, `fundzwatch.get_events`, `fundzwatch.get_funded_and_hiring`, `fundzwatch.get_lenders`, `fundzwatch.get_market_brief`, `fundzwatch.get_market_pulse`, `fundzwatch.get_money_in_motion`, `fundzwatch.get_renewal_radar`, `fundzwatch.get_scored_leads`, `fundzwatch.get_stacked_borrowers`, `fundzwatch.get_usage`, `fundzwatch.get_watchlist`, `fundzwatch.get_watchlist_events` |
| FXMacroData | `fxmacrodata` | no_auth, api_key | ready | `fxmacrodata.get_announcements`, `fxmacrodata.get_latest_announcements`, `fxmacrodata.get_release_calendar`, `fxmacrodata.get_data_catalogue`, `fxmacrodata.get_forex`, `fxmacrodata.get_cot` |
| GageList | `gagelist` | custom_credential | ready | `gagelist.get_account_status`, `gagelist.get_account_settings`, `gagelist.list_manufacturers`, `gagelist.create_manufacturer`, `gagelist.update_manufacturer`, `gagelist.delete_manufacturer`, `gagelist.list_gage_records`, `gagelist.get_gage_record`, `gagelist.list_calibration_records`, `gagelist.get_calibration_record` |
| GatherUp | `gatherup` | custom_credential | ready | `gatherup.get_business`, `gatherup.get_customer`, `gatherup.list_businesses`, `gatherup.list_customers` |
| Geckoboard | `geckoboard` | api_key | ready | `geckoboard.find_or_create_dataset`, `geckoboard.append_dataset_data`, `geckoboard.replace_dataset_data`, `geckoboard.delete_dataset` |
| Genderize | `genderize` | api_key | ready | `genderize.predict_gender`, `genderize.predict_gender_batch` |
| Geokeo | `geokeo` | api_key | ready | `geokeo.geocode_forward`, `geokeo.geocode_reverse` |
| Getform | `getform` | api_key | ready | `getform.submit_form`, `getform.list_submissions` |
| Google Address Validation | `google_address_validation` | api_key | ready | `google_address_validation.provide_validation_feedback`, `google_address_validation.validate_address` |
| GPTZero | `gptzero` | api_key | ready | `gptzero.detect_text` |
| GreyNoise | `greynoise` | no_auth | ready | `greynoise.lookup_ip` |
| Hacker News | `hackernews` | no_auth | ready | `hackernews.get_ask_stories`, `hackernews.get_best_stories`, `hackernews.get_item`, `hackernews.get_item_with_id`, `hackernews.get_job_stories`, `hackernews.get_latest_posts`, `hackernews.get_max_item_id`, `hackernews.get_new_stories`, `hackernews.get_show_stories`, `hackernews.get_top_stories`, `hackernews.get_updates`, `hackernews.get_user`, `hackernews.get_user_by_username`, `hackernews.search_posts` |
| Hamsa | `hamsa` | api_key | ready | `hamsa.get_project`, `hamsa.list_voice_agents`, `hamsa.get_voice_agent`, `hamsa.list_tts_voices` |
| Handelsregister AI | `handelsregister_ai` | api_key | ready | `handelsregister_ai.search_organizations`, `handelsregister_ai.fetch_organization` |
| HasData | `hasdata` | api_key | ready | `hasdata.scrape_web`, `hasdata.search_google_serp` |
| HelloLeads | `helloleads` | api_key | ready | `helloleads.get_web_form_definition`, `helloleads.submit_web_form` |
| Hotjar | `hotjar` | custom_credential | ready | `hotjar.list_surveys`, `hotjar.get_survey`, `hotjar.list_survey_responses`, `hotjar.submit_user_lookup` |
| HTML to Image | `html_to_image` | api_key | ready | `html_to_image.convert_html_to_image`, `html_to_image.capture_website_screenshot` |
| Indiegogo | `indiegogo` | no_auth | ready | `indiegogo.get_creator`, `indiegogo.get_crowdfunding_project`, `indiegogo.list_active_crowdfunding_projects` |
| IP2Proxy | `ip2proxy` | api_key | ready | `ip2proxy.lookup_ip` |
| IP2WHOIS | `ip2whois` | api_key | ready | `ip2whois.lookup_domain`, `ip2whois.lookup_hosted_domains` |
| IPQualityScore | `ipqualityscore` | api_key | ready | `ipqualityscore.check_ip_reputation`, `ipqualityscore.validate_email`, `ipqualityscore.validate_phone`, `ipqualityscore.scan_url` |
| iTunes Search | `itunes_search` | no_auth | ready | `itunes_search.lookup_store`, `itunes_search.search_store` |
| Jina AI | `jina_ai` | api_key | ready | `jina_ai.create_embeddings`, `jina_ai.rerank_documents` |
| Kagi Universal Summarizer | `kagi` | api_key | ready | `kagi.summarize` |
| Keenable | `keenable` | no_auth, api_key | ready | `keenable.fetch`, `keenable.search` |
| Kickbox | `kickbox` | api_key | ready | `kickbox.check_disposable_email`, `kickbox.verify_email` |
| KIE.AI | `kie_ai` | api_key | ready | `kie_ai.get_account_credits`, `kie_ai.get_download_url` |
| Kling AI | `kling` | api_key | ready | `kling.get_video_generation`, `kling.submit_video_generation` |
| KrispCall | `krispcall` | custom_credential | ready | `krispcall.create_contact`, `krispcall.delete_contact`, `krispcall.get_contact`, `krispcall.get_member`, `krispcall.get_workspace`, `krispcall.list_contacts`, `krispcall.list_members`, `krispcall.update_contact` |
| Lacuna | `lacuna` | no_auth | ready | `lacuna.search`, `lacuna.get_paper`, `lacuna.get_direction`, `lacuna.get_direction_papers`, `lacuna.get_author_context`, `lacuna.get_hypothesis` |
| Latchshot | `latchshot` | api_key | ready | `latchshot.capture_page`, `latchshot.get_usage` |
| LeadIQ | `leadiq` | api_key | ready | `leadiq.get_account`, `leadiq.search_people`, `leadiq.search_company`, `leadiq.flat_advanced_search`, `leadiq.grouped_advanced_search` |
| Linguapop | `linguapop` | api_key | ready | `linguapop.list_available_languages`, `linguapop.send_invitation` |
| Linux DO | `linux_do` | no_auth | ready | `linux_do.list_badge_grants`, `linux_do.list_category_tag_topics`, `linux_do.list_category_topics`, `linux_do.list_group_mentions`, `linux_do.list_group_posts`, `linux_do.list_hot_topics`, `linux_do.list_latest_posts`, `linux_do.list_latest_topics`, `linux_do.list_tag_topics`, `linux_do.list_top_topics`, `linux_do.list_topic_posts`, `linux_do.list_user_posts`, `linux_do.list_user_topics` |
| LiveSession | `livesession` | api_key | ready | `livesession.list_sessions` |
| Lob | `lob` | api_key | ready | `lob.verify_us_address`, `lob.bulk_verify_us_addresses`, `lob.autocomplete_us_addresses`, `lob.verify_international_address`, `lob.bulk_verify_international_addresses` |
| Loomio | `loomio` | api_key | ready | `loomio.get_poll`, `loomio.list_polls` |
| Mail | `mail` | custom_credential | ready | `mail.list_folders`, `mail.send_email`, `mail.search_emails`, `mail.get_email`, `mail.download_attachment`, `mail.mark_email_read`, `mail.mark_email_unread`, `mail.move_email`, `mail.delete_email`, `mail.get_folder_status`, `mail.reply_email`, `mail.forward_email` |
| Mailboxlayer | `mailboxlayer` | api_key | ready | `mailboxlayer.check_email` |
| Mautic | `mautic` | custom_credential | ready | `mautic.add_contact_to_segment`, `mautic.create_contact`, `mautic.delete_contact`, `mautic.get_contact`, `mautic.list_contacts`, `mautic.list_segments`, `mautic.remove_contact_from_segment`, `mautic.update_contact` |
| McDonald's China MCP | `mcdonalds_cn_mcp` | api_key | ready | `mcdonalds_cn_mcp.call_tool`, `mcdonalds_cn_mcp.list_tools` |
| Mediastack | `mediastack` | api_key | ready | `mediastack.search_live_news`, `mediastack.search_news_sources` |
| Meituan | `meituan` | api_key | ready | `meituan.query_travel` |
| Microsoft Clarity | `microsoft_clarity` | api_key | ready | `microsoft_clarity.export_live_insights` |
| Microsoft Teams Bot | `microsoft_teams_bot` | custom_credential | ready | `microsoft_teams_bot.create_conversation`, `microsoft_teams_bot.delete_message`, `microsoft_teams_bot.list_conversation_members`, `microsoft_teams_bot.reply_to_message`, `microsoft_teams_bot.send_message`, `microsoft_teams_bot.update_message` |
| Mindbody | `mindbody` | api_key | ready | `mindbody.list_businesses` |
| Nationalize | `nationalize` | api_key | ready | `nationalize.predict_nationality`, `nationalize.predict_nationality_batch` |
| Nightfall AI | `nightfall_ai` | api_key | ready | `nightfall_ai.scan_text` |
| npm | `npm` | no_auth, api_key | ready | `npm.get_current_user`, `npm.search_packages`, `npm.get_package`, `npm.get_package_version`, `npm.get_package_download_counts`, `npm.get_package_download_trend`, `npm.get_version_download_counts`, `npm.audit_package_versions` |
| ntfy | `ntfy` | api_key | ready | `ntfy.get_account`, `ntfy.publish_message` |
| Numverify | `numverify` | api_key | ready | `numverify.list_countries`, `numverify.validate_phone_number` |
| Odoo | `odoo` | custom_credential | ready | `odoo.create`, `odoo.execute_kw`, `odoo.fields_get`, `odoo.read`, `odoo.search`, `odoo.search_count`, `odoo.search_read`, `odoo.unlink`, `odoo.write` |
| Okta | `okta` | custom_credential | ready | `okta.add_user_to_group`, `okta.create_group`, `okta.create_user`, `okta.delete_group`, `okta.delete_user`, `okta.get_group`, `okta.get_user`, `okta.lifecycle_user`, `okta.list_group_users`, `okta.list_groups`, `okta.list_users`, `okta.remove_user_from_group`, `okta.update_group`, `okta.update_user` |
| openFDA | `openfda` | no_auth, api_key | ready | `openfda.count_drug_values`, `openfda.search_drug_records` |
| OpenFootball World Cup | `openfootball_worldcup` | no_auth | ready | `openfootball_worldcup.list_groups`, `openfootball_worldcup.list_matches`, `openfootball_worldcup.list_qualification_playoffs`, `openfootball_worldcup.list_squads`, `openfootball_worldcup.list_stadiums`, `openfootball_worldcup.list_teams` |
| OpenPageRank | `openpagerank` | api_key | ready | `openpagerank.get_page_rank` |
| Orimon | `orimon` | api_key | ready | `orimon.send_message` |
| OSS Insight | `ossinsight` | no_auth | ready | `ossinsight.list_collections`, `ossinsight.list_hot_collections`, `ossinsight.list_collection_repos`, `ossinsight.rank_collection_repos_by_stars`, `ossinsight.rank_collection_repos_by_pull_requests`, `ossinsight.rank_collection_repos_by_issues`, `ossinsight.list_trending_repos`, `ossinsight.list_issue_creators`, `ossinsight.list_issue_creator_countries`, `ossinsight.list_issue_creator_organizations`, `ossinsight.get_issue_creators_history`, `ossinsight.list_pull_request_creators`, `ossinsight.list_pull_request_creator_countries`, `ossinsight.list_pull_request_creator_organizations`, `ossinsight.get_pull_request_creators_history`, `ossinsight.list_stargazer_countries`, `ossinsight.list_stargazer_organizations`, `ossinsight.get_stargazers_history` |
| OSV | `osv` | no_auth | ready | `osv.get_vulnerability`, `osv.query_vulnerabilities` |
| Ozon | `ozon` | custom_credential | ready | `ozon.get_fbs_posting`, `ozon.get_product_info`, `ozon.get_seller_info`, `ozon.list_fbs_postings`, `ozon.list_product_prices`, `ozon.list_product_stocks`, `ozon.list_products` |
| ParseHub | `parsehub` | api_key | ready | `parsehub.get_project`, `parsehub.list_projects` |
| Passcreator | `passcreator` | api_key | ready | `passcreator.list_pass_templates`, `passcreator.get_pass_template_fields`, `passcreator.create_pass`, `passcreator.list_passes` |
| PayPal | `paypal` | custom_credential | ready | `paypal.add_tracking`, `paypal.authorize_order`, `paypal.capture_authorization`, `paypal.capture_order`, `paypal.create_order`, `paypal.get_authorization`, `paypal.get_balances`, `paypal.get_capture`, `paypal.get_order`, `paypal.get_refund`, `paypal.list_transactions`, `paypal.refund_capture`, `paypal.update_tracking`, `paypal.void_authorization` |
| Photoroom | `photoroom` | api_key | ready | `photoroom.edit_product_image` |
| Pod AI | `pod_ai` | api_key | ready | `pod_ai.create_outbound_call` |
| Poper | `poper` | api_key | ready | `poper.list_popups`, `poper.list_popup_responses` |
| Postiz | `postiz` | api_key | ready | `postiz.list_integrations`, `postiz.list_posts`, `postiz.upload_from_url`, `postiz.create_post` |
| profileAPI | `profileapi` | api_key | ready | `profileapi.reverse_lookup_email`, `profileapi.reverse_lookup_phone` |
| PubMed | `pubmed` | no_auth, api_key | ready | `pubmed.convert_article_ids`, `pubmed.find_related_articles`, `pubmed.get_article`, `pubmed.get_article_references`, `pubmed.get_articles`, `pubmed.get_citing_articles`, `pubmed.match_citation`, `pubmed.search_articles` |
| Pushinator | `pushinator` | api_key | ready | `pushinator.create_channel`, `pushinator.send_notification` |
| Qdrant Cloud | `qdrant` | custom_credential | ready | `qdrant.create_collection`, `qdrant.get_collection`, `qdrant.get_point`, `qdrant.list_collections`, `qdrant.query_points`, `qdrant.scroll_points`, `qdrant.upsert_points` |
| QuickChart | `quickchart` | no_auth | ready | `quickchart.build_chart_url`, `quickchart.build_qr_url`, `quickchart.create_chart_short_url` |
| Reverse Contact | `reversecontact` | api_key | ready | `reversecontact.enrich_company`, `reversecontact.enrich_person` |
| Riveter | `riveter` | api_key | ready | `riveter.get_account`, `riveter.scrape` |
| Sage Sales Management | `sage_sales_management` | custom_credential | ready | `sage_sales_management.create_account`, `sage_sales_management.create_contact`, `sage_sales_management.create_opportunity`, `sage_sales_management.delete_account`, `sage_sales_management.delete_contact`, `sage_sales_management.delete_opportunity`, `sage_sales_management.get_account`, `sage_sales_management.get_accounts_schema`, `sage_sales_management.get_contact`, `sage_sales_management.get_contacts_schema`, `sage_sales_management.get_opportunities_schema`, `sage_sales_management.get_opportunity`, `sage_sales_management.list_accounts`, `sage_sales_management.list_contacts`, `sage_sales_management.list_opportunities`, `sage_sales_management.update_account`, `sage_sales_management.update_contact`, `sage_sales_management.update_opportunity` |
| ScanMalware | `scanmalware` | no_auth | ready | `scanmalware.submit_scan`, `scanmalware.get_scan_summary`, `scanmalware.search_scans`, `scanmalware.get_domain_scans`, `scanmalware.get_domain_dns` |
| screenshot.fyi | `screenshot_fyi` | api_key | ready | `screenshot_fyi.take_screenshot` |
| Signaturely | `signaturely` | api_key | ready | `signaturely.list_folders`, `signaturely.get_folder`, `signaturely.create_folder`, `signaturely.rename_folder` |
| Snipcart | `snipcart` | api_key | ready | `snipcart.list_orders`, `snipcart.get_order`, `snipcart.list_customers`, `snipcart.get_customer` |
| Stormglass | `stormglass_io` | api_key | ready | `stormglass_io.get_weather_point`, `stormglass_io.get_tide_extremes`, `stormglass_io.get_tide_sea_level` |
| Streak | `streak` | api_key | ready | `streak.get_current_user`, `streak.list_pipelines`, `streak.get_pipeline`, `streak.get_box` |
| Taiga | `taiga` | custom_credential | ready | `taiga.create_issue`, `taiga.create_project`, `taiga.create_task`, `taiga.create_user_story`, `taiga.get_issue`, `taiga.get_project`, `taiga.get_task`, `taiga.get_user_story`, `taiga.list_issues`, `taiga.list_projects`, `taiga.list_tasks`, `taiga.list_user_stories`, `taiga.update_issue`, `taiga.update_project`, `taiga.update_task`, `taiga.update_user_story` |
| Tailscale | `tailscale` | custom_credential | ready | `tailscale.list_devices`, `tailscale.get_device`, `tailscale.list_device_routes`, `tailscale.get_device_posture_attributes`, `tailscale.list_configuration_audit_logs`, `tailscale.get_log_streaming_status`, `tailscale.list_dns_nameservers`, `tailscale.get_dns_preferences`, `tailscale.list_dns_search_paths`, `tailscale.get_split_dns`, `tailscale.get_dns_configuration`, `tailscale.list_users`, `tailscale.get_user`, `tailscale.get_contacts`, `tailscale.get_tailnet_settings`, `tailscale.list_services`, `tailscale.get_service`, `tailscale.set_device_routes`, `tailscale.set_device_authorized`, `tailscale.set_device_name`, `tailscale.set_device_tags`, `tailscale.set_device_ip`, `tailscale.set_device_posture_attribute`, `tailscale.set_dns_nameservers`, `tailscale.set_dns_preferences`, `tailscale.set_dns_search_paths`, `tailscale.update_split_dns`, `tailscale.set_split_dns`, `tailscale.set_dns_configuration`, `tailscale.update_tailnet_settings`, `tailscale.update_service`, `tailscale.list_service_hosts`, `tailscale.get_service_device_approval`, `tailscale.update_service_device_approval`, `tailscale.batch_update_device_posture_attributes`, `tailscale.delete_device`, `tailscale.expire_device_key`, `tailscale.set_device_key_expiry`, `tailscale.delete_device_posture_attribute`, `tailscale.get_log_streaming_configuration`, `tailscale.set_log_streaming_configuration`, `tailscale.disable_log_streaming`, `tailscale.get_aws_external_id`, `tailscale.validate_aws_external_id`, `tailscale.list_keys`, `tailscale.create_key`, `tailscale.get_key`, `tailscale.delete_key`, `tailscale.update_key`, `tailscale.get_policy_file`, `tailscale.set_policy_file`, `tailscale.update_user_role`, `tailscale.approve_user`, `tailscale.suspend_user`, `tailscale.restore_user`, `tailscale.delete_user`, `tailscale.update_contact`, `tailscale.resend_contact_verification_email`, `tailscale.list_webhooks`, `tailscale.create_webhook`, `tailscale.get_webhook`, `tailscale.update_webhook`, `tailscale.delete_webhook`, `tailscale.test_webhook`, `tailscale.rotate_webhook_secret`, `tailscale.delete_service`, `tailscale.list_oauth_apps`, `tailscale.create_oauth_app`, `tailscale.get_oauth_app`, `tailscale.update_oauth_app`, `tailscale.delete_oauth_app`, `tailscale.list_device_invites`, `tailscale.get_device_invite`, `tailscale.delete_device_invite`, `tailscale.list_network_flow_logs`, `tailscale.preview_policy_rule_matches`, `tailscale.validate_policy_file`, `tailscale.list_posture_integrations`, `tailscale.create_posture_integration`, `tailscale.get_posture_integration`, `tailscale.update_posture_integration`, `tailscale.delete_posture_integration` |
| TalentHR | `talenthr` | api_key | ready | `talenthr.change_employee_role` |
| Terminus App | `terminus_app` | api_key | ready | `terminus_app.list_projects`, `terminus_app.list_conventions`, `terminus_app.get_convention`, `terminus_app.list_links`, `terminus_app.create_link` |
| The Companies API | `the_companies_api` | api_key | ready | `the_companies_api.get_company`, `the_companies_api.get_company_by_email`, `the_companies_api.get_company_by_social`, `the_companies_api.search_companies`, `the_companies_api.count_companies` |
| ThreatFox | `threatfox` | api_key | ready | `threatfox.lookup_ioc` |
| TinyURL | `tinyurl` | api_key | ready | `tinyurl.create_short_url`, `tinyurl.list_urls` |
| TPSCheck | `tpscheck` | api_key | ready | `tpscheck.get_credits`, `tpscheck.check_phone`, `tpscheck.batch_check_phones` |
| TrawlingWeb | `trawlingweb` | api_key | ready | `trawlingweb.search_news` |
| Trent | `trent` | api_key | ready | `trent.send_chat` |
| TRIGGERcmd | `triggercmd` | api_key | ready | `triggercmd.list_commands`, `triggercmd.trigger_command` |
| Twilio | `twilio` | custom_credential | ready | `twilio.create_call`, `twilio.get_account`, `twilio.get_call`, `twilio.get_message`, `twilio.list_calls`, `twilio.list_messages`, `twilio.list_usage_records`, `twilio.send_message` |
| Twitter | `twitter` | custom_credential | ready | `twitter.add_list_member`, `twitter.add_post_to_bookmarks`, `twitter.bookmarks_by_user`, `twitter.create_compliance_job`, `twitter.create_dm_conversation`, `twitter.create_list`, `twitter.creation_of_a_post`, `twitter.delete_dm`, `twitter.delete_list`, `twitter.follow_list`, `twitter.follow_user`, `twitter.followers_by_user_id`, `twitter.following_by_user_id`, `twitter.full_archive_search`, `twitter.get_compliance_job`, `twitter.get_compliance_jobs`, `twitter.get_dm_conversation_events`, `twitter.get_dm_event`, `twitter.get_list`, `twitter.get_list_followers`, `twitter.get_list_members`, `twitter.get_media_upload_status`, `twitter.get_muted_users`, `twitter.get_post_retweeters_action`, `twitter.get_post_retweets`, `twitter.get_recent_dm_events`, `twitter.get_space_by_id`, `twitter.get_space_posts`, `twitter.get_space_ticket_buyers`, `twitter.get_spaces_by_creators`, `twitter.get_spaces_by_ids`, `twitter.get_user_by_id`, `twitter.get_user_followed_lists`, `twitter.get_user_list_memberships`, `twitter.get_user_owned_lists`, `twitter.get_user_pinned_lists`, `twitter.get_users_by_ids`, `twitter.hide_replies`, `twitter.list_post_likers`, `twitter.list_posts_timeline_by_list_id`, `twitter.mute_user`, `twitter.pin_list`, `twitter.post_delete_by_post_id`, `twitter.post_lookup_by_post_id`, `twitter.post_lookup_by_post_ids`, `twitter.recent_search`, `twitter.remove_list_member`, `twitter.remove_post_from_bookmarks`, `twitter.retrieve_dm_conversation_events`, `twitter.retrieve_posts_that_quote_a_post`, `twitter.returns_post_objects_liked_by_the_provided_user_id`, `twitter.retweet_post`, `twitter.search_full_archive_counts`, `twitter.search_recent_counts`, `twitter.search_spaces`, `twitter.send_a_new_message_to_a_user`, `twitter.send_dm_to_conversation`, `twitter.unfollow_list`, `twitter.unfollow_user`, `twitter.unlike_post`, `twitter.unmute_user`, `twitter.unpin_list`, `twitter.unretweet_post`, `twitter.update_list`, `twitter.upload_large_media`, `twitter.upload_media`, `twitter.user_home_timeline_by_user_id`, `twitter.user_like_post`, `twitter.user_lookup_by_username`, `twitter.user_lookup_by_usernames`, `twitter.user_lookup_me` |
| TypeSafe AI | `typesafe_ai` | api_key | ready | `typesafe_ai.evaluate`, `typesafe_ai.list_models` |
| Unpaywall | `unpaywall` | custom_credential | ready | `unpaywall.get_doi`, `unpaywall.search_articles` |
| Upstash Redis | `upstash_redis` | custom_credential | ready | `upstash_redis.delete`, `upstash_redis.exists`, `upstash_redis.expire`, `upstash_redis.get`, `upstash_redis.scan`, `upstash_redis.set`, `upstash_redis.ttl` |
| URLhaus | `urlhaus` | api_key | ready | `urlhaus.lookup_url` |
| Valyu | `valyu` | api_key | ready | `valyu.search` |
| Veriphone | `veriphone` | api_key | ready | `veriphone.get_credits`, `veriphone.verify_phone_number` |
| Voicemaker | `voicemaker` | api_key | ready | `voicemaker.generate_tts`, `voicemaker.list_voices` |
| Vonage | `vonage` | custom_credential | ready | `vonage.get_balance`, `vonage.get_sms_record`, `vonage.list_sms_records`, `vonage.send_sms` |
| Walmart Marketplace | `walmart_marketplace` | custom_credential | ready | `walmart_marketplace.get_inventory`, `walmart_marketplace.get_item`, `walmart_marketplace.get_order`, `walmart_marketplace.list_items`, `walmart_marketplace.list_orders`, `walmart_marketplace.update_inventory` |
| Webvizio | `webvizio` | api_key | ready | `webvizio.create_rest_hook_subscription`, `webvizio.delete_rest_hook_subscription` |
| Jam | `wejam_ai` | api_key | ready | `wejam_ai.export_data` |
| WhatsAble | `whatsable` | api_key | ready | `whatsable.send_message` |
| WHO Global Health Observatory | `who_gho` | no_auth | ready | `who_gho.get_indicator_data`, `who_gho.list_dimension_values`, `who_gho.list_dimensions`, `who_gho.search_indicators` |
| Writer | `writer` | api_key | ready | `writer.create_chat_completion`, `writer.list_models` |
| wttr.in | `wttr_in` | no_auth | ready | `wttr_in.get_weather` |
| Youzan | `youzan` | custom_credential | ready | `youzan.get_item`, `youzan.get_order`, `youzan.get_order_logistics`, `youzan.get_refund`, `youzan.get_shop`, `youzan.list_inventory_items`, `youzan.list_onsale_items`, `youzan.list_orders`, `youzan.list_refunds` |
| Zenscrape | `zenscrape` | api_key | ready | `zenscrape.fetch_url` |
| Zyte API | `zyte_api` | api_key | ready | `zyte_api.fetch_browser_html`, `zyte_api.extract_product`, `zyte_api.extract_article`, `zyte_api.extract_page_content` |

## Imported catalog assets

Metadata imported from the original generated catalog is private until a Go
executor, feature test and output comparison exist. These assets are not
callable and do not appear in the public catalog.

| Provider | Service | Auth | Status | Actions |
|---|---|---|---|---|

## Blocked providers

These providers cannot be verified yet and are absent from the catalog.

| Provider | Service | Auth | Status | Actions |
|---|---|---|---|---|
| DocSend to PDF | `docsend_2_pdf` | no_auth | blocked | file transit / PDF bytes: needs a file-path testing strategy |
| ImageTranslate.AI | `imagetranslate_ai` | api_key | blocked | binary PNG output / transit storage: the executor needs file-transit service injection, which the provider executor contract does not provide |

## Rules

- A provider becomes ready only when its executor is migrated and covered
  by a feature test. Catalog entries without executors are not listed.
- Mark a provider ready by moving its row into the table above with Status
  `ready`. `providers:readiness` cross-checks this document, the public
  catalog and imported metadata; a disagreeing row fails the check.
- `catalog:import --file <apps/service.json>` validates one generated metadata
  file; without `--file` it validates every embedded asset. Importing metadata
  never attaches an executor or changes readiness.
- `providers:readiness` reports the public provider count, imported asset count
  and ready imported count. Run both commands before declaring a batch ready.
- Removing or renaming a ready provider is a breaking change: it needs a
  new API major version running in parallel (ADR-0006), never a silent
  deletion from /v1.
- Migration batches and their comparison against the original TypeScript
  executors are tracked in the catalog-import backlog.
