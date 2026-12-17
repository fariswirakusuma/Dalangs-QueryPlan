# Profile 0.3 conformance

This map points at the shipped implementation, not at an intended one. Where a
requirement is a published declaration rather than an enforced check, that is
stated. The reference specification is the Worldwide Agentic Web MVP
(Profile 0.3), 18 November 2026.

## 3 Tenets

| Tenet | What the profile requires | Shipped artifact / code | Notes |
| --- | --- | --- | --- |
| **One: common multi-agent representation** | A resolved, data-only Neuro SAN network definition, a public manifest, and JSON Schema contracts for callable agents and tools | `web/static/dalangs_network.json` (`resolution.mode: resolved`, empty `includes`, no environment substitution), `web/static/agent-manifest.json`, per-agent `input_schema` / `output_schema`, `web/static/schemas/*.json` | The network names `query_orchestrator` (front agent), `plan_detector`, `index_projector`, and the peer `dba_policy_peer`. No local paths or includes are published. |
| **Two: browser execution and site composition** | Parse and validate before any model call; run the loop in JavaScript; support local site actions and MCP; load a peer network locally after consent; bound execution; report outcomes accurately | `web/src/lib/agents/validator.ts`, `modelPolicy.ts`, `orchestrator.ts`, `consentGuard.ts`, `batchClient.ts`, `peerUrl.ts`, `peerManifest.ts`, `peerClient.ts`, `peerExecutor.ts`; `web/src/lib/wasm/worker.ts`; `web/src/lib/mcp/client.ts`, `web/src/lib/mcp/apply.ts`; `web/src/lib/export/bundle.ts` | The Wasm engine is a Local Site Action in a Worker. The peer network is fetched, validated, and executed in the caller's browser. The MCP bridge is metadata-only, and the export bundle is generated client-side. |
| **Three: pluggable inference** | A site default router plus optional visitor BYOK; credentials stay in the caller's browser and are sent only to the selected router | `web/static/agent-manifest.json` `inference` block (`default_router: /api/chat`, `byok`, `model_policy`); `web/src/lib/agents/inference.ts`, `web/src/lib/state/inferenceStore.svelte.ts`; `web/src/lib/components/SettingsDialog.svelte` | Default inference needs the proxy's `UPSTREAM_KEY`. Without it the app runs deterministically from the Wasm plan and says so. |

## 7 MVP Interoperability Checks

| # | Check | Shipped evidence | Status |
| --- | --- | --- | --- |
| 1 | Publish a two-agent network and a manifest from ordinary HTTPS hosting | The app publishes a three-agent network and a manifest at `/agent-manifest.json`; the peer bundle at `web/static/peers/dba-policy/` publishes two agents (`dba_policy_peer` → `index_auditor`). `web/vercel.json` sends CORS for the public documents. | Enforced (exceeds the two-agent minimum) |
| 2 | Load and run in a browser with the default router; also demonstrate BYOK | `session.svelte.ts` boots the runtime; `orchestrator.ts` streams through the default router. `SettingsDialog.svelte` configures a BYOK endpoint/key and per-agent slots. `web/e2e/inference.spec.ts` and `web/e2e/inference-byok.spec.ts` cover the paths. | Default path verified against `scripts/mock_sse.cjs`, not a commercial provider; BYOK path has a browser E2E |
| 3 | Call an internal agent and at least one grounded capability through MCP or a local site action | `run_cost_model` is the registered local site action (`web/static/agent-manifest.json`, `dalangs_network.json`). `orchestrator.ts` validates its arguments and calls the worker. `McpDialog.svelte` and `web/src/lib/mcp/client.ts` add a metadata-only MCP bridge: discovery and every call need explicit consent, the callable surface is the closed `introspect_catalog` / `explain_plan` allowlist, and the response parser drops row data. | Enforced |
| 4 | After approval, load an exact named network from a second origin and run it locally | `peerUrl.ts` requires `<site_base>/<network_name>` and an exact `name` match; `peerManifest.ts` fetches and validates the definition; `peerExecutor.ts` runs it in the caller's browser. `web/e2e/peer-second-origin.spec.ts` covers the flow. | Enforced |
| 5 | Show that a second site never receives the user key and cannot change the caller's router | `peerExecutor.ts` runs the peer with the caller's `InferenceConfig`; only `streamChat` attaches the key, to the caller's router. A peer manifest's inference metadata is informational. `peerExecutor.test.ts` asserts `keySent: false`. | Enforced |
| 6 | Show that private context is absent at the peer unless a named field is explicitly allowed | `slydataGuard.ts` stores only declared fields, rejects credential-shaped names/values, and exports only `scope: peer_allowed` fields. `dalangs_network.json` declares `query_text` and `plan_summary` as peer-allowed and `catalog_stats` as `local_only`. `slydataGuard.test.ts` covers the filtering. | Enforced |
| 7 | Stop an invalid network, a composition cycle, an over-budget request, and a denied origin with visible errors | `validateContractSet()` rejects an invalid manifest/network before boot. `activeCycle()` stops an active `A -> B -> A` delegation with `active delegation cycle`. `max_delegation_depth` (4), `max_agent_invocations` (12), `max_turns` (8, with tighter per-agent budgets), `max_remote_calls` (6), and `max_run_ms` (600000) bound a run. The proxy returns `403` for a denied origin. A `write`/`destructive` MCP apply is refused by the metadata-only bridge and counted in `destructive_statements_blocked_count`. Errors surface in the session or dialog. | Enforced |

### Check 2 evidence: BYOK / model policy

![BYOK verified](screenshots/byok-verified.png)

*Captured from a real run: `network validated`, `inference · byok`, and `query_orchestrator`, `plan_detector`, and `index_projector` each on `BYOK · openai/gpt-4o-mini`; the key is not shown.*

## MCP Database Connector

`web/src/lib/mcp/client.ts` is a metadata-only JSON-RPC client. The callable
surface is a closed allowlist — `introspect_catalog` and `explain_plan` — and a
tool outside it is refused before any consent prompt or network contact. The
discovered `tools/list` is filtered to the same two tools. `catalog.ts` parses
only catalog/statistics and plan metadata, dropping row-shaped keys such as
`sample_rows` and `rows_preview`.

- **Consent before discovery and before every call.** `session.svelte.ts`
  raises `mcp_discovery` before `initialize`/`tools/list` and `mcp_tool_call`
  before each `tools/call`. Both dialogs show the destination origin, the tool,
  and the exact JSON arguments; a denied request never reaches the network.
- **Destination-scoped credentials.** `SlyCredentialStore` in
  `slydataGuard.ts` keys a token to the exact validated endpoint. The token is
  placed only in that request's `Authorization` header, never in a payload,
  error string, telemetry, peer request, or log.
- **Read-only default.** `manifest.mcp` publishes `default_mode: read_only`,
  `consent_required: true`, `tools: ["introspect_catalog", "explain_plan"]`,
  and `write_requires_confirmation: true`.
- **Apply gate.** `Apply via MCP (Requires Confirmation)` shows the exact DDL,
  its `read`/`write`/`destructive` classification, and the destination origin.
  `DRY-RUN EXPLAIN` is the default and calls `explain_plan` with
  `dry_run: true`; the bridge exposes no write tool, so confirming a write or
  destructive statement is refused and counted in
  `destructive_statements_blocked_count`. Each proposal carries a `request_id`
  (its UUID) and an `args_digest` (FNV-1a 64 hex over the reviewed
  `{ddl, classification, origin, server}`), which bind the receipt to exactly
  what the visitor approved. The Go Wasm classifier is the single authority: the
  importer reads `classifyScript` instead of re-detecting statements in
  TypeScript. The MCP gate still runs the older TypeScript mirror in `apply.ts`;
  the Go `effect_classification` remains the reference it must match.
- **Outcome and auth.** A call that left the browser and then times out is
  `unknown_outcome` and is never retried. A `401`/`403` fails closed with no
  retry, because this build does not acquire OAuth credentials.

### Demo MCP endpoint

`web/static/dalangs_network.json` declares `mcp.servers: ["/api/mcp"]` and
`mcp.mode: "read_only"`; `agent-manifest.json` publishes the same server path
and both read-only tools in its `mcp` block. The relative path is resolved
against the API base the browser already uses for `/api/chat`, so it works on
Vercel and against the local proxy.

`backend/internal/proxy/mcp.go` serves `POST /api/mcp` behind the same origin
guard, CORS policy, rate limit, and body limit as `/api/chat`:

- **Stateless JSON-RPC 2.0.** `initialize`, `tools/list`, and `tools/call` for
  `introspect_catalog` and `explain_plan`. A message with no `id` is a
  notification and gets `202` with no body; every JSON-RPC error is HTTP `200`
  with an `error` envelope (`-32600`, `-32601`, `-32602`).
- **Built-in fixture.** `mcp_fixture.json` is embedded in the binary
  (`warehouse_mesh`, `ecommerce`). The handler serves those bytes; it executes
  no SQL and does not read `web/static/presets/`.
- **`explain_plan` does not compute cost.** It returns catalog-derived plan
  metadata for one table: `database`, `schema`, `table`, `rows`, `pageSize`,
  `accessPath` (`IndexScan` when the table declares an index, else `SeqScan`),
  `indexes` (`{name, columns, unique}`), `columns` (count), and a `note` naming
  the browser Wasm engine. No cost field exists in the response, so the proxy
  cannot invent one; the local `run_cost_model` action remains the only cost
  authority. It is not a SQL `EXPLAIN`: the arguments select a fixture table.
  `preset` defaults to `warehouse_mesh`, `table` to the preset's first table,
  and the same input returns the same bytes.
- **No upstream, no credentials, no SSRF.** The handler reads no URL from the
  request or the environment, dials nothing, and never reads, echoes, or logs a
  credential. It is not an MCP client.
- **Same consent gate.** Pointing the dialog at the demo endpoint runs the same
  `mcp_discovery` / `mcp_tool_call` consent flow as a third-party URL.

A real third-party MCP server can still be entered by URL and stays behind the
same destination-scoped credential store and consent gate.

### `Apply to Catalog`

`Apply to Catalog` on a ranked candidate adds that index to the local catalog
store and recomputes the plan; it is catalog state only and executes nothing on
a database. The Go Wasm verifier drops every candidate whose projected cost
reduction is `<= 0` (`buildCandidates` in `backend/internal/cost/index_ranker.go`),
so a 0.0% candidate never reaches the UI list. `CandidatesTable.svelte` also
disables the control for any `costReductionPct <= 0` row it is handed, and an
empty list renders **No further index improves this plan** with the baseline
cost. A fresh plan can therefore never offer a change that costs more than it
saves.

## Safe Migration & Audit Export Bundle

The **Export SQL & Audit Bundle** control (`web/src/lib/export/bundle.ts`)
builds every file in the browser from the already-computed Wasm plan, the
active catalog, and the session audit trail; there is no server round trip and
no credential read. Its menu offers:

- **Bundle (.zip)**, the first and recommended choice: one archive with
  `migration_up.sql`, `migration_down.sql`, `schema.sql`, and
  `audit_receipt.json` (the schema file is included whenever the active catalog
  yields one). `web/src/lib/export/zip.ts` is a store-only ZIP writer (method 0,
  CRC32) with no dependency and no compression; one download avoids the browser
  blocking three sequential downloads.
- **Separate files**: the three individual downloads.
- **Each single file**: `migration_up.sql`, `migration_down.sql`, or
  `audit_receipt.json` on its own.
- **`schema.sql`**: DDL rebuilt in the browser from the active catalog
  (`web/src/lib/export/schema.ts`), not the original imported DDL text. It
  emits `CREATE DATABASE` / `CREATE SCHEMA` / `CREATE TABLE` and indexes,
  honours each database's declared dialect for identifier quoting and default
  column types, and copies declared column types verbatim.

| File | Contents |
| --- | --- |
| `migration_up.sql` | Accepted `CREATE INDEX` statements (or the candidate's own DDL), in recommendation order. Only candidates with `CostReductionPct > 0`: the Go verifier drops every `<= 0` reduction, so a 0% candidate cannot reach the file |
| `migration_down.sql` | The inverse (`DROP INDEX`), in reverse order, with dialect-aware quoting |
| `audit_receipt.json` | `bundle_version`, `profile`, `generated_at`, `dialect`, `plan_summary`, `plan` (`before_cost`, `after_cost`, `delta_percent`, access paths), accepted/rejected candidates, migration filenames, `actions` (`[{request_id, args_digest, target, classification, outcome}]`), `model` (`mode`, `model`, `router`), `audit_trail`, and `credentials_included: false` |
| `schema.sql` | A semantically equivalent schema of the whole active catalog: databases, schemas, tables, and every index reconstructed from catalog statistics, with declared types or a per-dialect default |

`migration_up.sql` and `schema.sql` are not the same list: the migration is
accepted-only, while `schema.sql` describes the whole active catalog, including
indexes that were never candidates.

Each `actions[]` entry binds one reviewed MCP proposal to what actually happened:
`request_id` is the proposal UUID (not the JSON-RPC id shown in the dialog note),
`args_digest` is the FNV-1a 64 hex over the exact `{ddl, classification, origin,
server}` the visitor approved, and `outcome` is the MCP client's verdict
(`answered`, `refused`, or `unknown_outcome`) for that proposal. A digest that
does not match the reviewed DDL means the receipt does not describe that
proposal.

`redactSecrets()` removes credential-shaped keys and values from the audit
trail, so a key or token cannot be carried out even if a caller passes a larger
object. No zip library or server is involved in the bundle path.

## 6-stage runtime lifecycle

The sequence below is the runtime's actual order. The collapsible **SQL Assistant** panel is a UI capability over the active inference slot; it is outside the published delegation graph and is not named in `agent-manifest.json` or `dalangs_network.json`.

### 1. Discovery

`session.svelte.ts` fetches `/agent-manifest.json`, reads
`manifest.network.network_definition`, fetches that document, and runs
`validateContractSet()` over the pair. The check compares the front agent, all
five limits, the `run_cost_model` artifact and transport, the peer list, and the
documents the app fetches. A failure sets the session to `error` and no worker or
model call starts. Preset documents named in `manifest.cors.documents` are then
loaded.

### 2. Model policy preflight

`validateManifest()` requires `inference.model_policy` and fails closed unless
`tool_calling === true`, `min_context_tokens` is a positive integer, and
`supported_models` is a non-empty array. It also accepts only
`memory_only` or `origin_scoped_local_storage` for `byok.credential_storage`, and
`validateInferenceEndpoint()` rejects non-HTTPS endpoints, embedded URL
credentials, and placeholder text before a request is built.

The shipped manifest declares `credential_storage: memory_only` with
`wipe: page_unload_and_manual_clear`. A BYOK key is held only in the active tab's
memory: `inferenceStore.svelte.ts` writes `byokKey: ''` and `agents[*].key: ''`
on every `persist()` and drops stale keys on `restore()`, so no credential
reaches `localStorage`, `IndexedDB`, or Cache Storage. The key travels only in
the request's `Authorization: Bearer …` header. The profile without the secret
(mode, endpoint, model, per-agent slot) may persist in origin-scoped
`localStorage`.

`runAgentic()` then calls `preflightModel(policy, slots)` before the first Wasm
or model call. It refuses a router model absent from `supported_models`, a BYOK
slot when `*byok*` is not listed, and a known context window below
`min_context_tokens`. The deterministic **Compute Plan** path calls no model, so
it marks preflight done.

The shipped policy is `tool_calling: true`, `min_context_tokens: 8000`, and
`supported_models: ["gpt-4o-mini", "gpt-4.1-mini", "claude-sonnet-4-5", "*byok*", "*:free", "openrouter/*"]`.
The default proxy enforces its own `ALLOWED_MODELS` list (exact ids, wildcards
refused at boot) and returns `model_not_allowed` before any upstream request.

### 3. Consent gate

`consentGuard.ts` is the only consent path. It covers `mcp_discovery`,
`mcp_tool_call`, `peer_network_load`, and `write_local_site_action`. There is no
"remember my choice"; every boundary asks again, and a write or MCP dialog shows
the target and the exact JSON arguments. A peer redirect to another origin is
re-evaluated as a new destination. The MCP apply gate adds a second explicit
step for a `write` or `destructive` statement: `ConfirmActionModal.svelte`
shows the exact DDL, the classification, and the destination origin, with
`DRY-RUN EXPLAIN` selected by default. Each decision records
`consent_decision` and `user_consent_wait_ms`.

### 4. Local Wasm grounding

`web/src/lib/wasm/worker.ts` owns the module. The **Compute Plan** control and
the agent loop's `run_cost_model` call `compileSql` and `computePlan` in that
worker. **Run Stateful Batch (N statements)** calls `analyzeBatch` over a
`Database -> Schema -> Table` session catalog through `batchClient.ts`, which
validates both published schemas and enforces the 5-summary / 12 KiB ceiling.
The same result carries `effect_classification` per statement and a `risk`
note on a destructive `PlanSummary`. Every costed result also carries the
deterministic dialect answer (`detected_dialect`, `dialect_confidence`,
`dialect_cues`) and the classified `bottleneck` / `bottleneck_detail`; the
`detectDialect` RPC exposes the same detector for a SQL/DDL probe. The wasm
boundary never receives a credential, and it never returns SQL text or an AST.

Catalog imports are the same boundary: pasted DDL/CSV, uploaded `.sql`/`.csv`
files, and `.sql`/`.csv` entries inside a `.zip` all reach `parseCatalog` in
that worker. Each `.sql` file is classified first by `classifyScript`, whose
per-statement `classification` / `risk` drive the import notice; the importer
does not re-parse statement kinds in JavaScript. The ZIP reader is local and
dependency-free (store and deflate, 5 MB decompressed cap, encrypted entries
rejected), `ATTACH` URIs are stripped
in the browser and again in Go Wasm, and the session is mutated only after
every selected file parses.

### 5. Bounded orchestration

`orchestrator.ts` enforces `max_turns`, `max_agent_invocations`,
`max_delegation_depth`, `max_remote_calls`, and `max_run_ms`. An agent may
declare a tighter `max_turns` (the published agents use 4/2/2) and the
validator rejects a budget above the network ceiling. Each run owns one
`AbortController`, cancelled before a new turn starts. Delegation is checked
against `allow_delegation` and the target agent's input schema. Model streaming
uses SSE; a tool call is validated before dispatch. `activeCycle()` tracks the
current delegation stack, so `A -> B -> A` stops with `active delegation cycle`
while a repeated sequential `A -> B` is not treated as a cycle.

### 6. Fail-closed / `unknown_outcome` audit

Outcomes are recorded as `operation_outcome_status` (`success`, `failed`,
`cancelled`, `refused`, or `unknown_outcome`). A peer or MCP call that was
dispatched and then timed out is reported as `unknown_outcome` and is never
retried automatically; `peerTransport.ts`, `peerExecutor.ts`, and
`web/src/lib/mcp/client.ts` each implement that boundary. A refused MCP write
is counted in `destructive_statements_blocked_count`. The **WASM & BATCH TELEMETRY**
tab renders the published metric set and flags any metric emitted without a
declaration in `web/static/telemetry.json`. The export bundle's
`audit_receipt.json` records the same audit trail client-side, with
`credentials_included: false`.

## Verification

```bash
./scripts/verify.sh          # go vet/test, wasm build, public contracts, web tests, svelte-check, static build
node scripts/test_wasm.cjs   # loads the shipped .wasm and fails closed on bad methods/oversized payloads
VERIFY_E2E=1 ./scripts/verify.sh
```

`./scripts/verify.sh` runs `checkContractSet()` in `backend/internal/contracts`
and `validateContractSet()` is exercised by the web unit tests, so the manifest
and network are parsed as a pair rather than documented as one.
