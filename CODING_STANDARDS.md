# Coding Standards

Rules the reviewer enforces that no automated check can fully substitute for.
Mechanical rules belong in CI (`go vet`, `go test`, `npm run check`) or in
`tests/bdd/bindings_test.go`; this file is for judgement calls.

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
- A new workspace-scoped table, storage prefix, or endpoint needs a
  cross-workspace isolation test.

## Tests and specs

- BDD is a specification layer, never an executed suite. Every Scenario is
  bound to a Go test (or listed with a reason in `tests/bdd/bindings.tsv`);
  a claim of “verified” must point at a passing test.
- Feature tests cover HTTP behaviour; jobs, listeners, and scheduled logic are
  tested directly in their own files.
- Protocol fakes must be faithful to the wire format (an over-permissive fake
  hides real bugs).
- Counts quoted in tickets, specs and PR descriptions (action counts, route
  counts) come from a command (`go run . providers:actions`) or from reading
  `_reference` definitions directly (ADR-0009), never from memory.

## Scope

- The Console follows ADR-0010. A page beyond its seven-page scope needs a
  recorded decision, not an implicit addition.
- Do not commit local-only files (`.env`, `.cursor`, `_reference`, generated
  caches). `scripts/worktree-prune.sh` cleans merged worktrees; it never forces
  a dirty one.
