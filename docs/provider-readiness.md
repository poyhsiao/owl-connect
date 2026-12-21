# Provider Readiness

Authority for which providers are callable in Owl Connect (ADR-0004).
Only **ready** providers appear in the catalog and accept executions;
anything else is absent — indistinguishable from nonexistent.

| Provider | Service | Auth | Status | Actions |
|---|---|---|---|---|
| 範例 Provider | `example` | no_auth | ready | `example.echo` |
| Mail | `mail` | custom_credential | ready | `mail.list_folders`, `mail.send_email`, `mail.search_emails`, `mail.get_email`, `mail.download_attachment`, `mail.mark_email_read`, `mail.mark_email_unread`, `mail.move_email`, `mail.delete_email`, `mail.get_folder_status`, `mail.reply_email`, `mail.forward_email` |
| Abstract | `abstract` | api_key | ready | `abstract.validate_email` |
| AbuseIPDB | `abuseipdb` | api_key | ready | `abuseipdb.blacklist`, `abuseipdb.check_block`, `abuseipdb.check_ip`, `abuseipdb.get_reports` |
| AccuWeather | `accuweather` | api_key | ready | `accuweather.get_current_conditions`, `accuweather.get_daily_forecast`, `accuweather.get_hourly_forecast`, `accuweather.get_location_by_geoposition`, `accuweather.search_locations` |
| AeroLeads | `aeroleads` | api_key | ready | `aeroleads.get_details_from_linkedin_url` |
| AllRatesToday | `allratestoday` | no_auth | ready | `allratestoday.convert`, `allratestoday.get_latest_rates` |
| Alt Text Generator AI | `alt_text_generator_ai` | api_key | ready | `alt_text_generator_ai.generate_alt_text` |
| API2PDF | `api2pdf` | api_key | ready | `api2pdf.markdown_to_pdf` |
| AppleDB | `appledb` | no_auth | ready | `appledb.get_device`, `appledb.get_os_build`, `appledb.search_devices`, `appledb.search_os_builds` |
| arXiv | `arxiv` | no_auth | ready | `arxiv.get_paper`, `arxiv.get_papers`, `arxiv.list_recent_papers`, `arxiv.search_by_abstract`, `arxiv.search_by_all_fields`, `arxiv.search_by_author`, `arxiv.search_by_title`, `arxiv.search_papers` |
| bioRxiv and medRxiv | `biorxiv_medrxiv` | no_auth | ready | `biorxiv_medrxiv.get_content_statistics`, `biorxiv_medrxiv.get_preprint`, `biorxiv_medrxiv.get_usage_statistics`, `biorxiv_medrxiv.list_preprints`, `biorxiv_medrxiv.list_published_articles`, `biorxiv_medrxiv.list_publisher_articles` |
| ChartMogul | `chartmogul` | api_key | ready | `chartmogul.get_account`, `chartmogul.get_customer`, `chartmogul.list_contacts`, `chartmogul.list_customers`, `chartmogul.list_sources` |
| ClinicalTrials.gov | `clinicaltrials_gov` | no_auth | ready | `clinicaltrials_gov.get_api_version`, `clinicaltrials_gov.get_field_value_statistics`, `clinicaltrials_gov.get_list_field_size_statistics`, `clinicaltrials_gov.get_registry_size_statistics`, `clinicaltrials_gov.get_studies_by_nct_ids`, `clinicaltrials_gov.get_study`, `clinicaltrials_gov.get_study_documents`, `clinicaltrials_gov.get_study_eligibility`, `clinicaltrials_gov.get_study_locations`, `clinicaltrials_gov.get_study_metadata`, `clinicaltrials_gov.get_study_results`, `clinicaltrials_gov.list_enums`, `clinicaltrials_gov.list_search_areas`, `clinicaltrials_gov.search_studies` |
| Collegiate Dictionary | `collegiate` | api_key | ready | `collegiate.lookup_word` |
| Crossref | `crossref` | no_auth, api_key | ready | `crossref.get_work`, `crossref.get_work_agency`, `crossref.list_works`, `crossref.match_reference`, `crossref.list_changed_works`, `crossref.list_scoped_works`, `crossref.get_resource`, `crossref.list_resources`, `crossref.export_work_citation`, `crossref.list_citation_styles`, `crossref.list_citation_locales` |
| crt.sh | `crtsh` | no_auth | ready | `crtsh.search_certificates` |
| Cuttly | `cutt_ly` | api_key | ready | `cutt_ly.get_link_analytics`, `cutt_ly.shorten_url` |
| DataCite | `datacite` | no_auth, api_key | ready | `datacite.get_doi`, `datacite.list_dois` |
| DealNews | `dealnews` | no_auth | ready | `dealnews.list_blog_posts`, `dealnews.list_category_deals`, `dealnews.list_editors_choice_deals`, `dealnews.list_latest_deals`, `dealnews.list_popular_deals` |
| DeFiLlama | `defillama` | no_auth, api_key | ready | `defillama.get_bridges_bridge_by_id`, `defillama.get_bridges_bridgedaystats_by_timestamp_by_chain`, `defillama.get_bridges_bridges`, `defillama.get_bridges_bridgevolume_by_chain`, `defillama.get_bridges_transactions_by_id`, `defillama.get_categories`, `defillama.get_chain_assets`, `defillama.get_coins_batch_historical`, `defillama.get_coins_block_by_chain_by_timestamp`, `defillama.get_coins_chart_by_coins`, `defillama.get_coins_percentage_by_coins`, `defillama.get_coins_prices_current_by_coins`, `defillama.get_coins_prices_first_by_coins`, `defillama.get_coins_prices_historical_by_timestamp_by_coins`, `defillama.get_dat_institutions`, `defillama.get_dat_institutions_by_symbol`, `defillama.get_emission_by_protocol`, `defillama.get_emissions`, `defillama.get_entities`, `defillama.get_equities_v1_companies_list`, `defillama.get_equities_v1_dimensions`, `defillama.get_equities_v1_earnings_calendar`, `defillama.get_equities_v1_filings`, `defillama.get_equities_v1_industries`, `defillama.get_equities_v1_ohlcv`, `defillama.get_equities_v1_onchain`, `defillama.get_equities_v1_price_history`, `defillama.get_equities_v1_sector`, `defillama.get_equities_v1_sectors`, `defillama.get_equities_v1_sectors_overview`, `defillama.get_equities_v1_statements`, `defillama.get_equities_v1_summary`, `defillama.get_etfs_flows`, `defillama.get_etfs_snapshot`, `defillama.get_fdv_performance_by_period`, `defillama.get_forks`, `defillama.get_hacks`, `defillama.get_historical_liquidity_by_token`, `defillama.get_inflows_by_protocol_by_timestamp`, `defillama.get_lst_rates`, `defillama.get_oracles`, `defillama.get_overview_derivatives`, `defillama.get_overview_dexs`, `defillama.get_overview_dexs_by_chain`, `defillama.get_overview_fees`, `defillama.get_overview_fees_by_chain`, `defillama.get_overview_open_interest`, `defillama.get_overview_options`, `defillama.get_overview_options_by_chain`, `defillama.get_perp_funding_rates`, `defillama.get_pre_ipo_v1_companies_list`, `defillama.get_pre_ipo_v1_integrations`, `defillama.get_pre_ipo_v1_raises`, `defillama.get_pre_ipo_v1_summary`, `defillama.get_pre_ipo_v1_valuations`, `defillama.get_protocol_by_protocol`, `defillama.get_protocols`, `defillama.get_raises`, `defillama.get_rwa_chain_by_chain`, `defillama.get_rwa_chart_chain_breakdown`, `defillama.get_rwa_chart_chain_by_chain`, `defillama.get_rwa_current`, `defillama.get_rwa_list`, `defillama.get_rwa_stats`, `defillama.get_stablecoins_stablecoin_by_asset`, `defillama.get_stablecoins_stablecoinchains`, `defillama.get_stablecoins_stablecoincharts_all`, `defillama.get_stablecoins_stablecoincharts_by_chain`, `defillama.get_stablecoins_stablecoindominance_by_chain`, `defillama.get_stablecoins_stablecoinprices`, `defillama.get_stablecoins_stablecoins`, `defillama.get_summary_derivatives_by_protocol`, `defillama.get_summary_dexs_by_protocol`, `defillama.get_summary_fees_by_protocol`, `defillama.get_summary_options_by_protocol`, `defillama.get_token_protocols_by_symbol`, `defillama.get_treasuries`, `defillama.get_tvl_by_protocol`, `defillama.get_usage`, `defillama.get_v2_chains`, `defillama.get_v2_chart_by_metric`, `defillama.get_v2_chart_by_metric_category_by_category`, `defillama.get_v2_chart_by_metric_category_by_category_chain_breakdown`, `defillama.get_v2_chart_by_metric_category_by_category_chain_by_chain`, `defillama.get_v2_chart_by_metric_category_by_category_chain_by_chain_protocol_breakdown`, `defillama.get_v2_chart_by_metric_category_by_category_protocol_breakdown`, `defillama.get_v2_chart_by_metric_chain_breakdown`, `defillama.get_v2_chart_by_metric_chain_by_chain`, `defillama.get_v2_chart_by_metric_chain_by_chain_protocol_breakdown`, `defillama.get_v2_chart_by_metric_protocol_breakdown`, `defillama.get_v2_chart_by_metric_protocol_by_protocol`, `defillama.get_v2_chart_by_metric_protocol_by_protocol_chain_breakdown`, `defillama.get_v2_chart_by_metric_protocol_by_protocol_label_breakdown`, `defillama.get_v2_chart_by_metric_protocol_by_protocol_version_breakdown`, `defillama.get_v2_chart_fork_protocol_breakdown`, `defillama.get_v2_chart_fork_protocol_by_protocol`, `defillama.get_v2_chart_oracle`, `defillama.get_v2_chart_oracle_chain_breakdown`, `defillama.get_v2_chart_oracle_chain_by_chain`, `defillama.get_v2_chart_oracle_chain_by_chain_protocol_breakdown`, `defillama.get_v2_chart_oracle_protocol_breakdown`, `defillama.get_v2_chart_oracle_protocol_by_protocol`, `defillama.get_v2_chart_oracle_protocol_by_protocol_chain_breakdown`, `defillama.get_v2_chart_treasury_protocol_by_protocol`, `defillama.get_v2_chart_treasury_protocol_by_protocol_chain_breakdown`, `defillama.get_v2_chart_treasury_protocol_by_protocol_token_breakdown`, `defillama.get_v2_chart_tvl_protocol_by_protocol`, `defillama.get_v2_chart_tvl_protocol_by_protocol_chain_breakdown`, `defillama.get_v2_chart_tvl_protocol_by_protocol_token_breakdown`, `defillama.get_v2_historical_chain_tvl`, `defillama.get_v2_historical_chain_tvl_by_chain`, `defillama.get_v2_metrics_by_metric`, `defillama.get_v2_metrics_by_metric_category_by_category`, `defillama.get_v2_metrics_by_metric_category_by_category_chain_by_chain`, `defillama.get_v2_metrics_by_metric_chain_by_chain`, `defillama.get_v2_metrics_by_metric_protocol_by_protocol`, `defillama.get_v2_metrics_financial_statement_protocol_by_protocol`, `defillama.get_v2_metrics_fork`, `defillama.get_v2_metrics_oracle`, `defillama.get_v2_metrics_treasury_protocol_by_protocol`, `defillama.get_v2_metrics_tvl_protocol_by_protocol`, `defillama.get_yields_v1_chart_by_pool`, `defillama.get_yields_v1_chart_lend_borrow_by_pool`, `defillama.get_yields_v1_pools`, `defillama.get_yields_v1_pools_borrow`, `defillama.get_yields_v2_borrow_markets`, `defillama.get_yields_v2_borrow_markets_by_id_history`, `defillama.get_yields_v2_borrow_routes`, `defillama.get_yields_v2_earn`, `defillama.get_yields_v2_earn_by_id_history`, `defillama.get_yields_v2_earn_query`, `defillama.get_yields_v2_earn_verified`, `defillama.get_yields_v2_earn_verified_by_id`, `defillama.get_yields_v2_earn_verified_by_id_history`, `defillama.get_yields_v2_loops` |
| Diffbot | `diffbot` | api_key | ready | `diffbot.extract_article` |
| Europe PMC | `europe_pmc` | no_auth | ready | `europe_pmc.search_publications`, `europe_pmc.get_publication`, `europe_pmc.get_references`, `europe_pmc.get_citations`, `europe_pmc.get_data_links`, `europe_pmc.get_full_text_xml`, `europe_pmc.get_evaluations`, `europe_pmc.check_article_status`, `europe_pmc.get_annotations_by_articles`, `europe_pmc.search_annotations_by_entity`, `europe_pmc.search_annotations_by_relationship`, `europe_pmc.search_annotations_by_provider`, `europe_pmc.search_annotations_by_section_or_type`, `europe_pmc.search_grants` |
| FundzWatch | `fundzwatch` | no_auth, api_key | ready | `fundzwatch.add_to_watchlist`, `fundzwatch.get_benefit_plans`, `fundzwatch.get_brokers`, `fundzwatch.get_events`, `fundzwatch.get_funded_and_hiring`, `fundzwatch.get_lenders`, `fundzwatch.get_market_brief`, `fundzwatch.get_market_pulse`, `fundzwatch.get_money_in_motion`, `fundzwatch.get_renewal_radar`, `fundzwatch.get_scored_leads`, `fundzwatch.get_stacked_borrowers`, `fundzwatch.get_usage`, `fundzwatch.get_watchlist`, `fundzwatch.get_watchlist_events` |
| FXMacroData | `fxmacrodata` | no_auth, api_key | ready | `fxmacrodata.get_announcements`, `fxmacrodata.get_latest_announcements`, `fxmacrodata.get_release_calendar`, `fxmacrodata.get_data_catalogue`, `fxmacrodata.get_forex`, `fxmacrodata.get_cot` |
| Genderize | `genderize` | api_key | ready | `genderize.predict_gender`, `genderize.predict_gender_batch` |
| Geokeo | `geokeo` | api_key | ready | `geokeo.geocode_forward`, `geokeo.geocode_reverse` |
| Google Address Validation | `google_address_validation` | api_key | ready | `google_address_validation.provide_validation_feedback`, `google_address_validation.validate_address` |
| GreyNoise | `greynoise` | no_auth | ready | `greynoise.lookup_ip` |
| Hacker News | `hackernews` | no_auth | ready | `hackernews.get_ask_stories`, `hackernews.get_best_stories`, `hackernews.get_item`, `hackernews.get_item_with_id`, `hackernews.get_job_stories`, `hackernews.get_latest_posts`, `hackernews.get_max_item_id`, `hackernews.get_new_stories`, `hackernews.get_show_stories`, `hackernews.get_top_stories`, `hackernews.get_updates`, `hackernews.get_user`, `hackernews.get_user_by_username`, `hackernews.search_posts` |
| HelloLeads | `helloleads` | api_key | ready | `helloleads.get_web_form_definition`, `helloleads.submit_web_form` |
| Indiegogo | `indiegogo` | no_auth | ready | `indiegogo.get_creator`, `indiegogo.get_crowdfunding_project`, `indiegogo.list_active_crowdfunding_projects` |
| IP2Proxy | `ip2proxy` | api_key | ready | `ip2proxy.lookup_ip` |
| IP2WHOIS | `ip2whois` | api_key | ready | `ip2whois.lookup_domain`, `ip2whois.lookup_hosted_domains` |
| iTunes Search | `itunes_search` | no_auth | ready | `itunes_search.lookup_store`, `itunes_search.search_store` |
| Keenable | `keenable` | no_auth, api_key | ready | `keenable.fetch`, `keenable.search` |
| Kickbox | `kickbox` | api_key | ready | `kickbox.check_disposable_email`, `kickbox.verify_email` |
| Lacuna | `lacuna` | no_auth | ready | `lacuna.search`, `lacuna.get_paper`, `lacuna.get_direction`, `lacuna.get_direction_papers`, `lacuna.get_author_context`, `lacuna.get_hypothesis` |
| Linux DO | `linux_do` | no_auth | ready | `linux_do.list_badge_grants`, `linux_do.list_category_tag_topics`, `linux_do.list_category_topics`, `linux_do.list_group_mentions`, `linux_do.list_group_posts`, `linux_do.list_hot_topics`, `linux_do.list_latest_posts`, `linux_do.list_latest_topics`, `linux_do.list_tag_topics`, `linux_do.list_top_topics`, `linux_do.list_topic_posts`, `linux_do.list_user_posts`, `linux_do.list_user_topics` |
| Loomio | `loomio` | api_key | ready | `loomio.get_poll`, `loomio.list_polls` |
| Mailboxlayer | `mailboxlayer` | api_key | ready | `mailboxlayer.check_email` |
| Mediastack | `mediastack` | api_key | ready | `mediastack.search_live_news`, `mediastack.search_news_sources` |
| Nationalize | `nationalize` | api_key | ready | `nationalize.predict_nationality`, `nationalize.predict_nationality_batch` |
| npm | `npm` | no_auth, api_key | ready | `npm.get_current_user`, `npm.search_packages`, `npm.get_package`, `npm.get_package_version`, `npm.get_package_download_counts`, `npm.get_package_download_trend`, `npm.get_version_download_counts`, `npm.audit_package_versions` |
| Numverify | `numverify` | api_key | ready | `numverify.list_countries`, `numverify.validate_phone_number` |
| openFDA | `openfda` | no_auth, api_key | ready | `openfda.count_drug_values`, `openfda.search_drug_records` |
| OpenFootball World Cup | `openfootball_worldcup` | no_auth | ready | `openfootball_worldcup.list_groups`, `openfootball_worldcup.list_matches`, `openfootball_worldcup.list_qualification_playoffs`, `openfootball_worldcup.list_squads`, `openfootball_worldcup.list_stadiums`, `openfootball_worldcup.list_teams` |
| OSS Insight | `ossinsight` | no_auth | ready | `ossinsight.list_collections`, `ossinsight.list_hot_collections`, `ossinsight.list_collection_repos`, `ossinsight.rank_collection_repos_by_stars`, `ossinsight.rank_collection_repos_by_pull_requests`, `ossinsight.rank_collection_repos_by_issues`, `ossinsight.list_trending_repos`, `ossinsight.list_issue_creators`, `ossinsight.list_issue_creator_countries`, `ossinsight.list_issue_creator_organizations`, `ossinsight.get_issue_creators_history`, `ossinsight.list_pull_request_creators`, `ossinsight.list_pull_request_creator_countries`, `ossinsight.list_pull_request_creator_organizations`, `ossinsight.get_pull_request_creators_history`, `ossinsight.list_stargazer_countries`, `ossinsight.list_stargazer_organizations`, `ossinsight.get_stargazers_history` |
| OSV | `osv` | no_auth | ready | `osv.get_vulnerability`, `osv.query_vulnerabilities` |
| ParseHub | `parsehub` | api_key | ready | `parsehub.get_project`, `parsehub.list_projects` |
| PubMed | `pubmed` | no_auth, api_key | ready | `pubmed.convert_article_ids`, `pubmed.find_related_articles`, `pubmed.get_article`, `pubmed.get_article_references`, `pubmed.get_articles`, `pubmed.get_citing_articles`, `pubmed.match_citation`, `pubmed.search_articles` |
| QuickChart | `quickchart` | no_auth | ready | `quickchart.build_chart_url`, `quickchart.build_qr_url`, `quickchart.create_chart_short_url` |
| ScanMalware | `scanmalware` | no_auth | ready | `scanmalware.submit_scan`, `scanmalware.get_scan_summary`, `scanmalware.search_scans`, `scanmalware.get_domain_scans`, `scanmalware.get_domain_dns` |
| screenshot.fyi | `screenshot_fyi` | api_key | ready | `screenshot_fyi.take_screenshot` |
| TrawlingWeb | `trawlingweb` | api_key | ready | `trawlingweb.search_news` |
| WHO Global Health Observatory | `who_gho` | no_auth | ready | `who_gho.get_indicator_data`, `who_gho.list_dimension_values`, `who_gho.list_dimensions`, `who_gho.search_indicators` |
| wttr.in | `wttr_in` | no_auth | ready | `wttr_in.get_weather` |
| Zenscrape | `zenscrape` | api_key | ready | `zenscrape.fetch_url` |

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
