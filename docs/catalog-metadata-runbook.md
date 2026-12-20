# Single-Provider Catalog Metadata Runbook

How to generate one provider's `services/catalog/<service>.json` from
`_reference` and validate it with `go run . catalog:import --file`.

Metadata only: this does **not** add a Go executor, attach credentials, make a
provider visible in `/v1`, or change `docs/provider-readiness.md`. Publishing a
provider still needs the executor migration, feature test, and readiness row in
a separate change.

## Prerequisites

- `_reference` resolves to the read-only reference checkout with
  `src/providers/<service>/`, `scripts/generate-catalog.ts`, and `package.json`.
- `node_modules` containing `oxfmt` is available in `_reference/node_modules`,
  the reference checkout's parent, or the repo root (`npm ci` provides it).
- Node runs TypeScript directly (`node scripts/generate-catalog.ts`; tested with
  Node 26).
- Go toolchain and app dependencies are available for `go run . catalog:import`.

The script copies `_reference/{src,scripts,package.json}` into a temp directory,
symlinks `node_modules`, runs the upstream catalog generator there, copies the
single generated `catalog/apps/<service>.json` to the requested output path, and
removes the temp directory on exit. It never writes `_reference` and does not
write `services/catalog` unless that is the output path you pass.

## Steps

1. Choose the provider's `service` id (the directory name under
   `_reference/src/providers/`, for example `accuweather` or `fusion-api`).
   Hyphens are valid; dots and slashes are not.

2. Generate metadata to a temporary path first:

   ```sh
   scripts/catalog-metadata.sh accuweather /tmp/catalog-metadata/accuweather.json
   ```

   Tested output:

   ```text
   Wrote /tmp/catalog-metadata/accuweather.json (accuweather, metadata only)
   ```

3. Validate it with the app's importer:

   ```sh
   go run . catalog:import --file /tmp/catalog-metadata/accuweather.json
   ```

   Tested output:

   ```text
   Validated accuweather: 5 actions, 0 triggers, metadata only
   ```

4. Inspect the generated metadata if needed (service, display name, auth types,
   action counts, triggers):

   ```sh
   node -e 'const p=require("/tmp/catalog-metadata/accuweather.json"); console.log(p.service, p.displayName, p.authTypes, p.actions.length, (p.triggers??[]).length)'
   ```

5. When the provider is actually being imported in a migration change, write
   the file to its repository location and validate that copy:

   ```sh
   scripts/catalog-metadata.sh accuweather services/catalog/accuweather.json
   go run . catalog:import --file services/catalog/accuweather.json
   ```

   Then confirm the embedded metadata set still validates (this lists embedded
   assets; it does not publish or attach executors):

   ```sh
   go run . catalog:import
   ```

   Expected closing line: `Executors and readiness are unchanged; see providers:readiness.`

6. Finish the migration separately: add the Go executor and feature test,
   update `docs/provider-readiness.md`, and run `go run . providers:readiness`
   plus the project test/verification commands.

## What `catalog:import --file` checks

It validates generated metadata shape only:

- JSON decodes; `service`, `displayName`, and non-empty `authTypes` are present.
- Each `authTypes` entry is one of `api_key`, `custom_credential`, `oauth2`,
  `no_auth`.
- Every action `id` equals `<service>.<name>`; duplicate action ids are rejected.
- Every trigger `id` equals `<service>.<name>`; duplicate trigger ids and
  unsupported trigger operations are rejected.

It does not make live API calls, validate credentials, or prove the provider is
ready.

## Failure modes

- Unknown service or missing `_reference` sources: exits 1 with the `_reference`
  path shown.
- No `node_modules` with `oxfmt`: exits 1 with instructions to install
  dependencies.
- Wrong argument count or invalid service name: exits 2 with usage.
- Generator did not produce `catalog/apps/<service>.json`: exits 1; the temp
  directory is still cleaned up.
