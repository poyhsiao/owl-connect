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
