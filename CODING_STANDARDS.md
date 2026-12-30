# Coding Standards

Rules the reviewer enforces that no automated check can fully substitute for.
Mechanical rules belong in CI (`go vet`, `go test`, `npm run check`) or in
`tests/bdd/bindings_test.go`; this file is for judgement calls.

## Working discipline

General judgement calls for anyone changing this repo (moved from `AGENTS.md`, issue #80).

### Think before coding

- State assumptions explicitly. If uncertain, ask.
- If multiple interpretations exist, present them; never pick one silently.
- If a simpler approach exists, say so. Push back when warranted.
- If something is unclear, stop, name what is confusing, and ask.

### Simplicity first

Minimum code that solves the problem. No features beyond what was asked, no abstractions for single-use code, no "flexibility" or "configurability" that was not requested, and no error handling for impossible scenarios (see the `ponytail` skill). If you write 200 lines and it could be 50, rewrite it.

### Surgical changes

Touch only what you must; clean up only your own mess.

- Do not "improve" adjacent code, comments, or formatting; do not refactor what is not broken.
- Match the existing style, even if you would do it differently.
- If you notice unrelated dead code, mention it; do not delete it.
- Remove imports, variables and functions that YOUR change made unused.
- Every changed line traces directly to the request.

### Goal-driven execution

- Turn tasks into verifiable goals: "Add validation" → "Write tests for invalid inputs, then make them pass"; "Fix the bug" → "Write a test that reproduces it, then make it pass"; "Refactor X" → "Ensure tests pass before and after".
- For multi-step tasks, state the plan as `step → verify` pairs.
- Strong success criteria let you loop independently; weak criteria ("make it work") require constant clarification.

## Structure and placement

ADR-0013 is the decision record for package boundaries; this section is the
operational rule. If they disagree, the ADR wins and this file is corrected.

### services layering

- Dependencies point one way through the ADR-0013 §3 layers. `contract` is the
  vocabulary leaf: shared types and error codes only, importing `models`.
  Two or more subpackages must need a type before it moves there; one domain's
  type stays in that domain.
- Root `services` is facade and composition root: `Services`, `New`, `From`.
  No domain logic, provider implementation or SQL.
- A subpackage never imports root `services`, and never calls
  `services.From(ctx)`. The service locator belongs to the HTTP edge only:
  handlers, middleware, routes, `bootstrap/`, and feature tests. Everywhere
  else, take collaborators through constructors and fields.
- When two packages need each other, define the minimal interface in the
  consumer and inject the provider from the root. Do not add a third package
  to break the cycle.
- No `init()`, no mutable package-level globals, and no cross-package
  `DefaultX()`: defaults are assembled in the root `New`.

### Where new files go

Choose the package by responsibility, not by convenience.

- Provider: `services/providers/<domain>/provider_<service>.go` and
  `provider_<service>_test.go`, plus `catalog/<service>.json` and one
  `catalog.DefaultCatalog` registration. `<domain>` comes from the ADR-0013
  §2.1 table, which the same PR must update. Never derive it from catalog
  `categories`.
- Runtime pipeline, policy, tokens → `services/runtime`.
- Connections, state machines, connection requests → `services/connections`.
- Hosted OAuth, remote clients, cleanup → `services/saas`.
- Mail protocols and mail actions → `services/mail`.
- File storage and transit → `services/files`.
- Run audit, summary, retention → `services/runs`.
- Workspace access and provisioning → `services/workspace`.

### When to create a subpackage

Open one only when ADR-0013 §7's conditions all hold: one-sentence
responsibility, a real domain name (never `utils`, `common`, `helpers`,
`misc`), a one-way place in the layer table, long-term existence with at least
five files or 500 lines (or contract-core status), and no consumer forced to
drag in a whole domain for one small function. Do not open one just to reduce
file count, for one or two files, or to dodge a cycle.

## Data and secrets

- Every query for workspace-owned data goes through a model scope
  (`models.XForWorkspace`). Hand-written `WhereEq("workspace_id", ...)` in
  handlers or services is a review violation.
- Any credential or secret field uses `crypt.Encrypted`, is tagged `json:"-"`,
  and is never logged, returned, or summarized. A raw-SQL test must prove the
  column holds ciphertext.
- Migrations are forward-only. Pinned images and release artifacts use the
  multi-arch index digest, never a platform manifest digest.

## Runtime behaviour

- Runtime policy evaluates deployment → workspace policy → token grant.
  Blocked rules deny first; an empty allowlist means that layer does not
  restrict, except where a token has no proxy/trigger grant at all.
- Run summaries go through `summarizeForRunLog`; error messages go through `safeRunLogError`. Never persist raw provider errors or payloads.
- Upstream provider errors go through `providerStatusError`. Re-mapping 401/403 is allowed only for a documented provider-specific meaning (throttling, a blocked pool, a missing key), never passing the raw status through to the caller (issue #45).
- At a trust boundary, an unsupported dependency or legacy opt-in degrades only
  the offending keyword or check, never disables the whole validation or policy;
  always-blocked denials take precedence over any opt-in (issues #291, #292).
- A new workspace-scoped table, storage prefix, or endpoint needs a
  cross-workspace isolation test.

## Tests and specs

### Test placement

- Unit tests live beside the package they test, as `package foo` (white-box)
  or `package foo_test` (black-box, exported API only). Never create
  `tests/unit/` or any directory mirroring `services/`.
- Provider executor tests live in `services/providers/<domain>/`.
- HTTP feature tests live in `tests/feature/`, one package, grouped by
  subsystem with the file prefix (`connections_*`, `runtime_*`, `saas_*`, ...).
  Do not retest a pure function that the unit layer already covers.
- Structural ratchets (ADR rules encoded as tests) live in `tests/structure/`;
  provider table ratchets live in `services/providers/`. `scripts/verify.sh`
  runs both.
- External integration tests skip unless their environment variable is set,
  and stay beside the package as `package foo_test`.

- BDD is a specification layer, never an executed suite. Every Scenario is
  bound to a Go test (or listed with a reason in `tests/bdd/bindings.tsv`);
  a claim of “verified” must point at a passing test.
- Feature tests cover HTTP behaviour; jobs, listeners, and scheduled logic are
  tested directly in their own files.
- Protocol fakes must be faithful to the wire format **and the documented
  capabilities of the real API** (an over-permissive fake hides real bugs and
  can make an impossible acceptance criterion look verified).
- Tests that mutate process-wide state (`http.DefaultClient`, a cached
  singleton, env) must pin their package to serial execution and restore the
  state in `t.Cleanup`. A test relying on "nobody adds `t.Parallel()` later" is
  a race waiting to happen.
- Counts quoted in tickets, specs and PR descriptions (action counts, route
  counts) come from a command (`go run . providers:actions`) or from reading
  `_reference` definitions directly (ADR-0009), never from memory.

## Scope

- The Console follows ADR-0010. A page beyond its seven-page scope needs a
  recorded decision, not an implicit addition.
- Do not commit local-only files (`.env`, `.cursor`, `_reference`, generated
  caches). `scripts/worktree-prune.sh` cleans merged worktrees; it never forces
  a dirty one.
