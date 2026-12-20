# Provider Readiness

Authority for which providers are callable in Owl Connect (ADR-0004).
Only **ready** providers appear in the catalog and accept executions;
anything else is absent — indistinguishable from nonexistent.

| Provider | Service | Auth | Status | Actions |
|---|---|---|---|---|
| 範例 Provider | `example` | no_auth | ready | `example.echo` |
| Mail | `mail` | custom_credential | ready | `mail.list_folders`, `mail.send_email`, `mail.search_emails`, `mail.get_email`, `mail.download_attachment`, `mail.mark_email_read`, `mail.mark_email_unread`, `mail.move_email`, `mail.delete_email`, `mail.get_folder_status`, `mail.reply_email`, `mail.forward_email` |
| AllRatesToday | `allratestoday` | no_auth | ready | `allratestoday.convert`, `allratestoday.get_latest_rates` |
| arXiv | `arxiv` | no_auth | ready | `arxiv.get_paper`, `arxiv.get_papers`, `arxiv.list_recent_papers`, `arxiv.search_by_abstract`, `arxiv.search_by_all_fields`, `arxiv.search_by_author`, `arxiv.search_by_title`, `arxiv.search_papers` |
| crt.sh | `crtsh` | no_auth | ready | `crtsh.search_certificates` |
| GreyNoise | `greynoise` | no_auth | ready | `greynoise.lookup_ip` |
| Indiegogo | `indiegogo` | no_auth | ready | `indiegogo.get_creator`, `indiegogo.get_crowdfunding_project`, `indiegogo.list_active_crowdfunding_projects` |
| iTunes Search | `itunes_search` | no_auth | ready | `itunes_search.lookup_store`, `itunes_search.search_store` |
| Linux DO | `linux_do` | no_auth | ready | `linux_do.list_badge_grants`, `linux_do.list_category_tag_topics`, `linux_do.list_category_topics`, `linux_do.list_group_mentions`, `linux_do.list_group_posts`, `linux_do.list_hot_topics`, `linux_do.list_latest_posts`, `linux_do.list_latest_topics`, `linux_do.list_tag_topics`, `linux_do.list_top_topics`, `linux_do.list_topic_posts`, `linux_do.list_user_posts`, `linux_do.list_user_topics` |
| OSV | `osv` | no_auth | ready | `osv.get_vulnerability`, `osv.query_vulnerabilities` |
| QuickChart | `quickchart` | no_auth | ready | `quickchart.build_chart_url`, `quickchart.build_qr_url`, `quickchart.create_chart_short_url` |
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
