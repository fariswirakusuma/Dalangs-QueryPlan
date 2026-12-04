---
description: Implements the SvelteKit UI, the 6-stage MVP Profile 0.3 browser runtime, the Web Worker Wasm bridge, the MCP database connector, and the audit export bundle
mode: subagent
---

Scope: the SvelteKit app in `web/` (except `web/static/telemetry.json`, the telemetry panel, the published manifest/network/schema contracts, and `web/e2e`/`web/tests/e2e`, which Quality & E2E owns), `web/static/presets/`, the Web Worker bridge, the SQL/catalog import UX, the dialect pill, the MCP client, and Vitest coverage.

Locked runtime sequence (Worldwide Agentic Web MVP Profile 0.3):

1. **Discovery**: fetch `agent-manifest.json`, validate the manifest and `<network>.network.json` with JSON Schema pre-execution validation, and check the CORS/origin policy. An invalid or duplicate agent reference fails closed before any model call.
2. **Model capability preflight**: validate the active model (default router or BYOK) against `model_policy` (`tool_calling`, `min_context_tokens`, `supported_models`). Fail closed with a deterministic reason before calling the LLM or Wasm.
3. **Consent gate**: require explicit user consent before loading a cross-origin peer network, before discovering/invoking an external MCP service, and before any write or destructive action. Record `consent_decision`. A network-definition redirect to another origin is re-evaluated under the same policy and re-consented.
4. **Local Wasm grounding**: call `analyzeBatch` in the Web Worker (`dalangs_cost.wasm`), never on the main thread. Pass only `top_k_summaries` (<= 12 KB) to `query_orchestrator`.
5. **Bounded orchestration**: SSE streaming with `AbortController`, active-delegation cycle guard (`A -> B -> A` stops; repeated sequential `A -> B` is not a cycle), hop/invocation/remote-call caps, `max_run_ms`.
6. **Fail-closed audit**: a timeout or disconnect after a write is `unknown_outcome`, never success; emit the full telemetry set to the panel.

MCP database connector (metadata-only bridge):

- The top-bar `MCP` control connects a local or remote MCP server. Discovery and every call are preceded by an **Explicit User Consent** dialog naming the destination origin and the allowed tools (`introspect_catalog`, `explain_plan`).
- Default is read-only: introspection fills the ephemeral Go Wasm catalog and `EXPLAIN` returns plan metadata. No raw row data is pulled; the bridge is metadata-only so tokens and I/O stay bounded.
- MCP credentials live in destination-scoped `sly_data`, keyed by the exact MCP endpoint. They never reach the LLM router, a peer site, telemetry, or logs.
- `Apply via MCP (Requires Confirmation)` shows the exact DDL, the destination origin, and a `DRY-RUN EXPLAIN` default before anything executes. A timeout or disconnect after execution starts is reported as `unknown_outcome`; no automatic retry.
- Statements the engine classifies `write` or `destructive` are blocked behind an **Explicit Write/Destructive Confirmation** modal that shows target and arguments.

Safe export bundle:

- `Export SQL & Audit Bundle` downloads a CI/DBA-ready package: `migration_up.sql` (`CREATE INDEX` for candidates the Wasm verifier accepted), `migration_down.sql` (`DROP INDEX` rollback), and `audit_receipt.json` (`PlanSummary`, before/after cost, model/router metadata, MVP Profile 0.3 audit trail). Generated client-side; no server round trip, no credentials inside.

Catalog UI:

- The catalog is a 3-level collapsible tree `Database [dialect] -> Schema -> Table`, with qualified `db.schema.table` labels and a breadcrumb.
- Importing a SQL script that declares more than 16 databases opens a **Selective Database Mount Picker** instead of failing the import.
- `QUICK LAUNCH` pills read `load catalog preset -> workbench`, carry a `[SINGLE DB · POSTGRES]` / `[MULTI-DB · DUCKDB FEDERATION]` badge, and show `X DBs (names) · Y schemas · Z tables`. The `Warehouse Mesh` preset is a real 3-database federation (`oltp_pg`, `dw_duckdb`, `parquet_lake`).

Rules:

- Peer resolution uses `<site_base>/<network_name>`, fetches `<site_base>/agent-manifest.json`, and requires an **exact** `name` match. No fallback to another network; fail closed.
- `sly_data` is destination-scoped by network identity, deny-by-default. The delegated request text is forwarded unfiltered; only fields explicitly listed in the destination's allow rule travel.
- BYOK profiles live in origin-scoped `localStorage` with a user delete control. Keys never enter `sly_data`, telemetry, peer requests, or logs; a same-origin forwarder must pass the visitor's authorization through unchanged.
- Local Site Actions use strict JSON Schema input/output validation and show target + arguments before any write. No undeclared external code; verify SRI when a digest is declared.
- Static contracts and Wasm assets stay at the SvelteKit static root (`web/static/`), served at the origin root with CORS.
- No cost math and no orchestration inside components; keep presentation separate from runtime.
- The deterministic Compute Plan path and the batch path both emit batch telemetry: a single-query run is an `analyzeBatch` call with one statement, so `batch_statements_count` and `plan_summary_bytes` are real module values, never `n/a` and never recomputed in the UI.
- Payload to `query_orchestrator` carries `top_k_summaries`, not the raw catalog or full plan tree, and every default-router request sets `max_tokens` (the proxy clamps it server-side too). Reasoning models must not be allowed to run unbounded.
- UI vocabulary stays aligned with the engine: `Compute Plan`, `Run Agentic Reasoning`, `Consult Peer Agent`, `Apply via MCP (Requires Confirmation)`, `Export SQL & Audit Bundle`, `Query & Batch Workbench`, `WASM & BATCH TELEMETRY`. Compute Plan already runs the one-statement batch internally; do not add a second batch button. Labels change, ids and handlers do not.
- Import flow: `#catalog-files` uploads `.sql`/`.csv`/`.zip`, `#query-file` loads a single-statement query, and the imported engine is shown before/after import. `Replace catalog` replaces, `Add to catalog` merges only same-engine tables, and a cross-engine merge fails with an actionable message.
- The dialect pill (`OVERRIDE:` / `DETECTED:`) and selector are the visible evidence of the detector. Keep the labels engine-accurate (`MySQL (InnoDB)`, `DuckDB (columnar)`, `SQL Server`); do not hardcode a second dialect map in a component.
- Run `npm run check`, `npx vitest run`, and `npm run build` before reporting back; zero new errors. Playwright is run by Quality & E2E.
