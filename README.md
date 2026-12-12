![Dalangs-QueryPlan Banner](docs/banner.png)

# Dalangs-QueryPlan

<p align="center"><img src="assets/svg/logo.svg" alt="Dalangs QueryPlan logo" width="180" height="180" /></p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white" alt="Go 1.26" />
  <img src="https://img.shields.io/badge/TinyGo-0.45-00ADD8?logo=go&logoColor=white" alt="TinyGo 0.45" />
  <img src="https://img.shields.io/badge/WebAssembly-js%2Fwasm%20%C2%B7%201.6%20MiB-654FF0?logo=webassembly&logoColor=white" alt="TinyGo WebAssembly" />
  <img src="https://img.shields.io/badge/Goroutines-cooperative%20%2F%20Wasm-00ADD8" alt="Go goroutines in Wasm" />
  <img src="https://img.shields.io/badge/SvelteKit-3.4%20%C2%B7%20Svelte%205.59-FF3E00?logo=svelte&logoColor=white" alt="SvelteKit and Svelte" />
  <img src="https://img.shields.io/badge/JS%20runtime-ES%20modules%20%2B%20Worker-F7DF1E?logo=javascript&logoColor=black" alt="JavaScript runtime" />
  <img src="https://img.shields.io/badge/Node-24-339933?logo=node.js&logoColor=white" alt="Node 24" />
  <img src="https://img.shields.io/badge/AWS%20Lambda-provided.al2023%20%C2%B7%20x86__64-FF9900?logo=awslambda&logoColor=white" alt="AWS Lambda" />
  <img src="https://img.shields.io/badge/Profile-0.3%20Agentic%20Web-0F766E" alt="Profile 0.3" />
  <img src="https://img.shields.io/badge/Transport-SSE%20streaming-0F766E" alt="SSE streaming" />
  <img src="https://img.shields.io/badge/License-Apache%202.0-0F766E" alt="Apache 2.0" />
  <a href="https://github.com/fariswirakusuma/Dalangs-QueryPlan/security/code-scanning"><img src="https://github.com/fariswirakusuma/Dalangs-QueryPlan/actions/workflows/github-code-scanning/codeql/badge.svg" alt="CodeQL" /></a>
</p>

Dalangs-QueryPlan is a **Browser-Native Multi-Agent SQL Reasoner & Cost Workbench**: a SQL execution plan optimizer with a deterministic TinyGo/WebAssembly cost model and a three-agent orchestration runtime, built against the Worldwide Agentic Web MVP (Profile 0.3) specification.

The cost model runs inside the visitor's browser as a Local Site Action in a Web Worker. It understands a multi-database `Database → Schema → Table` session catalog, resolves 1/2/3-part table names, and can run an ordered batch of DDL and DML where later statements see the catalog earlier statements changed. A stateless Go Fiber proxy provides optional default inference. Agent orchestration, schema validation, and tool invocation execute client-side; the proxy persists no query text, catalog statistics, or credentials.

| Read next | Covers |
| --- | --- |
| [`docs/engine.md`](docs/engine.md) | Wasm worker, ABI, session catalog, hard limits, `PlanSummary`, and exactly which SQL planner pieces are shipped or deferred |
| [`docs/conformance.md`](docs/conformance.md) | 3 Tenets and 7 Interoperability Checks mapped to code, plus the 6-stage runtime lifecycle |
| [`docs/telemetry.md`](docs/telemetry.md) | Measured latency/memory figures, how to reproduce them from the panel, and every published metric |

## Screenshots

| Overview | Query & Batch Workbench |
| --- | --- |
| ![Overview](docs/screenshots/overview.png) | ![Query & Batch Workbench](docs/screenshots/optimization.png) |

| WASM & BATCH TELEMETRY | Inference / BYOK |
| --- | --- |
| ![WASM & BATCH TELEMETRY](docs/screenshots/telemetry.png) | ![Inference](docs/screenshots/inference.png) |

Banner source: [`docs/banner.html`](docs/banner.html). Industrial light instrument theme, captured on Chromium at 1440 px wide. Figma source: [Dalangs QueryPlan — UI & Motion](https://www.figma.com/design/RFWVJq1T807hHXz4wRbly7?node-id=7-2) (refreshed capture of this theme).

### Interaction design

The theme stays light and instrument-like, but the engine's activity is visible:

- **Agent loop:** the active agent pill gets a slow shimmer and a pulsing dot; completed agents lock to a green check; the arrow to the next agent pulses while streaming.
- **Streaming status:** the live line carries a blinking terminal cursor; completed trace cards rise in with a 200 ms transform/opacity transition and a teal left edge for LLM steps.
- **Plan cost:** before/after bars grow from zero with `scaleX`, then transition width when a new plan is computed; the cheaper bar carries a soft teal glow. The header pill names its own clock — `Wasm: 0.4 ms` for the deterministic local compute, `Agentic run: 20.6 s` for an LLM run — so it is never mistaken for SQL execution time.
- **Plan tree:** connector edges flow with a dashed offset, the bottleneck node pulses amber, and hovering a node raises it with a teal stroke and shadow.
- **Chrome:** the active tab underline scales in, the header has a navy gradient and a live inference dot, and panels lift on hover with a deeper elevation shadow.
- **Functional controls:** every panel `ⓘ` is a real click/keyboard/touch disclosure, not a hover-only tooltip; **Consult Peer Agent** uses the published GitHub Pages peer by default and reports `unknown_outcome` instead of retrying a timed-out call.

All motion is CSS/SVG only (no animation library) and collapses under `prefers-reduced-motion: reduce`.

## Runtime & versions

| Layer | Version / runtime |
| --- | --- |
| Go (proxy + tests) | **Go 1.26**, `CGO_ENABLED=0`; `go test ./...` still exercises every engine package on the host |
| Wasm engine | **TinyGo 0.45** `-target=wasm -opt=2 -no-debug` → `dalangs_cost.wasm` (**1.7 MiB** raw, **627 KiB** gzip) with TinyGo's matching `wasm_exec.js`, executed in a module Web Worker. The artifact test starts at **12 linear-memory pages (768 KiB)** |
| Wasm migration | The standard Go build produced a 5.1 MiB module / 1.37 MiB gzip and 2.7 MB linear memory; TinyGo cuts the module by ~67%, the gzipped download by ~57%, and the initial Wasm memory by ~72% without changing the JSON-RPC contract or the planner |
| Plan engine | Deterministic cost-based `Database → Schema → Table` session catalog: bushy join DP, physical Hash/Merge/IndexNestedLoop/Semi/Anti joins, composite/partial/expression index candidates, SARGability, projection pruning, LEFT-join elimination, and logical antipattern detection (correlated subquery, redundant join, repeated CTE scan, unguarded upsert) with rewrite savings. `compileSql` + `computePlan` serve the single-statement path; `analyzeBatch` runs ordered DDL/DML and returns only the top-5 `PlanSummary` items (≤ 800 bytes each, ≤ 12 KB total). Hard limits are in [`docs/engine.md`](docs/engine.md#hard-limits) |
| Goroutines | Go scheduler inside the single-threaded module Web Worker; cooperative goroutines, no OS threads. `go_goroutines` is exported in telemetry |
| Browser JavaScript | SvelteKit **3.4**, Svelte **5.59**, Vite **8.4**, ES modules + module Web Worker |
| Node (image build) | **Node 24** (`deploy/Dockerfile.frontend`) |
| Proxy | Go **Fiber 2.52** on `net/http`, SSE passthrough, no session or database |
| AWS Lambda | Container image on **`provided.al2023`**, **x86_64**, **256 MB**, **120 s**, **`ap-southeast-3` (Jakarta)**, unreserved concurrency (account minimum; reserve after a quota increase), `InvokeMode: RESPONSE_STREAM`, built with `-tags lambda.norpc` |
| Frontend hosting | Static SvelteKit (adapter-static) on Vercel; `nginx:1.29-alpine` for the local full-profile image |

## Architecture

![Dalangs-QueryPlan-Agentic architecture](assets/drawio/Architecture.png)

Editable diagram: [`assets/drawio/Architecture.drawio`](assets/drawio/Architecture.drawio). The source includes the SQL Assistant (UI) annotation; the exported PNG is the drawio layout.

Three zones:

- **Build and verification.** Go module in `backend/`, SvelteKit app in `web/`, one CI workflow.
- **Browser runtime.** SvelteKit UI, SQL Assistant, JavaScript agent runtime, Wasm worker, WASM & Batch Telemetry panel.
- **External boundaries.** Stateless proxy (`Dockerfile.lambda`, also runnable locally), visitor-supplied inference (BYOK), optional cross-origin peer agent, optional metadata-only MCP services.

The **SQL Assistant** is a UI capability, not a fourth network agent. It has its own
`sql_assistant` inference slot in the Inference dialog (default router or BYOK,
configured independently per task) and falls back to the default slot, then
`query_orchestrator`. `agent-manifest.json` and `dalangs_network.json` are
unchanged: the published delegation graph is still
`query_orchestrator` → `plan_detector` / `index_projector`, and the assistant has
no network identity and cannot be delegated to. See [`docs/assistant.md`](docs/assistant.md).

### Second-origin peer (Profile 0.3)

`web/static/peers/dba-policy/` is a complete peer bundle: `agent-manifest.json` plus `network.json` with two agents (`dba_policy_peer` → `index_auditor`). Serve it on a second origin locally:

```bash
node scripts/peer_site.cjs   # http://localhost:3031/dba_policy
```

Paste `http://localhost:3031/dba_policy` into **Peer network URL** and approve the consent dialog. Profile 0.3 reads the final path component as the network name (`dba_policy`) and derives `http://localhost:3031/agent-manifest.json`; a direct manifest URL also works. The `peer-second-origin.spec.ts` E2E proves the manifest/definition fetch, the local graph trace, and that the BYOK key is never sent.

The published peer is live on **GitHub Pages**, a second origin from the Vercel app:

```text
https://fariswirakusuma.github.io/dalangs-dba-policy/dba_policy
```

It returns the manifest with `Access-Control-Allow-Origin: *`; `agent-manifest.json`, `dalangs_network.json`, and `links.json` all reference that URL, so **Consult Peer Agent** works without typing a URL. The GitHub Pages repo is public and contains only the two public artifacts.

### MCP Database Connector

The MCP bridge is a **metadata-only** JSON-RPC client for a local or remote MCP server. It exposes two read-only tools: `introspect_catalog` (databases, schemas, tables, columns, and indexes) and `explain_plan` (plan metadata for a statement or table without writing; the demo endpoint returns catalog-derived metadata and no cost). Discovery performs `initialize`, `notifications/initialized`, and paginated `tools/list`; it requires explicit consent before any network contact, and every `tools/call` asks again while showing the destination origin, the tool, and the exact JSON arguments. The default mode is read-only. The destination-scoped credential store in the `sly_data` layer (`SlyCredentialStore`) is keyed to the exact endpoint, so a token is attached only to that server's request and never reaches the LLM router, a peer, telemetry, or a log.

`Apply via MCP (Requires Confirmation)` shows the exact DDL, its classification, and the destination origin, and defaults to `DRY-RUN EXPLAIN`, which calls `explain_plan` with `dry_run: true` and executes nothing. The bridge exposes no write tool: confirming a `write` or `destructive` statement is refused and counted in `destructive_statements_blocked_count`; nothing is dispatched. A call that left the browser and then timed out is reported as `unknown_outcome` and is never retried automatically. OAuth-protected servers fail closed because this build does not acquire MCP credentials. A discovered metadata tool is registered with the agent loop, and every model-initiated call still passes through the same schema check and consent gate; cost reasoning remains grounded in the local site action `run_cost_model`.

**Demo endpoint.** The network declares a built-in server at the relative path `/api/mcp` (`mcp.servers`), which the browser resolves against the same API base it uses for `/api/chat`, so the demo works on Vercel and against the local proxy. `POST /api/mcp` is a stateless JSON-RPC 2.0 endpoint served by the app's proxy on the same origin as `/api/chat`, answering `initialize`, `tools/list`, and `tools/call` for `introspect_catalog` and `explain_plan` from `backend/internal/proxy/mcp_fixture.json` (presets `warehouse_mesh` and `ecommerce`).

`explain_plan` **does not compute cost**. It returns catalog-derived plan metadata for one table and no cost field exists in the response: `database`, `schema`, `table`, `rows`, `pageSize`, `accessPath` (`IndexScan` when the table declares an index, else `SeqScan`), `indexes` (`{name, columns, unique}`), `columns` (count), and a `note` that names the browser Wasm engine as the cost authority. It is not a SQL `EXPLAIN`: `preset` and `table` select a fixture table, not a statement. `preset` defaults to `warehouse_mesh` and `table` to the preset's first table; the same input returns the same bytes. Cost reasoning still comes only from the local site action `run_cost_model`.

The handler forwards nothing upstream, reads no URL or credential from the request or the environment, executes no SQL, and adds no SSRF surface. Discovery and every call still require explicit consent through the same dialog. A real third-party MCP server can still be entered by URL and stays behind that same gate.

### Safe Migration & Audit Export Bundle

The **Export SQL & Audit Bundle** control opens a menu; every choice is built in the browser. There is no server round trip and no credential in any file.

| Menu choice | Download |
| --- | --- |
| **Bundle (.zip)** (first and recommended) | One `dalangs-sql-audit.zip` holding `migration_up.sql`, `migration_down.sql`, `schema.sql`, and `audit_receipt.json` (the schema file is included whenever the active catalog yields one). `web/src/lib/export/zip.ts` writes a store-only ZIP (method 0, CRC32) with no dependency and no compression, so the archive stays inspectable and one download avoids the browser blocking three sequential downloads. |
| **Separate files** | `migration_up.sql`, `migration_down.sql`, and `audit_receipt.json` as three individual downloads. |
| **`migration_up.sql`**, **`migration_down.sql`**, **`audit_receipt.json`** | Any one file on its own. |
| **`schema.sql`** | DDL regenerated from the active catalog, honouring each database's dialect — explicitly **not** the original imported DDL text. |

| File | Contents |
| --- | --- |
| `migration_up.sql` | Accepted `CREATE INDEX` statements (or the candidate's own DDL), in the order the plan recommends. Only candidates with `CostReductionPct > 0` are included: Go Wasm drops every `<= 0` reduction, so a 0% candidate can never reach a migration file |
| `migration_down.sql` | The inverse of `migration_up.sql` (`DROP INDEX`), in reverse order |
| `audit_receipt.json` | `bundle_version`, `profile`, `generated_at`, `dialect`, `plan_summary`, `plan` (`before_cost`, `after_cost`, `delta_percent`, access paths), accepted and rejected candidates, the two migration filenames, `model` (`mode`, `model`, `router`), `audit_trail`, and `credentials_included: false` |
| `schema.sql` | `CREATE DATABASE` / `CREATE SCHEMA` / `CREATE TABLE` plus every index in the active session catalog — the same statistics the Wasm engine costed (`web/src/lib/export/schema.ts`). Declared column types are copied; an undeclared type gets the dialect default (`text`, `TEXT`, `String`), and identifiers are quoted per dialect |

`migration_up.sql` and `schema.sql` are not the same list: the migration contains only accepted indexes that measurably reduce cost, while `schema.sql` describes the whole active catalog, including indexes that were never candidates. The receipt picks explicit fields only and redacts credential-shaped keys and values, so a key or token cannot be carried out even if a caller passes a larger audit object. There is no key, token, raw `sly_data`, or catalog statistic beyond what `PlanSummary` already publishes. `schema.sql` is a semantic reconstruction, not a byte-for-byte copy: the original imported DDL text is not retained in the session.

## Repository layout

```text
backend/                 Go module
  cmd/server             stateless proxy binary (local, compose, container smoke)
  cmd/lambda             the same proxy on the Go Lambda runtime, SSE streaming
  cmd/wasm               syscall/js shim exposing rpc.Handle as globalThis.dalangsCall
  internal/batch         stateful Database → Schema → Table batch, limits, PlanSummary pruner
  internal/catalog       DDL and CSV parsing, statistics model, 512 KiB input cap
  internal/sqlparse      lexer, scoped AST, lowering to a numeric plan spec
  internal/cost          deterministic plan costs, what-if projection, DDL export
  internal/rpc           JSON-RPC envelope, method dispatch, wasm_worker metrics
  internal/contracts     contract set validation (runs under `go test`)
  internal/proxy         Fiber app, origin guard, SSE relay
  internal/lambdahost    Function URL event replay for response streaming
  internal/middleware    rate limiting, recovery, security headers
contracts/openapi.yaml   HTTP contract for the proxy
web/                     SvelteKit app (Vercel root directory)
  src/lib/types          types for the published JSON, rpc.Meta, and plans
  src/lib/wasm           module worker and monotonic-id bridge
  src/lib/agents         validation, agent loop, consent, sly_data, peer runtime
  src/lib/components     presentation components
  static/                published contracts, presets, peers, schemas, wasm artifact
  vercel.json            CORS and security headers for the static root
deploy/                  Dockerfiles, compose file, nginx config, SAM template
scripts/                 build, verification, smoke and end-to-end scripts
docs/                    engine, conformance, and telemetry notes
```

## Contracts

| File | Scope | Contents |
| --- | --- | --- |
| `web/static/agent-manifest.json` | Public identity, read by browsers and external agents | Network id, front agent, declared limits, local site action, `model_policy`, BYOK storage policy, MCP capability (`consent_required: true`, read-only `introspect_catalog`/`explain_plan`, demo server entry `mcp.servers: ["/api/mcp"]`), peer links, published CORS documents |
| `web/static/dalangs_network.json` | Agent topology and orchestration rules | Resolved Neuro SAN `tools` agent list (`function.description`, instructions, sub-tools), `actions`, `mcp` (`servers`, `tools`, `mode`), schemas, limits, peers, `sly_data` |
| `web/static/schemas/batch-request.schema.json` | Input contract for `analyzeBatch` | `databases` (`name`, `dialect` including `duckdb`, `schemas`), `statements`, `default_database`, `default_schema`, `search_path`, `commit`; response defs for `effect_classification` and `discovered_databases` |
| `web/static/schemas/plan-summary.schema.json` | Compact batch result summary | `statement`, `kind`, `tables`, `plan`, `cost`, `rows`, `bottleneck`, `detected_dialect`, `dialect_confidence`, `dialect_cues`, `bottleneck_detail`, `cross_database`, `recommended_ddl`, `note`, `risk` |
| `contracts/openapi.yaml` | HTTP surface between the browser and the proxy | `/healthz`, `/api/chat` (SSE framing), `/api/mcp` (JSON-RPC 2.0 demo server), status codes |
| `web/static/schemas/local-site-action.schema.json` | Local Site Action envelope | `run_cost_model` request (`id`, `method`, `params`), response, and `meta` fields |
| `web/static/telemetry.json` | Metric vocabulary for the worker and the runtime | Metric names, units, emitter |

The two batch schemas are published under `/schemas/` and covered by the `web/vercel.json` CORS rule for `/schemas/:file`. `agent-manifest.json` itself is served at the origin root with `Access-Control-Allow-Origin: *`, so an external runtime can locate the network without calling the app.

The files are validated as one set. `validateContractSet()` in `web/src/lib/agents/validator.ts` runs before the runtime is constructed; `checkContractSet()` in `backend/internal/contracts` runs under `go test`. Both reject the deployment when the manifest and the network disagree on the front agent, a limit, the local site action artifact or transport, or the peer list, and when the manifest stops publishing a document the app fetches. The TypeScript validator also rejects an out-of-policy `model_policy` (`tool_calling` must be true, `min_context_tokens` positive, `supported_models` non-empty) and an unknown BYOK storage mode. Validation failures block execution before the first model call or worker boot.

## Browser runtime

| Layer | Path | Behaviour |
| --- | --- | --- |
| Wasm bridge | `web/src/lib/wasm/` | Module worker fetches and instantiates `dalangs_cost.wasm` with `wasm_exec.js`, waits for `globalThis.dalangsCall`, and posts a `ready` message. Each request carries a monotonic id; responses older than the latest id are dropped and only one call is in flight. `ready()` resolves after boot, so the first call excludes module fetch/instantiation. |
| Plan engine | `backend/internal/batch`, `backend/internal/cost`, `backend/internal/sqlparse` | `parseCatalog` imports DDL/CSV (512 KiB cap); `compileSql` + `computePlan` cost one statement for the editor; `analyzeBatch` runs an ordered batch over an ephemeral `Database → Schema → Table` catalog. See [`docs/engine.md`](docs/engine.md). |
| Agent runtime | `web/src/lib/agents/` | Contract validation, JSON Schema checks on inputs and outputs, model-policy preflight, bounded loop (`max_turns` with an optional tighter per-agent budget, `max_agent_invocations`, `max_delegation_depth`, `max_remote_calls`, network-scoped `max_run_ms`), an active-delegation cycle guard, `AbortController` cancellation, `sly_data` filtering, redirect consent, and `unknown_outcome` reporting for dispatched calls that time out. |
| MCP & export | `web/src/lib/mcp/`, `web/src/lib/export/` | Metadata-only client with a closed `introspect_catalog`/`explain_plan` allowlist and destination-scoped credentials; the apply gate defaults to `DRY-RUN EXPLAIN`. Client-side `migration_up.sql`, `migration_down.sql`, `schema.sql`, and `audit_receipt.json`. |
| UI | `web/src/routes/`, `web/src/lib/components/` | Catalog scope bar, `Database → Schema → Table` tree, paste/upload/zip import, SQL editor, before/after plan comparison, agent trace, consent dialog showing target and arguments, WASM & Batch Telemetry panel rendered from `web/static/telemetry.json`. |

The main tab is **Query & Batch Workbench**. **Compute Plan** stays deterministic and local; **Run Agentic Reasoning** streams the same plan through the three-agent loop; **Run Stateful Batch (N statements)** calls `analyzeBatch`. `query_orchestrator` is the front agent. Delegation to `plan_detector` and `index_projector` is declared per agent in the network definition, and every tool call passes through the runtime for schema validation before execution.

Each of the three agents can use its own inference endpoint. In the Inference dialog an agent either inherits the default slot or declares a router or BYOK endpoint and model. A run whose agents used different slots reports mode `mixed`; the trace records the mode per invocation.

BYOK ships provider presets for **OpenRouter** (the default), **OpenAI**, **Groq**, **Mistral**, and **Together**, plus a **Custom endpoint** option. The endpoint and model remain editable, so any OpenAI-compatible provider that permits browser CORS works; the key must belong to the selected provider.

![BYOK verified](docs/screenshots/byok-verified.png)

*BYOK verified on a real run: `network validated`, `inference · byok`, and all three agents on `BYOK · openai/gpt-4o-mini`; no key is visible.*

### SQL Assistant

The **SQL Assistant** is a collapsible panel in the right column of **Query & Batch Workbench**. It answers SQL, execution-plan, index, and database-engineering questions grounded in the active catalog: a compact table/column/type/index block capped at 4,096 characters (the tables referenced by the active SQL first), the detected dialect, the active SQL capped at 1,200 characters, and the engine's **PlanSummary** capped at 800 characters, with the last six messages. It **never calculates** costs, selectivity, join order, or index size and **never executes SQL**: numbers must come verbatim from the engine summary, otherwise it asks the visitor to run **Compute Plan**. Off-topic requests get a one-sentence refusal. It uses the active inference slot — the default router or the visitor's BYOK endpoint — and a BYOK key travels only in the `Authorization` header, never in a prompt, trace, or telemetry record.

Returned SQL arrives in fenced `sql` blocks with **Load into SQL Editor**; loading never executes anything. The panel is a UI capability, not a fourth agent: `agent-manifest.json` and `dalangs_network.json` are unchanged and the published graph stays three agents. It has no separate model preflight, router turns inherit the 700-token cap, and BYOK is bounded by the 115 s turn limit. See [`docs/assistant.md`](docs/assistant.md).

### Plan engine and batch analysis

The wasm module is the only place cost math runs. Its request envelope is `{id, method, params}` and its response is `{id, result, error, meta}`; `meta` carries the `wasm_worker` metrics declared in `web/static/telemetry.json`.

- **Session catalog.** `Database → Schema → Table`, with an optional dialect profile per database (`postgres`, `mysql`, `sqlite`, `clickhouse`, `bigquery`, `snowflake`, `duckdb`). A table may be named as `table`, `schema.table`, or `db.schema.table`; the default database/schema and `search_path` resolve a short name. An ambiguous name fails closed instead of picking the first match.
- **DuckDB profile.** `duckdb` is the only columnar profile: columnar projection width, zonemap pruning on declared partition keys, a vectorized hash-join spill penalty above the 64 MiB build budget, and an extra `1.25` `ATTACH` factor on cross-database joins. PostgreSQL, MySQL, SQLite, and SQL Server keep row-store costs with their own page size and heap/rowid fetch charge. See [`docs/engine.md`](docs/engine.md#physical-profiles).
- **DDL import surface.** `ATTACH '<path>' AS <name> [(TYPE <dialect>)]`, `USE`, `CREATE DATABASE`, and `CREATE SCHEMA` mount databases in the session catalog without opening a file. The `ATTACH` target is parsed for its database name only: userinfo and credential-looking query parameters are stripped in the browser before the script is sent and again in Go Wasm before any label is stored, and the target is capped at 512 bytes. Beyond 256 mounted databases, extra declarations are returned in `discovered_databases[]` instead of failing the import.
- **Stateful and ephemeral.** `analyzeBatch` applies ordered DDL (`CREATE`/`DROP TABLE`, `CREATE`/`DROP INDEX`, `CREATE`/`DROP SCHEMA`, `ALTER TABLE ADD/DROP COLUMN`, `TRUNCATE`) and DML (`INSERT`) to a session copy. A later statement sees the change. Nothing is returned as a catalog unless the request sets `commit: true`.
- **Effect classification.** Every supported statement result carries `effect_classification` (`read`, `write`, or `destructive`). `DROP`, `TRUNCATE`, `UPDATE`/`DELETE` without `WHERE`, and `ALTER TABLE ... DROP COLUMN` are simulated on the ephemeral catalog, never executed, and carry a `risk` note in their `PlanSummary`.
- **Cross-database joins.** A query block that touches more than one database is multiplied by `1.5` per extra database and flagged `cross_database` with a note in its `PlanSummary`; a DuckDB block adds the `ATTACH` factor.
- **Row estimate floor.** A `PlanSummary` never reports `rows: 0` for a non-empty table: an estimate that rounds below one is presented as `1`, while a genuinely empty table or a statement that returns nothing stays `0`. The floor is presentation of the existing estimate; the cost math is unchanged.
- **Hard limits.** 5 MiB of SQL, 500 statements, nesting depth 16, 256 databases in the request, 32 schemas per database, 8,192 tables per schema, 32 relations per query block, and a 512-byte `ATTACH` target. Limits are checked before the bounded work and reported with `E_LIMIT_*` codes. Only the top-5 `PlanSummary` items leave the module, at most 800 bytes each and 12 KB in total.

#### Dialect detection and physical cost rules

`detectDialect`, `computePlan`, and `analyzeBatch` share one deterministic detector. It scores weighted SQL and DDL markers (`jsonb`, `ENGINE=InnoDB`, `read_parquet`, `WITHOUT ROWID`, `IDENTITY(1,1)`, bracket identifiers, `TOP n`), then falls back to declared column types and a catalog-declared dialect (confidence `0.5`); no evidence reports `postgres` with confidence `0`. An explicit `dialect` wins with confidence `1`, always with a cue that says so. The same result carries at most five `dialect_cues`, a `dialect_confidence` in `0..1`, and one engine-specific `bottleneck_detail`.

| Dialect | Physical rule in the cost model |
| --- | --- |
| PostgreSQL | 8 KiB heap pages, a `0.5` heap-fetch charge after an index probe, a `0.15` visibility-map check on an index-only scan, and `INCLUDE (...)` covering indexes. |
| MySQL (InnoDB) | 16 KiB pages; tables are clustered by primary key, so a secondary index carries the PK implicitly. Each match pays one clustered lookup, and no separate covering candidate is proposed because the PK is already in the key. |
| DuckDB | Columnar row groups on 8 KiB pages: a scan reads only the referenced columns, zone maps prune declared partition keys, a hash join above the 64 MiB build budget pays the `1.25` spill factor, and no B-tree/ART index is recommended. |
| SQLite | 8 KiB pages and a rowid lookup after the index probe; the covering candidate appends the projected column to the key because SQLite has no `INCLUDE`. |
| SQL Server | 8 KiB pages with a key/RID lookup after a nonclustered seek, and `INCLUDE (...)` covering indexes. |

`bottleneck` is one of `MISSING_INDEX`, `FULL_SCAN_OPTIMAL`, `WRITE_AMPLIFICATION_REJECT`, `NON_SARGABLE_PREDICATE`, `CORRELATED_SUBQUERY`, `REDUNDANT_JOIN`, `REPEATED_SUBQUERY_SCAN`, `UNGUARDED_UPSERT`, or `NONE`. The classifier is a pure function of the scored workload and a shape check on the statement, and it tests in this order: unguarded upsert, non-sargable predicate, correlated subquery, redundant join (including a pass-through chain whose middle table only bridges other `ON` clauses), repeated subquery scan, write-heavy table (`>= 500` row changes/s with no candidate or less than `20%` read gain), then the columnar rule: a selective equality/range predicate is `MISSING_INDEX` with DuckDB zone-map/sorted-projection advice even though no B-tree candidate is proposed, while only an unfiltered aggregation is `FULL_SCAN_OPTIMAL`. After that come any candidate that lowers cost (`MISSING_INDEX`), a scan with no candidate, and finally `NONE`. A rewritten plan is costed as well, so `Delta %` is positive whenever the rewrite removes work; `NONE` is emitted only when none of these rules fires. Three-part `db.schema.table` names resolve through the same catalog with their real row counts, columns, and indexes, so a federated lookup is never costed as an empty default table.

| Preset | Expected `bottleneck` |
| --- | --- |
| `ecommerce_scale` (default; app boots here) | — |
| `pg_enrollment_oltp` | `MISSING_INDEX` on a selective PostgreSQL OLTP join |
| `mysql_inventory_innodb` | `MISSING_INDEX` with the InnoDB clustered-PK lookup detail |
| `duckdb_event_warehouse` | `FULL_SCAN_OPTIMAL` from columnar zone maps |
| `sqlite_sensor_log` | `WRITE_AMPLIFICATION_REJECT` on a write-heavy table |
| `tsql_orders_year` | `NON_SARGABLE_PREDICATE` from `YEAR(date_column) = ...` |
| `pg_point_lookup` | `NONE`, already optimal: a single-row primary-key lookup on `orders` |
| `pg_antipattern_rewrites` | `CORRELATED_SUBQUERY`, `REDUNDANT_JOIN`, `REPEATED_SUBQUERY_SCAN`, and `UNGUARDED_UPSERT` across four statements |
| `duckdb_20db_800tables` | `REDUNDANT_JOIN` / `MISSING_INDEX` / `NON_SARGABLE_PREDICATE` across the 12-statement federated batch |
| `warehouse_mesh` | — |

The preset bar covers the five cost-derived `bottleneck` outcomes: `MISSING_INDEX` (`pg_enrollment_oltp`, `mysql_inventory_innodb`), `FULL_SCAN_OPTIMAL` (`duckdb_event_warehouse`), `WRITE_AMPLIFICATION_REJECT` (`sqlite_sensor_log`), `NON_SARGABLE_PREDICATE` (`tsql_orders_year`), and `NONE` (`pg_point_lookup`). `pg_antipattern_rewrites` is the one-click tour of all four logical-antipattern outcomes, and `duckdb_20db_800tables` exercises pass-through chains and selective lookups across three-part `db.schema.table` names.

The **Compute Plan** control accepts SELECT plus DML/DDL statements (UPDATE, DELETE, INSERT, MERGE, REPLACE, UPSERT, CREATE VIEW/MATERIALIZED VIEW, DROP, TRUNCATE, ALTER); write and destructive statements are simulated on the ephemeral catalog and never executed. It uses `compileSql` + `computePlan` for one statement; the **Run Stateful Batch (N statements)** control runs `analyzeBatch` through `web/src/lib/agents/batchClient.ts`, which resolves the published schemas, validates the request, and rejects a sixth summary or a payload over 12 KiB instead of truncating it. [`docs/engine.md`](docs/engine.md) lists the SQL subset, bushy join-ordering/physical-operator strategy, composite/partial/expression index rules, and the remaining limits (what-if replay only for simple blocks).

### Workbench visual language

The surface is a database inspection tool, not a dashboard: 6 px corners, a `1px` `slate-300/80` border, a `#F4F5F7` canvas behind white panels, and `font-mono tabular-nums` on every cost, row, page, duration, and byte figure so before/after columns line up.

| Colour | Means |
| --- | --- |
| Emerald / teal | Deterministic local compute: Go Wasm, `IndexScan`, accepted or applied index, cost reduction |
| Indigo | Generative reasoning: the agentic network and its SSE stream, **Run Agentic Reasoning** |
| Amber | Warning and guard: deterministic fallback, consent gate, write/destructive guard |
| Rose | The dominant bottleneck, e.g. an unindexed `SeqScan` |

`Plan cost` shows a compact metric strip — `Baseline Cost`, `Projected Cost`, `Delta %`, `Bottleneck`, `Summary Bytes` — and one closed **Inspect raw PlanSummary JSON** disclosure, instead of printing the same JSON twice. Each node in `EXECUTION PLAN TREE` carries its `% of total cost` badge and a 4 px left accent: rose for the dominant unindexed scan, emerald for an `IndexScan`.

**Apply to Catalog** adds a ranked candidate to the local catalog store and recomputes the plan; it is catalog state only and executes nothing on a database. The Go Wasm verifier drops every candidate whose projected cost reduction is `<= 0`, and the table disables the control for any non-positive row it is handed, so a 0.0% candidate cannot be applied. An empty list renders *No further index improves this plan*, meaning no single, composite, or covering index the model evaluated lowers the cost.

### Catalog scope and import

The **Catalog** panel is one hierarchy: a scope bar with `X Databases · Y Schemas · Z Tables`, an active-scope breadcrumb (`DB: <name> [<dialect>] → Schema: <name>`), `+ Attach DB`, `+ Add Schema`, and the table list as a collapsible `Database → Schema → Table` tree. A single database auto-expands with its schemas; a multi-database catalog starts collapsed. `+ Attach DB` adds an empty database (with a dialect) and `+ Add Schema` adds an empty schema to the active database; both are session state and mount nothing.

**Import or attach schema** accepts pasted DDL/CSV or uploaded `.sql`, `.csv`, and `.zip` files, including drag-and-drop. A ZIP is read by a zero-dependency reader (`web/src/lib/catalog/zipReader.ts`) that supports store (method 0) and deflate (method 8 via `DecompressionStream`), rejects encrypted entries and ZIP64/multi-disk archives, and enforces a 5 MB decompressed cap both from the entry header and while the stream is read. Only `.sql` and `.csv` entries are imported. Every file is parsed in the Web Worker before anything changes, so a bad file imports nothing. Choose **Replace active catalog** to adopt the parsed tables, or **Merge / Attach into session** to add only tables that are not already present. A script that declares more than 16 databases opens the selective mount picker instead of failing.

### Sample SQL Files

`samples/` holds schema, query, seed, CSV, and federation fixtures for MySQL, PostgreSQL, DuckDB, SQLite, and SQL Server. [`samples/README.md`](samples/README.md) indexes every file with its engine, statement type, expected bottleneck, and import steps. [`samples/heavy/`](samples/heavy/README.md) adds opt-in stress fixtures — a 200-database / 2,002-table DuckDB catalog, 10–12 table joins per dialect, a 500-statement batch, and destructive scenarios — deliberately kept out of Quick Launch. The two MySQL files remain the smallest end-to-end path: nine InnoDB tables, then a five-table join over `orders`, `customer`, `dining`, `waiter`, and `manager`, filtered to `order_status = 'COMPLETED'` from December 2026.

1. **Schema:** `Catalog → Import or attach schema → Upload files → Import files`, choose `samples/mysql_restaurant_schema.sql`, then **Replace active catalog**. The importer detects the engine (`MySQL (InnoDB)`) from the DDL, so no dialect has to be chosen by hand. **Merge / Attach into session** adds only tables that are not already present, and only when the active catalog uses the same engine; a different engine is refused instead of mixing physical profiles.
2. **Query:** `Query → Load query .sql`, choose `samples/mysql_restaurant_query.sql`, then **Compute Plan**.

The other engines follow the same two steps with their matching schema/query pair. Each query file holds one statement and avoids `ORDER BY`, `LIMIT`, `OFFSET`, and `TOP`, which the parser rejects.

The importer reads only schema DDL from a `.sql` file: `SELECT` statements are ignored, and a file with no `CREATE TABLE` produces no tables. Nothing from any sample is executed against a database; destructive statements are simulated on the ephemeral catalog and never run.

### Profile 0.3 conformance

The runtime follows six stages: **discovery**, **model policy preflight**, **consent**, **local Wasm grounding**, **bounded orchestration**, and **fail-closed / `unknown_outcome` audit**. [`docs/conformance.md`](docs/conformance.md) maps each stage to its code path and maps the implementation to the 3 Tenets and the 7 MVP Interoperability Checks.

### Measured local execution

On the development machine (Chromium), a catalog query measured **70.2 ms** end to end after the TinyGo migration: **31.8 ms** inside the Wasm module and **38.4 ms** of JS/Worker bridge overhead. The Wasm-side footprint is **~1.3 MB**: **0.77 MB** linear memory (12 × 64 KiB pages) and **0.56 MB** heap; the standard-Go build used 2.7 MB linear memory and 0.5 MB heap for the same query.

These are one machine's measurements, reproduced from the **WASM & BATCH TELEMETRY** panel, not a benchmark guarantee. [`docs/telemetry.md`](docs/telemetry.md) gives the exact steps and the metric names behind each number.

## Security properties

- **Origin allowlist.** The proxy rejects unlisted origins with `403` before rate limiting or any upstream call. Wildcards are rejected at boot.
- **Consent.** MCP discovery, every MCP tool call, cross-origin peer loading, a peer redirect to another origin, and write actions each require an explicit decision. The dialog displays the target origin, tool, and arguments.
- **`sly_data`.** Private context is deny-by-default at the peer boundary. `web/src/lib/agents/slydataGuard.ts` rejects undeclared fields and credential-shaped names or values; only fields scoped `peer_allowed` are exported to a peer.
- **Model policy.** `inference.model_policy` publishes `tool_calling: true`, `min_context_tokens: 8000`, and a `supported_models` list that includes the literal `*byok*` entry for visitor-selected endpoints. `validateManifest()` rejects a malformed policy at boot, and `preflightModel()` refuses an unlisted router model, a BYOK slot when `*byok*` is absent, or a known context window below the floor before the first model call. The default proxy enforces the same idea server-side: `ALLOWED_MODELS` is an exact list (wildcards are refused at boot), and an unlisted model gets `model_not_allowed` before any upstream request.
- **BYOK credentials.** The manifest declares `credential_storage: origin_scoped_local_storage` with `wipe: delete_control`. Profiles, including the key, persist in origin-scoped `localStorage` (`web/src/lib/state/inferenceStore.svelte.ts`); the Inference dialog exposes **Clear keys** and **Clear key & profile**. The key is sent only to the visitor's endpoint, excluded from `sly_data`, telemetry, peer requests, and logs, and the default proxy route never receives it.
- **MCP write gate.** The metadata bridge has no write tool. `Apply via MCP (Requires Confirmation)` shows the exact DDL, classification, and origin, defaults to `DRY-RUN EXPLAIN`, and refuses a confirmed write or destructive statement without dispatching it (`destructive_statements_blocked_count`).
- **Export bundle.** `migration_up.sql`, `migration_down.sql`, `audit_receipt.json`, and `schema.sql` are built in the browser; the ZIP carries all four when the catalog yields a schema file. `migration_up.sql` holds only accepted indexes with `CostReductionPct > 0`; `schema.sql` describes the whole active catalog. The receipt redacts credential-shaped keys and values and declares `credentials_included: false`. The ZIP writer is dependency-free and store-only.
- **Outcome reporting.** A peer or MCP call that was dispatched and then timed out is reported as `unknown_outcome` and is not retried automatically.
- **Image boundary.** `deploy/Dockerfile.backend` copies `backend/cmd/server` plus `backend/internal/proxy`; `deploy/Dockerfile.lambda` copies `backend/cmd/lambda` plus the same proxy. The Wasm engine is absent from both images: an import of `backend/internal/batch`, `backend/internal/cost`, `backend/internal/catalog`, `backend/internal/rpc`, or `backend/internal/sqlparse` from either entrypoint fails the image build.

### SAST (CodeQL)

Static Application Security Testing runs on every push and pull request through GitHub's CodeQL **default setup**. It analyzes the three languages in this repository: **Go**, **JavaScript/TypeScript**, and the **GitHub Actions** workflows.

- Code scanning results: <https://github.com/fariswirakusuma/Dalangs-QueryPlan/security/code-scanning>
- CodeQL workflow runs: <https://github.com/fariswirakusuma/Dalangs-QueryPlan/actions/workflows/github-code-scanning/codeql>

The latest analysis (run [`47111353599`](https://github.com/fariswirakusuma/Dalangs-QueryPlan/actions/runs/47111353599)) completed all language jobs with **0 open alerts**. The three initial findings were fixed in code: missing workflow permissions, and the Lambda shim's request-forgery alert (the Function URL path/method now come from a fixed `/api/chat` + `/healthz` allowlist; no user-controlled value can choose the network target). Workflow actions are pinned to full commit SHAs and the workflow declares `permissions: contents: read`.

## Development

```bash
# TinyGo 0.45 is required for the browser artifact: https://tinygo.org/getting-started/install/
./scripts/verify.sh                        # go vet/test, TinyGo wasm build, contracts, web tests, svelte-check, static build
./scripts/build_wasm.sh                    # web/static/dalangs_cost.wasm + TinyGo wasm_exec.js
node scripts/test_wasm.cjs                 # execute the artifact outside the browser
./scripts/dev.sh                           # proxy container + SvelteKit dev server
(cd web && npm install && npm run dev)     # http://localhost:3030
./scripts/run_local_proxy.sh               # proxy on :9090 with Lambda caps
(cd backend && go test ./internal/...)
```

The frontend listens on `3030` and the proxy on `9090`. Ports are overridable with `WEB_PORT` and `PORT` (compose) or `DALANGS_WEB_PORT` and `DALANGS_PROXY_URL` (Vite). Vite runs with `strictPort: true`, so a port conflict fails instead of moving to a port the proxy does not allow.

Without `UPSTREAM_KEY` the proxy answers `503` on `/api/chat`. In that configuration the three agents run deterministically from the Wasm plan and the UI reports `deterministic · no credential`.

## Containers and deployment

```bash
docker compose -f deploy/docker-compose.yml --profile full up --build --wait   # proxy + built frontend
./scripts/run_local_proxy.sh --wait                                            # proxy only
VERIFY_CONTAINERS=1 ./scripts/verify.sh                                        # build images, check boundary and YAML
sam build --template deploy/template.yaml && sam deploy --guided --region ap-southeast-3
```

`deploy/Dockerfile.backend` runs the proxy under the Lambda-equivalent caps: 256 MB, 0.25 vCPU, read-only root filesystem. Its healthcheck invokes the binary (`/server -healthcheck`) because the distroless image has no shell or curl.

`deploy/Dockerfile.frontend` builds the static SvelteKit output in a `node:24-alpine` stage and serves it from nginx with `application/wasm` and a `200.html` fallback. In the full compose profile the browser calls same-origin `/api/chat` and nginx forwards it to the proxy container; elsewhere `VITE_API_BASE` is a build argument that sets the proxy origin the browser calls. `VITE_*` values are **public client-side config** (they ship in the bundle) and must be stored as Vercel **Config**, never as a Secret; `UPSTREAM_KEY` never goes in a `VITE_*` variable.

`deploy/template.yaml` deploys the Lambda image behind a Function URL in `InvokeMode: RESPONSE_STREAM`. Function-level CORS is not configured; the Fiber origin guard is the only CORS authority. `cmd/lambda` is the function itself (no adapter extension): it replays each Function URL event onto the Fiber app over a loopback socket, so `/api/chat` still streams SSE frames instead of buffering the completion. The Function URL source IP becomes the rate-limit key over that loopback hop.

### Production pre-flight

The frontend origin has one source of truth: `network.origin` in `web/static/agent-manifest.json`. `./scripts/verify.sh` fails when `deploy/template.yaml` allows a different origin, so a domain change is always two edits plus a green run.

```bash
# 1. Proxy: 256 MB, 3 reserved concurrency, no database, no session.
sam build --template deploy/template.yaml
sam deploy --guided --region ap-southeast-3   # AllowedOrigins=..., UpstreamKey=...

# 2. Frontend: Vercel Root Directory = web/, build variable
#    VITE_API_BASE=https://<function-url>   (public Config, never a Secret)
#    (the same origin must be in AllowedOrigins)

# 3. Static contracts are readable cross-origin: web/vercel.json sends
#    Access-Control-Allow-Origin: * for /agent-manifest.json, /dalangs_network.json,
#    /links.json, /telemetry.json, /presets/:file, /peers/:path* and /schemas/:file.
#    go test ./internal/contracts fails when a published document has no such rule.

# 4. Caps and statelessness: the function is MemorySize 256 with a read-only,
#    no-database design; docker compose applies the same limits locally, so
#    `docker stats` and scripts/container_smoke.sh are the local proof.
```

After deploying, prove the deployed pair rather than the local one:

```bash
curl -sI -H 'Origin: <frontend origin>' https://<function-url>/healthz
curl -s -o /dev/null -w '%{http_code}\n' -X OPTIONS \
  -H 'Origin: <frontend origin>' -H 'Access-Control-Request-Method: POST' \
  https://<function-url>/api/chat                       # expect 204
curl -s -o /dev/null -w '%{http_code}\n' -X OPTIONS \
  -H 'Origin: https://example.invalid' https://<function-url>/api/chat   # expect 403
curl -sI https://<frontend origin>/agent-manifest.json | grep -i access-control-allow-origin
```

## Verification

`./scripts/verify.sh` runs without a container daemon. Three checks are opt-in and always enabled in CI:

| Command | Adds |
| --- | --- |
| `VERIFY_RACE=1` | Go tests under the race detector |
| `VERIFY_CONTAINERS=1` | Image builds, image boundary checks, container runtime contract, compose and SAM validation |
| `VERIFY_E2E=1` | Playwright against the built image, plus the inference path against a stub router |

Supporting scripts:

| Script | Asserts |
| --- | --- |
| `scripts/test_wasm.cjs` | The shipped `.wasm` loads, answers, and fails closed on unknown methods and oversized payloads |
| `scripts/check_image.sh` | The image contains `/server` and none of `.wasm`, `wasm_exec.js`, `go.mod`, `node_modules`, or `internal/` |
| `scripts/container_smoke.sh` | Over TCP against the image: `/healthz` is 200, preflight returns the exact allowlisted origin, foreign origins get 403 without an allow-origin header, `/api/chat` streams to `data: [DONE]` under 256 MB and a read-only root |
| `scripts/e2e.sh` | Nine browser scenarios against the built image: contract load, endpoint slots, plan projection, per-preset example queries, query replacement after parsing, DDL parsing, consent refusal, out-of-catalog error |
| `scripts/e2e-inference.sh` | A two-turn stub router: the model requests `run_cost_model`, the worker executes it, the returned JSON passes the orchestrator output schema |

CI runs two jobs: `verify` (Go, contracts, web tests, type check, static build) and `containers` (both images, image boundary, container runtime contract, compose, browser end-to-end, inference end-to-end, SAM validation).

## Scope and limitations

### SQL planner coverage

Shipped in `analyzeBatch` (`backend/internal/sqlparse` + `backend/internal/planner`):

- `SELECT` with a column list or `*`; `FROM` tables, aliases, and derived tables; `INNER`/`LEFT`/`RIGHT` joins with `ON`; `WHERE` with `AND`/`OR`/parentheses; comparisons, `LIKE`/`NOT LIKE`, `IN` lists, `IN (SELECT ...)`, `EXISTS`, and scalar subqueries in predicates and the select list.
- `WITH` and `WITH RECURSIVE`, including nested CTEs, evaluated bottom-up as a query-block DAG with memoisation when a CTE is referenced more than once.
- `UNION`, `UNION ALL`, `INTERSECT`, `EXCEPT`, `GROUP BY`, `HAVING`, `DISTINCT`, and window functions (`OVER (PARTITION BY ... ORDER BY ...)`).
- Join ordering: bushy subset DP for up to 12 relations, left-deep greedy + beam search (width 16) for 13–32 relations, deterministic tie-break.
- Operator detection: hash/sort aggregate, window, distinct, non-sargable predicates (`LOWER(col) = ?`, `col + 1 = ?`), implicit casts when a column type is declared, and partition pruning when table partitions are declared.
- Access paths: `SeqScan`, `IndexScan`, `IndexOnlyScan`, and `BitmapIndexScan`; `HashJoin`, `MergeJoin`, `IndexNestedLoopJoin`, `NestedLoop`, `HashSemiJoin`, and `HashAntiJoin`; interesting-order sort elimination.
- Index synthesis: composite equality→range→sort keys, INCLUDE/covering columns, partial indexes, expression indexes, redundant/subsumed index warnings, and write-amplification penalties.

The simple editor path (`compileSql` + `computePlan`) stays single-block. What-if index projection and `cost_after` run only for simple base-table blocks without CTEs, subqueries, set operations, aggregation, window, distinct, or partition pruning; a complex block reports `cost_after == cost_before` rather than a projection it cannot verify.

Conservative edges: INNER-join elimination waits for foreign-key/nullability metadata (LEFT joins are eliminated when unused); FULL outer null extension and what-if replay for bushy/sort plans are approximate; recursive CTE anchors need an explicit column list. `ORDER BY`/`LIMIT`/`OFFSET`, `CROSS`/`FULL` joins, correlated `JOIN ... ON`, set-operation precedence, and UPDATE/DELETE `row_delta` are implemented.

### Other limits

- Index candidates include single-column, composite, covering, partial, and expression shapes. The cost model values the leading key/range and uses INCLUDE/covering to price `IndexOnlyScan`; a partial/expression candidate is scored with the existing leading-column formula (documented approximation).
- The default cross-origin peer is published on GitHub Pages. The same-origin `/peers/dba-policy/` bundle remains a demo fallback; a custom URL (or the local `peer_site.cjs`) can override the default in **Peer Network URL**.
- MCP is a metadata-only bridge: `initialize`/`tools/list` discovery and `introspect_catalog`/`explain_plan` calls, each behind explicit consent. The bridge exposes no write tool, so a confirmed write is blocked and counted; OAuth-protected servers fail closed. A discovered tool becomes available to the agent loop, but consent still gates every call.
- The inference path is verified against a stub router and against a provider error response. No successful call to a commercial provider is part of the test suite.
- Catalog state is not persisted across reloads, and an uncommitted `analyzeBatch` session is discarded.
