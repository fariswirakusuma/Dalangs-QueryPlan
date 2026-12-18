# Profile 0.3 conformance

Maps the shipped implementation to the Worldwide Agentic Web MVP (Profile 0.3), 18 November 2026. Where a requirement is a published declaration rather than an enforced check, that is stated.

## 3 Tenets

| Tenet | Profile requirement | Shipped artifact / code | Notes |
| --- | --- | --- | --- |
| **One: common multi-agent representation** | Resolved data-only Neuro SAN definition, public manifest, JSON Schema contracts for callable agents and tools | `web/static/dalangs_network.json` (`resolution.mode: resolved`, empty `includes`, no environment substitution), `web/static/agent-manifest.json`, per-agent `input_schema`/`output_schema`, `web/static/schemas/*.json` | Network names `query_orchestrator` (front agent), `plan_detector`, `index_projector`, and peer `dba_policy_peer`. No local paths or includes published |
| **Two: browser execution and site composition** | Parse/validate before any model call; loop in JavaScript; local site actions and MCP; load peer network after consent; bound execution; accurate outcomes | `web/src/lib/agents/` (`validator.ts`, `modelPolicy.ts`, `orchestrator.ts`, `consentGuard.ts`, `batchClient.ts`, `peerUrl.ts`, `peerManifest.ts`, `peerClient.ts`, `peerExecutor.ts`); `web/src/lib/wasm/worker.ts`; `web/src/lib/mcp/{client,apply}.ts`; `web/src/lib/export/bundle.ts` | Wasm engine is a Local Site Action in a Worker; peer network is fetched, validated, executed in caller's browser; MCP is metadata-only; export is client-side |
| **Three: pluggable inference** | Site default router plus optional visitor BYOK; credentials stay in browser, sent only to selected router | `agent-manifest.json` `inference` (`default_router: /api/chat`, `byok`, `model_policy`); `web/src/lib/agents/inference.ts`, `web/src/lib/state/inferenceStore.svelte.ts`, `SettingsDialog.svelte` | Default inference needs proxy `UPSTREAM_KEY`; without it the app runs deterministically from the Wasm plan and says so |

## 7 MVP Interoperability Checks

| # | Check | Shipped evidence | Status |
| --- | --- | --- | --- |
| 1 | Publish a two-agent network and manifest from ordinary HTTPS hosting | App publishes three-agent network and manifest at `/agent-manifest.json`; `web/static/peers/dba-policy/` publishes two agents (`dba_policy_peer` → `index_auditor`). `web/vercel.json` sends CORS for public documents | Enforced (exceeds two-agent minimum) |
| 2 | Load/run in browser with default router; demonstrate BYOK | `session.svelte.ts` boots runtime; `orchestrator.ts` streams through default router; `SettingsDialog.svelte` configures BYOK endpoint/key and per-agent slots. `web/e2e/inference.spec.ts` and `inference-byok.spec.ts` cover paths | Default path verified against `scripts/mock_sse.cjs`, not a commercial provider; BYOK has browser E2E |
| 3 | Call an internal agent and ≥1 grounded capability via MCP or local site action | `run_cost_model` is the registered local site action (`agent-manifest.json`, `dalangs_network.json`); `orchestrator.ts` validates arguments and calls worker. `McpDialog.svelte` + `web/src/lib/mcp/client.ts` add metadata-only MCP: discovery and every call require explicit consent, callable surface is closed `introspect_catalog`/`explain_plan` allowlist, parser drops row data | Enforced |
| 4 | After approval, load an exact named network from second origin and run locally | `peerUrl.ts` requires `<site_base>/<network_name>` and exact `name` match; `peerManifest.ts` fetches/validates; `peerExecutor.ts` runs in caller's browser. `web/e2e/peer-second-origin.spec.ts` covers flow | Enforced |
| 5 | Second site never receives user key and cannot change caller's router | `peerExecutor.ts` runs peer with caller's `InferenceConfig`; only `streamChat` attaches key, to caller's router. Peer manifest inference metadata is informational. `peerExecutor.test.ts` asserts `keySent: false` | Enforced |
| 6 | Private context absent at peer unless named field explicitly allowed | `slydataGuard.ts` stores only declared fields, rejects credential-shaped names/values, exports only `scope: peer_allowed`. `dalangs_network.json`: `query_text`, `plan_summary` peer-allowed; `catalog_stats` `local_only`. `slydataGuard.test.ts` covers filtering | Enforced |
| 7 | Stop invalid network, composition cycle, over-budget request, denied origin with visible errors | `validateContractSet()` rejects invalid manifest/network before boot. `activeCycle()` stops active `A -> B -> A` with `active delegation cycle`. `max_delegation_depth` (4), `max_agent_invocations` (12), `max_turns` (8, tighter per-agent budgets), `max_remote_calls` (6), `max_run_ms` (600000) bound a run. Proxy returns `403` for denied origin. `write`/`destructive` MCP apply refused by metadata-only bridge and counted in `destructive_statements_blocked_count`. Errors surface in session or dialog | Enforced |

### Check 2 evidence: BYOK / model policy

![BYOK verified](screenshots/byok-verified.png)

*Captured from a real run: `network validated`, `inference (byok)`, and `query_orchestrator`, `plan_detector`, `index_projector` each on `BYOK (openai/gpt-4o-mini)`; key not shown.*

## MCP Database Connector

`web/src/lib/mcp/client.ts` is a metadata-only JSON-RPC client.

- **Closed allowlist.** `introspect_catalog` and `explain_plan` only; anything else is refused before consent or network contact; `tools/list` is filtered to the same two. `catalog.ts` parses only catalog/statistics and plan metadata, dropping row keys such as `sample_rows`, `rows_preview`.
- **Consent before discovery and every call.** `session.svelte.ts` raises `mcp_discovery` before `initialize`/`tools/list` and `mcp_tool_call` before each `tools/call`; dialogs show destination origin, tool, exact JSON arguments; denial never reaches network.
- **Destination-scoped credentials.** `SlyCredentialStore` in `slydataGuard.ts` keys a token to the exact validated endpoint; token goes only in that request's `Authorization` header, never payload, error string, telemetry, peer request, or log.
- **Read-only default.** `manifest.mcp` publishes `default_mode: read_only`, `consent_required: true`, `tools: ["introspect_catalog", "explain_plan"]`, `write_requires_confirmation: true`.
- **Apply gate.** `Apply via MCP (Requires Confirmation)` shows exact DDL, `read`/`write`/`destructive` classification, destination origin; `DRY-RUN EXPLAIN` is default and calls `explain_plan` with `dry_run: true`. Bridge exposes no write tool, so confirming a write/destructive statement is refused and counted (`destructive_statements_blocked_count`). Proposals carry `request_id` (UUID) and `args_digest` (FNV-1a 64 hex over reviewed `{ddl, classification, origin, server}`), binding receipt to approved content. Go Wasm `classifyScript` is the classifier authority; the importer reads it instead of re-detecting in TypeScript. The MCP gate still runs the older TypeScript mirror in `apply.ts`; Go `effect_classification` remains the reference it must match.
- **Outcome and auth.** A call that left the browser and then timed out is `unknown_outcome`, never retried. OAuth 2.1 Authorization Code + PKCE sits alongside the manual **Authorization token (optional)** fallback.

### Interactive MCP authentication

`Sign in with OAuth` (`McpDialog.svelte` → `session.svelte.ts::authorizeMcpOAuth`) requires `mcp_discovery` consent before network contact, performs RFC 9728 protected-resource and RFC 8414 authorization-server metadata discovery (S256 required), RFC 7591 dynamic client registration, and opens the authorize URL with PKCE and RFC 8707 `resource`. Popup returns the code to opener via same-origin `postMessage` and strips query with `replaceState` (`web/static/mcp-oauth-callback.html`); `exchangeCode` posts form-encoded with verifier. `McpOAuthStore` (`web/src/lib/mcp/oauth.ts`) keeps tokens in tab memory only, keyed to exact MCP endpoint, and sends bearer token only there — never to router, peer, telemetry, or logs. Server without registration endpoint fails closed and points to manual token. Refresh runs proactively before expiry and once on HTTP `401`/`403` refusal (never on timeout/`unknown_outcome`); failed refresh clears that endpoint's tokens and fails closed. `oauth.test.ts` (19 tests) and `web/e2e/mcp-oauth.spec.ts` (4 tests) cover discovery, popup callback/PKCE exchange, one-shot 401 refresh, failed-refresh fail-closed, and denied consent contacting nothing.

### Demo MCP endpoint

`dalangs_network.json` declares `mcp.servers: ["/api/mcp"]` and `mcp.mode: "read_only"`; `agent-manifest.json` publishes the same path and both read-only tools. Relative path resolves against the API base used for `/api/chat`, so it works on Vercel and local proxy. `backend/internal/proxy/mcp.go` serves `POST /api/mcp` behind the same origin guard, CORS policy, rate limit, and body limit as `/api/chat`:

- **Stateless JSON-RPC 2.0.** `initialize`, `tools/list`, `tools/call` for `introspect_catalog`/`explain_plan`. No `id` = notification, returns `202` with no body; JSON-RPC errors are HTTP `200` with `error` envelope (`-32600`, `-32601`, `-32602`).
- **Built-in fixture.** `mcp_fixture.json` embedded in binary (`warehouse_mesh`, `ecommerce`); handler serves those bytes, executes no SQL, does not read `web/static/presets/`.
- **`explain_plan` no cost.** Returns catalog-derived metadata for one table: `database`, `schema`, `table`, `rows`, `pageSize`, `accessPath` (`IndexScan` if table declares an index, else `SeqScan`), `indexes` (`{name, columns, unique}`), `columns` (count), and a `note` naming the browser Wasm engine. No cost field exists, so proxy cannot invent one; local `run_cost_model` remains the only cost authority. Not a SQL `EXPLAIN`: arguments select a fixture table; `preset` defaults `warehouse_mesh`, `table` to preset's first table, same input returns same bytes.
- **No upstream, credentials, or SSRF.** Handler reads no URL from request/environment, dials nothing, never reads/echoes/logs a credential; not an MCP client.
- **Same consent gate.** Pointing the dialog at the demo endpoint runs the same `mcp_discovery`/`mcp_tool_call` consent flow as a third-party URL. A real third-party server can still be entered by URL behind the same credential store and consent gate.

### `Apply to Catalog`

Adds that index to the local catalog store and recomputes the plan; catalog state only, executes nothing on a database. Go Wasm verifier drops every candidate with projected cost reduction `<= 0` (`buildCandidates` in `backend/internal/cost/index_ranker.go`), so 0.0% never reaches the UI. `CandidatesTable.svelte` also disables the control for `costReductionPct <= 0` and empty lists render **No further index improves this plan** with baseline cost.

## Safe Migration & Audit Export Bundle

`web/src/lib/export/bundle.ts` builds every file in the browser from the computed Wasm plan, active catalog, and session audit trail; no server round trip, no credential read.

- **Bundle (.zip)**, first/recommended: `migration_up.sql`, `migration_down.sql`, `schema.sql` (when the catalog yields one), `audit_receipt.json`. `web/src/lib/export/zip.ts` is a dependency-free store-only ZIP writer (method 0, CRC32), no compression; one download avoids browser blocking three sequential downloads.
- **Separate files** and **each single file** are also offered. **`schema.sql`** (`web/src/lib/export/schema.ts`) is DDL rebuilt from the active catalog, not original imported DDL: `CREATE DATABASE`/`CREATE SCHEMA`/`CREATE TABLE` + indexes, dialect-aware identifier quoting and default column types, declared types copied verbatim.

| File | Contents |
| --- | --- |
| `migration_up.sql` | Accepted `CREATE INDEX` statements (or candidate's own DDL), in recommendation order; only `CostReductionPct > 0` candidates (Go verifier drops `<= 0`) |
| `migration_down.sql` | Inverse `DROP INDEX` in reverse order, dialect-aware quoting |
| `audit_receipt.json` | `bundle_version`, `profile`, `generated_at`, `dialect`, `plan_summary`, `plan` (`before_cost`, `after_cost`, `delta_percent`, access paths), accepted/rejected candidates, migration filenames, `actions` (`[{request_id, args_digest, target, classification, outcome}]`), `model` (`mode`, `model`, `router`), `audit_trail`, `credentials_included: false` |
| `schema.sql` | Semantically equivalent schema of whole active catalog: databases, schemas, tables, every index (including indexes never candidates) |

Each `actions[]` entry binds one reviewed MCP proposal to what happened: `request_id` is the proposal UUID (not the JSON-RPC id in dialog note), `args_digest` is FNV-1a 64 hex over exact `{ddl, classification, origin, server}` the visitor approved, `outcome` is the MCP client verdict (`answered`, `refused`, or `unknown_outcome`). A mismatched digest means the receipt does not describe that proposal. `redactSecrets()` removes credential-shaped keys/values from the audit trail; no zip library or server is involved.

## 6-stage runtime lifecycle

Actual runtime order. The collapsible **SQL Assistant** panel is a UI capability over the active inference slot; outside the published delegation graph and not named in `agent-manifest.json` or `dalangs_network.json`.

### 1. Discovery

`session.svelte.ts` fetches `/agent-manifest.json`, reads `manifest.network.network_definition`, fetches that document, runs `validateContractSet()` over the pair. Check compares front agent, all five limits, `run_cost_model` artifact/transport, peer list, and fetched documents. Failure sets session to `error`; no worker or model call starts. Preset documents in `manifest.cors.documents` also load.

### 2. Model policy preflight

`validateManifest()` requires `inference.model_policy`: fails closed unless `tool_calling === true`, `min_context_tokens` is a positive integer, `supported_models` is non-empty. Rejects unknown `byok.credential_storage` mode; `validateInferenceEndpoint()` rejects non-HTTPS endpoints, embedded URL credentials, placeholder text before a request is built. Shipped manifest: `credential_storage: memory_only`, `wipe: page_unload_and_manual_clear`; `inferenceStore.svelte.ts` writes `byokKey: ''` and `agents[*].key: ''` on every `persist()` and drops stale keys on `restore()`, so no credential reaches `localStorage`, `IndexedDB`, or Cache Storage. Key travels only in request `Authorization: Bearer …`; profile without secret (mode, endpoint, model, per-agent slot) may persist in origin-scoped `localStorage`. `runAgentic()` calls `preflightModel(policy, slots)` before the first Wasm/model call; refuses router model absent from `supported_models`, BYOK when `*byok*` absent, context window below `min_context_tokens`. Deterministic **Compute Plan** calls no model and marks preflight done. Shipped policy: `tool_calling: true`, `min_context_tokens: 8000`, `supported_models: ["gpt-4o-mini", "gpt-4.1-mini", "claude-sonnet-4-5", "*byok*", "*:free", "openrouter/*"]`. Proxy enforces exact `ALLOWED_MODELS` (wildcards refused at boot) and returns `model_not_allowed` before upstream.

### 3. Consent gate

`consentGuard.ts` is the only consent path: `mcp_discovery`, `mcp_tool_call`, `peer_network_load`, `write_local_site_action`. No remember-my-choice; every boundary asks again; write/MCP dialog shows target and exact JSON arguments; peer redirect is a new destination. MCP apply adds a second explicit step for `write`/`destructive`: `ConfirmActionModal.svelte` shows exact DDL, classification, destination origin, `DRY-RUN EXPLAIN` default. Each decision records `consent_decision` and `user_consent_wait_ms`.

### 4. Local Wasm grounding

`web/src/lib/wasm/worker.ts` owns the module. **Compute Plan** and `run_cost_model` call `compileSql` + `computePlan` in that worker. **Run Stateful Batch (N statements)** calls `analyzeBatch` over a `Database -> Schema -> Table` session catalog via `batchClient.ts`, which validates both published schemas and enforces 5-summary/12 KiB ceiling. Results carry `effect_classification` per statement and a `risk` note on a destructive `PlanSummary`, plus deterministic `detected_dialect`, `dialect_confidence`, `dialect_cues`, `bottleneck`, `bottleneck_detail`; `detectDialect` RPC exposes the same detector. Wasm boundary never receives credentials and never returns SQL text or an AST. Catalog imports use the same boundary: pasted DDL/CSV, uploaded `.sql`/`.csv`, and `.zip` entries reach `parseCatalog` there. Each `.sql` file is classified first by `classifyScript`, whose per-statement `classification`/`risk` drive the import notice (no JS re-parse). ZIP reader is local/dependency-free (store + deflate, 5 MB decompressed cap, encrypted rejected); `ATTACH` URIs stripped in browser and again in Go Wasm; session mutates only after every selected file parses.

### 5. Bounded orchestration

`orchestrator.ts` enforces `max_turns`, `max_agent_invocations`, `max_delegation_depth`, `max_remote_calls`, `max_run_ms`. Agents may declare tighter `max_turns` (published 4/2/2); validator rejects a budget above network ceiling. Each run owns one `AbortController`, cancelled before a new turn. Delegation checked against `allow_delegation` and target input schema; streaming uses SSE; tool call validated before dispatch. `activeCycle()` tracks delegation stack: `A -> B -> A` stops with `active delegation cycle`; repeated sequential `A -> B` is not a cycle.

### 6. Fail-closed / `unknown_outcome` audit

Outcomes recorded as `operation_outcome_status` (`success`, `failed`, `cancelled`, `refused`, `unknown_outcome`). Dispatched peer/MCP call that times out is `unknown_outcome`, never auto-retried; `peerTransport.ts`, `peerExecutor.ts`, `web/src/lib/mcp/client.ts` implement that boundary. Refused MCP write counted in `destructive_statements_blocked_count`. **Telemetry** tab renders published metrics and flags any metric emitted without a declaration in `web/static/telemetry.json`. `audit_receipt.json` records the same audit trail client-side with `credentials_included: false`.

## Verification

```bash
./scripts/verify.sh          # go vet/test, wasm build, public contracts, web tests, svelte-check, static build
node scripts/test_wasm.cjs   # shipped .wasm loads and fails closed on bad methods/oversized payloads
VERIFY_E2E=1 ./scripts/verify.sh
```

`./scripts/verify.sh` runs `checkContractSet()` in `backend/internal/contracts`; `validateContractSet()` is exercised by web unit tests, so manifest and network are parsed as a pair.
