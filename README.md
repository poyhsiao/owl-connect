# Owl Connect

Owl Connect is a Laravel for Go rebuild of the OpenConnector catalog and runtime. It adds workspace isolation, named permissions, customizable role templates, and workspace-owned runtime tokens.

## What it does

- **Workspaces** are the isolation boundary. A user belongs to one or more workspaces through a membership; every row, runtime token, connection, file, and run is scoped to one workspace.
- **RBAC**: named permissions are grouped into role templates that a workspace admin can customize. A separate SuperAdmin approves registrations and sees all workspaces.
- **Runtime API** under `/v1` serves the provider catalog (`/v1/providers`, `/v1/providers/{provider}/actions`, action execution) and is authenticated by workspace-owned runtime tokens, which track last use and can be revoked.
- **MCP server** (`/mcp`, `/mcp/sse`, and `go run . mcp:serve` over stdio) exposes `list_actions`, `describe_action`, and `execute_action` to MCP clients.
- **Triggers and files**: webhook and polling triggers enqueue runs, and workspace-scoped file uploads go to the configured disk (MinIO in Compose) with size and type limits.
- **Console** at `/console` covers overview, members, roles, access, providers, actions, OAuth apps, resources, runs, and settings; `/admin/approvals` handles pending registrations.
- **Catalog migration** is phased: `catalog:import` loads provider definitions from `services/catalog/` and `providers:readiness` reports which are executable. The full OpenConnector catalog (1680 providers) migrates in batches; see [docs/adr/0001-phased-full-migration.md](docs/adr/0001-phased-full-migration.md) and [docs/provider-readiness.md](docs/provider-readiness.md).

## Local deployment

The Compose stack runs the web app, migration job, queue worker, scheduler, PostgreSQL, MinIO, and Mailpit as separate services. Session, cache, and queue state live in PostgreSQL; uploaded files live in MinIO. The application container has no persistent local state.

1. Copy the environment template and set an application key:

   ```sh
   cp .env.example .env
   openssl rand -base64 32
   ```

   Put the generated value in `.env` as `APP_KEY=base64:<value>`.

2. Build and start the stack:

   ```sh
   docker compose up -d --build
   ```

   Images are pinned by multi-arch index digest, so the same files run on arm64 (Apple Silicon) and amd64/x86 hosts. On machines where the `docker compose` subcommand is not wired into the Docker CLI, call the Compose plugin binary directly: `/Applications/Kiri.app/Contents/Resources/bin/cli-plugins/docker-compose up -d --build`.

3. Check the health endpoint and service status:

   ```sh
   curl http://127.0.0.1:8000/up
   docker compose ps
   ```

A fresh install has no accounts. Create the first SuperAdmin from inside the running app container, then register normally; every registration stays pending until a SuperAdmin approves it on `/admin/approvals`:

```sh
docker compose exec app app user:create-super-admin
```

The command prompts for a name, email, and password (or accepts `--name`, `--email`, `--password` flags) and refuses to add a second SuperAdmin unless `--force` is passed. Mail lands in Mailpit, so verification and password-reset links can be opened from its UI.

The app listens on `http://127.0.0.1:8000`. Mailpit UI is on `http://127.0.0.1:8025`; Mailpit SMTP is on `127.0.0.1:1025`. MinIO API and console are on `127.0.0.1:9000` and `127.0.0.1:9001`. Override the bind host with `BIND_HOST=0.0.0.0` when the stack must be reachable from another machine.

`migrate` runs before `app`, `worker`, and `scheduler` start. Re-run it after pulling schema changes:

```sh
docker compose run --rm migrate
```

## Configuration

All deployment configuration comes from `.env` and the Compose environment. The stack overrides `DATABASE_URL`, `FILESYSTEM_DISK`, S3/MinIO credentials, and `MAIL_MAILER` for container networking; do not hardcode these in application code. See [docs/adr/0003-deployment-posture.md](docs/adr/0003-deployment-posture.md) for the deployment boundary and [docs/adr/0011-i18n-and-timezone.md](docs/adr/0011-i18n-and-timezone.md) for locale and timezone behavior.

Useful commands:

```sh
go run . user:create-super-admin # create the first SuperAdmin (prompts)
go run . catalog:import           # load embedded catalog assets
go run . providers:readiness     # report which providers can execute
go run . credentials:rotate-keys # re-encrypt credentials after APP_KEY rotation
go run . mcp:serve              # MCP server over stdio
```

## Verification

```sh
go test ./...
go vet ./...
npm run types:check
npm run check
```

The BDD deployment contract is in [tests/bdd/deployment-current-state.feature](tests/bdd/deployment-current-state.feature).

## Repository layout

- `bootstrap/app.go` — application wiring, routes, middleware, services, and custom mailer registration.
- `handlers/`, `models/`, `services/`, `commands/`, `jobs/`, `events/`, `listeners/` — backend domain code.
- `database/` — forward-only migrations, schema, and seeders.
- `resources/js/pages/` — Inertia + React + TypeScript pages.
- `services/catalog/` — embedded catalog assets used by `catalog:import`.
- `mailers/` — application transports, including the Mailpit HTTP transport.
- `Dockerfile`, `compose.yaml`, `.dockerignore` — single-host deployment baseline.

The design decisions behind the rebuild are recorded in [docs/adr/](docs/adr/), starting with [0001](docs/adr/0001-phased-full-migration.md), and the domain vocabulary is in [GLOSSARY.md](GLOSSARY.md).

## License

This project is licensed under the Apache License, Version 2.0. See [LICENSE.md](LICENSE.md).
