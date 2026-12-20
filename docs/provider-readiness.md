# Provider Readiness

Authority for which providers are callable in Owl Connect (ADR-0004).
Only **ready** providers appear in the catalog and accept executions;
anything else is absent — indistinguishable from nonexistent.

| Provider | Service | Auth | Status | Actions |
|---|---|---|---|---|
| 範例 Provider | `example` | no_auth | ready | `example.echo` |
| Mail | `mail` | custom_credential | ready | `mail.list_folders`, `mail.send_email`, `mail.search_emails`, `mail.get_email`, `mail.download_attachment`, `mail.mark_email_read`, `mail.mark_email_unread`, `mail.move_email`, `mail.delete_email`, `mail.get_folder_status`, `mail.reply_email`, `mail.forward_email` |
| AllRatesToday | `allratestoday` | no_auth | ready | `allratestoday.convert`, `allratestoday.get_latest_rates` |
| AppleDB | `appledb` | no_auth | ready | `appledb.get_device`, `appledb.get_os_build`, `appledb.search_devices`, `appledb.search_os_builds` |
| arXiv | `arxiv` | no_auth | ready | `arxiv.get_paper`, `arxiv.get_papers`, `arxiv.list_recent_papers`, `arxiv.search_by_abstract`, `arxiv.search_by_all_fields`, `arxiv.search_by_author`, `arxiv.search_by_title`, `arxiv.search_papers` |
| bioRxiv and medRxiv | `biorxiv_medrxiv` | no_auth | ready | `biorxiv_medrxiv.get_content_statistics`, `biorxiv_medrxiv.get_preprint`, `biorxiv_medrxiv.get_usage_statistics`, `biorxiv_medrxiv.list_preprints`, `biorxiv_medrxiv.list_published_articles`, `biorxiv_medrxiv.list_publisher_articles` |
| ClinicalTrials.gov | `clinicaltrials_gov` | no_auth | ready | `clinicaltrials_gov.get_api_version`, `clinicaltrials_gov.get_field_value_statistics`, `clinicaltrials_gov.get_list_field_size_statistics`, `clinicaltrials_gov.get_registry_size_statistics`, `clinicaltrials_gov.get_studies_by_nct_ids`, `clinicaltrials_gov.get_study`, `clinicaltrials_gov.get_study_documents`, `clinicaltrials_gov.get_study_eligibility`, `clinicaltrials_gov.get_study_locations`, `clinicaltrials_gov.get_study_metadata`, `clinicaltrials_gov.get_study_results`, `clinicaltrials_gov.list_enums`, `clinicaltrials_gov.list_search_areas`, `clinicaltrials_gov.search_studies` |
| crt.sh | `crtsh` | no_auth | ready | `crtsh.search_certificates` |
| DataCite | `datacite` | no_auth, api_key | ready | `datacite.get_doi`, `datacite.list_dois` |
| DealNews | `dealnews` | no_auth | ready | `dealnews.list_blog_posts`, `dealnews.list_category_deals`, `dealnews.list_editors_choice_deals`, `dealnews.list_latest_deals`, `dealnews.list_popular_deals` |
| FundzWatch | `fundzwatch` | no_auth, api_key | ready | `fundzwatch.add_to_watchlist`, `fundzwatch.get_benefit_plans`, `fundzwatch.get_brokers`, `fundzwatch.get_events`, `fundzwatch.get_funded_and_hiring`, `fundzwatch.get_lenders`, `fundzwatch.get_market_brief`, `fundzwatch.get_market_pulse`, `fundzwatch.get_money_in_motion`, `fundzwatch.get_renewal_radar`, `fundzwatch.get_scored_leads`, `fundzwatch.get_stacked_borrowers`, `fundzwatch.get_usage`, `fundzwatch.get_watchlist`, `fundzwatch.get_watchlist_events` |
| FXMacroData | `fxmacrodata` | no_auth, api_key | ready | `fxmacrodata.get_announcements`, `fxmacrodata.get_latest_announcements`, `fxmacrodata.get_release_calendar`, `fxmacrodata.get_data_catalogue`, `fxmacrodata.get_forex`, `fxmacrodata.get_cot` |
| GreyNoise | `greynoise` | no_auth | ready | `greynoise.lookup_ip` |
| Hacker News | `hackernews` | no_auth | ready | `hackernews.get_ask_stories`, `hackernews.get_best_stories`, `hackernews.get_item`, `hackernews.get_item_with_id`, `hackernews.get_job_stories`, `hackernews.get_latest_posts`, `hackernews.get_max_item_id`, `hackernews.get_new_stories`, `hackernews.get_show_stories`, `hackernews.get_top_stories`, `hackernews.get_updates`, `hackernews.get_user`, `hackernews.get_user_by_username`, `hackernews.search_posts` |
| Indiegogo | `indiegogo` | no_auth | ready | `indiegogo.get_creator`, `indiegogo.get_crowdfunding_project`, `indiegogo.list_active_crowdfunding_projects` |
| iTunes Search | `itunes_search` | no_auth | ready | `itunes_search.lookup_store`, `itunes_search.search_store` |
| Keenable | `keenable` | no_auth, api_key | ready | `keenable.fetch`, `keenable.search` |
| Lacuna | `lacuna` | no_auth | ready | `lacuna.search`, `lacuna.get_paper`, `lacuna.get_direction`, `lacuna.get_direction_papers`, `lacuna.get_author_context`, `lacuna.get_hypothesis` |
| Linux DO | `linux_do` | no_auth | ready | `linux_do.list_badge_grants`, `linux_do.list_category_tag_topics`, `linux_do.list_category_topics`, `linux_do.list_group_mentions`, `linux_do.list_group_posts`, `linux_do.list_hot_topics`, `linux_do.list_latest_posts`, `linux_do.list_latest_topics`, `linux_do.list_tag_topics`, `linux_do.list_top_topics`, `linux_do.list_topic_posts`, `linux_do.list_user_posts`, `linux_do.list_user_topics` |
| npm | `npm` | no_auth, api_key | ready | `npm.get_current_user`, `npm.search_packages`, `npm.get_package`, `npm.get_package_version`, `npm.get_package_download_counts`, `npm.get_package_download_trend`, `npm.get_version_download_counts`, `npm.audit_package_versions` |
| openFDA | `openfda` | no_auth, api_key | ready | `openfda.count_drug_values`, `openfda.search_drug_records` |
| OpenFootball World Cup | `openfootball_worldcup` | no_auth | ready | `openfootball_worldcup.list_groups`, `openfootball_worldcup.list_matches`, `openfootball_worldcup.list_qualification_playoffs`, `openfootball_worldcup.list_squads`, `openfootball_worldcup.list_stadiums`, `openfootball_worldcup.list_teams` |
| OSS Insight | `ossinsight` | no_auth | ready | `ossinsight.list_collections`, `ossinsight.list_hot_collections`, `ossinsight.list_collection_repos`, `ossinsight.rank_collection_repos_by_stars`, `ossinsight.rank_collection_repos_by_pull_requests`, `ossinsight.rank_collection_repos_by_issues`, `ossinsight.list_trending_repos`, `ossinsight.list_issue_creators`, `ossinsight.list_issue_creator_countries`, `ossinsight.list_issue_creator_organizations`, `ossinsight.get_issue_creators_history`, `ossinsight.list_pull_request_creators`, `ossinsight.list_pull_request_creator_countries`, `ossinsight.list_pull_request_creator_organizations`, `ossinsight.get_pull_request_creators_history`, `ossinsight.list_stargazer_countries`, `ossinsight.list_stargazer_organizations`, `ossinsight.get_stargazers_history` |
| OSV | `osv` | no_auth | ready | `osv.get_vulnerability`, `osv.query_vulnerabilities` |
| PubMed | `pubmed` | no_auth, api_key | ready | `pubmed.convert_article_ids`, `pubmed.find_related_articles`, `pubmed.get_article`, `pubmed.get_article_references`, `pubmed.get_articles`, `pubmed.get_citing_articles`, `pubmed.match_citation`, `pubmed.search_articles` |
| QuickChart | `quickchart` | no_auth | ready | `quickchart.build_chart_url`, `quickchart.build_qr_url`, `quickchart.create_chart_short_url` |
| ScanMalware | `scanmalware` | no_auth | ready | `scanmalware.submit_scan`, `scanmalware.get_scan_summary`, `scanmalware.search_scans`, `scanmalware.get_domain_scans`, `scanmalware.get_domain_dns` |
| WHO Global Health Observatory | `who_gho` | no_auth | ready | `who_gho.get_indicator_data`, `who_gho.list_dimension_values`, `who_gho.list_dimensions`, `who_gho.search_indicators` |
| wttr.in | `wttr_in` | no_auth | ready | `wttr_in.get_weather` |

## Imported catalog assets

Metadata imported from the original generated catalog is private until a Go
executor, feature test and output comparison exist. These assets are not
callable and do not appear in the public catalog.

| Provider | Service | Auth | Status | Actions |
|---|---|---|---|---|
| Alt Text Generator AI | `alt_text_generator_ai` | api_key | metadata only | `alt_text_generator_ai.generate_alt_text` |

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
