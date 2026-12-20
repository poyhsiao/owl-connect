# Provider Readiness

Authority for which providers are callable in Owl Connect (ADR-0004).
Only **ready** providers appear in the catalog and accept executions;
anything else is absent — indistinguishable from nonexistent.

| Provider | Service | Auth | Status | Actions |
|---|---|---|---|---|
| 範例 Provider | `example` | no_auth | ready | `example.echo` |

## Imported catalog assets

Metadata imported from the original generated catalog is private until a Go
executor, feature test and output comparison exist. These assets are not
callable and do not appear in the public catalog.

| Provider | Service | Auth | Status | Actions |
|---|---|---|---|---|
| Alt Text Generator AI | `alt_text_generator_ai` | api_key | metadata only | `alt_text_generator_ai.generate_alt_text` |
| QuickChart | `quickchart` | api_key | metadata only (2 actions migrated, pending tests) | `quickchart.build_chart_url`, `quickchart.build_qr_url`, `quickchart.create_chart_short_url` |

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
