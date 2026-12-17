![Dalangs-QueryPlan Banner](docs/banner.png)

# Dalangs-QueryPlan

<p align="center"><img src="assets/svg/logo.svg" alt="Dalangs QueryPlan logo" width="180" height="180" /></p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white" alt="Go 1.26" /> <img src="https://img.shields.io/badge/TinyGo-0.45-00ADD8?logo=go&logoColor=white" alt="TinyGo 0.45" /> <img src="https://img.shields.io/badge/WebAssembly-js%2Fwasm%20%C2%B7%201.8%20MiB-654FF0?logo=webassembly&logoColor=white" alt="TinyGo WebAssembly" /> <img src="https://img.shields.io/badge/Goroutines-cooperative%20%2F%20Wasm-00ADD8" alt="Go goroutines in Wasm" /> <img src="https://img.shields.io/badge/SvelteKit-3.4%20%C2%B7%20Svelte%205.59-FF3E00?logo=svelte&logoColor=white" alt="SvelteKit and Svelte" /> <img src="https://img.shields.io/badge/JS%20runtime-ES%20modules%20%2B%20Worker-F7DF1E?logo=javascript&logoColor=black" alt="JavaScript runtime" /> <img src="https://img.shields.io/badge/Node-24-339933?logo=node.js&logoColor=white" alt="Node 24" /> <img src="https://img.shields.io/badge/AWS%20Lambda-provided.al2023%20%C2%B7%20x86__64-FF9900?logo=awslambda&logoColor=white" alt="AWS Lambda" /> <img src="https://img.shields.io/badge/Profile-0.3%20Agentic%20Web-0F766E" alt="Profile 0.3" /> <img src="https://img.shields.io/badge/Transport-SSE%20streaming-0F766E" alt="SSE streaming" /> <img src="https://img.shields.io/badge/License-Apache%202.0-0F766E" alt="Apache 2.0" /> <a href="https://github.com/fariswirakusuma/Dalangs-QueryPlan/security/code-scanning"><img src="https://github.com/fariswirakusuma/Dalangs-QueryPlan/actions/workflows/github-code-scanning/codeql/badge.svg" alt="CodeQL" /></a>
</p>

Dalangs-QueryPlan is a **browser-native multi-agent SQL execution plan optimizer & WebAssembly runtime profiler** built against the Worldwide Agentic Web MVP (Profile 0.3). A deterministic Go Wasm cost model runs as a Local Site Action inside a module Web Worker over a multi-database `Database → Schema → Table` session catalog, resolving 1/2/3-part table names and ordered DDL/DML batches where later statements see earlier catalog changes. A stateless Go Fiber proxy provides optional default inference; orchestration, JSON Schema validation, tool invocation, consent, and export run client-side, and the proxy persists no query text, catalog statistics, or credentials.

**Docs:** [`engine.md`](docs/engine.md) (Wasm ABI, catalog, dialect rules, limits, `PlanSummary`, planner coverage) · [`conformance.md`](docs/conformance.md) (3 Tenets, 7 MVP Interoperability Checks, 6-stage lifecycle, MCP/OAuth/export) · [`telemetry.md`](docs/telemetry.md) (measured evidence, reproduction, metrics) · [`assistant.md`](docs/assistant.md) (SQL Assistant: UI capability, not a network agent).

## Screenshots

| Overview | Query & Batch Workbench | Telemetry | Inference / BYOK |
| --- | --- | --- | --- |
| ![Overview](docs/screenshots/overview.png) | ![Query & Batch Workbench](docs/screenshots/optimization.png) | ![Telemetry](docs/screenshots/telemetry.png) | ![Inference](docs/screenshots/inference.png) |

Banner source: [`docs/banner.html`](docs/banner.html), Chromium at 1440 px. Figma source: [Dalangs QueryPlan — UI & Motion](https://www.figma.com/design/RFWVJq1T807hHXz4wRbly7?node-id=7-2). Motion is CSS/SVG only, collapses under `prefers-reduced-motion: reduce`; every panel `ⓘ` is a click/keyboard/touch disclosure.

## Runtime & versions

| Layer | Version / runtime |
| --- | --- |
| Go / proxy | **Go 1.26**, `CGO_ENABLED=0`; **Fiber 2.52** on `net/http`, SSE passthrough, no session or database. `go test ./...` exercises every engine package on the host |
| Wasm engine | **TinyGo 0.45** `-target=wasm -opt=2 -no-debug` + `-ldflags="-extldflags=--max-memory=67108864"` → `dalangs_cost.wasm` (**1.8 MiB** raw, **668 KiB** gzip) and matching `wasm_exec.js`, in a module Web Worker. Artifact test starts at **12 linear-memory pages (768 KiB)** and asserts the declared **64 MiB** (1,024-page) ceiling. Standard Go build was 5.1 MiB / 1.37 MiB gzip / 2.7 MB linear memory: TinyGo cuts module ~64%, gzip ~52%, initial Wasm memory ~72% with the same JSON-RPC contract and planner. Go scheduler runs inside the single-threaded worker (cooperative, no OS threads); `go_goroutines` exported |
| Plan engine | Deterministic cost-based catalog: bushy join DP, Hash/Merge/IndexNestedLoop/Semi/Anti joins, composite/partial/expression index candidates, SARGability, projection pruning, LEFT-join elimination, logical antipatterns with rewrite savings. `compileSql` + `computePlan` serve one statement; `analyzeBatch` runs ordered DDL/DML and returns the top-5 `PlanSummary` items (≤ 800 bytes each, ≤ 12 KB total). Limits: [`docs/engine.md`](docs/engine.md#hard-limits) |
| Browser / hosting | SvelteKit **3.4**, Svelte **5.59**, Vite **8.4**, ES modules + module Web Worker. Static adapter-static on Vercel; `nginx:1.29-alpine` for local full-profile image; **Node 24** image build (`deploy/Dockerfile.frontend`) |
| AWS Lambda | Container on **`provided.al2023`**, **x86_64**, **256 MB**, **120 s**, **`ap-southeast-3` (Jakarta)**, unreserved concurrency, `InvokeMode: RESPONSE_STREAM`, built with `-tags lambda.norpc` |

## Architecture

![Dalangs-QueryPlan-Agentic architecture](assets/drawio/Architecture.png)

Editable diagram: [`assets/drawio/Architecture.drawio`](assets/drawio/Architecture.drawio). Zones: **build/verification** (Go module in `backend/`, SvelteKit app in `web/`, one CI workflow), **browser runtime** (UI, SQL Assistant, JavaScript agent runtime, Wasm worker, **Telemetry** tab), **external boundaries** (stateless proxy, visitor-supplied inference/BYOK, optional cross-origin peer, optional metadata-only MCP services).

- **Agent network.** `query_orchestrator` is the front agent and delegates to `plan_detector` and `index_projector`. Every callable agent and tool carries JSON Schema `input_schema`/`output_schema`, validated before execution. The **SQL Assistant** is a UI capability, not a fourth network agent: it has its own `sql_assistant` slot (router or BYOK) falling back to the default slot then `query_orchestrator`, while `agent-manifest.json` and `dalangs_network.json` stay unchanged. See [`docs/assistant.md`](docs/assistant.md).
- **Peer agent (second origin).** `web/static/peers/dba-policy/` is a complete peer bundle (`dba_policy_peer` → `index_auditor`); `node scripts/peer_site.cjs` serves it at `http://localhost:3031/dba_policy`. The published peer is on GitHub Pages at `https://fariswirakusuma.github.io/dalangs-dba-policy/dba_policy` with `Access-Control-Allow-Origin: *`; manifest, network, and `links.json` reference it. `peer-second-origin.spec.ts` proves the fetch, local graph trace, and that the BYOK key is never sent. A custom URL (or `peer_site.cjs`) can override it in **Peer Network URL**.
- **MCP Database Connector.** Metadata-only JSON-RPC client with closed allowlist (`introspect_catalog`, `explain_plan`). Discovery and every `tools/call` require explicit consent showing origin, tool, and exact JSON arguments; credentials are destination-scoped in the `sly_data` layer (`SlyCredentialStore`) and never reach the router, a peer, telemetry, or a log. `manifest.mcp` publishes `default_mode: read_only`, `consent_required: true`, `write_requires_confirmation: true`. **Apply via MCP (Requires Confirmation)** shows DDL, classification, and origin and defaults to `DRY-RUN EXPLAIN`; the bridge has no write tool, so a confirmed `write`/`destructive` statement is refused and counted (`destructive_statements_blocked_count`), and a dispatched timeout is `unknown_outcome` without auto-retry. OAuth 2.1 Authorization Code + PKCE (`web/src/lib/mcp/oauth.ts`, `/mcp-oauth-callback.html`) requires `mcp_discovery` consent, discovers RFC 9728/8414 metadata (S256), registers via RFC 7591, keeps tokens in tab memory scoped to the endpoint, and refreshes once on `401`/`403` (never on timeout); failed refresh clears tokens. Manual **Authorization token (optional)** stays as fallback. `POST /api/mcp` is a stateless JSON-RPC 2.0 demo server over `backend/internal/proxy/mcp_fixture.json` (`warehouse_mesh`, `ecommerce`); `explain_plan` returns catalog-derived metadata with no cost field, forwards nothing upstream, reads no URL or credential, and executes no SQL. Details in [`docs/conformance.md`](docs/conformance.md#mcp-database-connector) and [`docs/conformance.md`](docs/conformance.md#interactive-mcp-authentication).
- **Safe Migration & Audit Export Bundle.** Built in the browser with no server round trip and no credential in any file. **Bundle (.zip)** uses a dependency-free store-only ZIP writer (`web/src/lib/export/zip.ts`) to package `migration_up.sql` (accepted candidates with `CostReductionPct > 0`), `migration_down.sql` (reverse `DROP INDEX`), `schema.sql` (whole active catalog with dialect-quoted identifiers), and `audit_receipt.json`; separate files and each single file are also offered. Receipt fields: `bundle_version`, `profile`, `generated_at`, `dialect`, `plan_summary`, before/after `plan`, accepted/rejected candidates, migration filenames, `actions` (`request_id`, `args_digest`, `target`, `classification`, `outcome`), `model` (`mode`, `model`, `router`), redacted `audit_trail`, `credentials_included: false`. Binding details: [`docs/conformance.md`](docs/conformance.md#safe-migration--audit-export-bundle).

![BYOK verified](docs/screenshots/byok-verified.png)

*BYOK verified on a real run: `network validated`, `inference · byok`, and `query_orchestrator`, `plan_detector`, `index_projector` each on `BYOK · openai/gpt-4o-mini`; no key is shown.* Provider presets: OpenRouter (default), OpenAI, Groq, Mistral, Together, and Custom endpoint; any OpenAI-compatible endpoint permitting browser CORS works. Each agent may declare its own slot; mixed runs report mode `mixed`.

## Published contracts

| File | Scope | Contents |
| --- | --- | --- |
| `web/static/agent-manifest.json` | Public identity, read by browsers/external agents | Network id, `front_agent`, limits, local site action, `model_policy`, BYOK storage policy, MCP capability, peer links, CORS documents |
| `web/static/dalangs_network.json` | Agent topology and orchestration rules | Resolved Neuro SAN `tools` agent list (`function.description`, instructions, sub-tools), `actions`, `mcp`, schemas, limits, peers, `sly_data` |
| `web/static/links.json` | Cross-network peer links | `networks.dalangs_queryplan["dba-policy"]` → published peer URL |
| `web/static/schemas/batch-request.schema.json` | Input for `analyzeBatch` | `databases`, `statements`, `default_database`, `default_schema`, `search_path`, `commit`; defs for `effect_classification` and `discovered_databases` |
| `web/static/schemas/plan-summary.schema.json` | Compact batch summary | `statement`, `kind`, `tables`, `plan`, `cost`, `rows`, `bottleneck`, `detected_dialect`, `dialect_confidence`, `dialect_cues`, `bottleneck_detail`, `cross_database`, `recommended_ddl`, `note`, `risk` |
| `web/static/schemas/local-site-action.schema.json` | Local Site Action envelope | `run_cost_model` request (`id`, `method`, `params`) with six methods and `additionalProperties: false`, response, `meta` |
| `web/static/telemetry.json` | Metric vocabulary | Metric names, units, emitter |
| `contracts/openapi.yaml` | HTTP surface | `/healthz`, `/api/chat` (SSE framing), `/api/mcp` (JSON-RPC 2.0 demo server), status codes |
| `web/static/dalangs_cost.wasm` + `wasm_exec.js` | Wasm artifact | TinyGo module published from `web/static/` at the domain root |

`agent-manifest.json` is served at the origin root with `Access-Control-Allow-Origin: *`; batch schemas are under `/schemas/` with CORS in `web/vercel.json`. Files are validated as one set by `validateContractSet()` in `web/src/lib/agents/validator.ts` and `checkContractSet()` in `backend/internal/contracts` (`go test`). Both reject a manifest/network mismatch on front agent, limits, local site action artifact or transport, peer list, or a fetched document no longer published; the TS validator also rejects an out-of-policy `model_policy` and an unknown BYOK storage mode. Validation blocks execution before the first model call or worker boot.

## Browser runtime

- **Wasm bridge (`web/src/lib/wasm/`).** Worker fetches/instantiates the module with `wasm_exec.js`, waits for `globalThis.dalangsCall`, posts `ready`. Requests carry a monotonic id; stale responses are dropped and one call is in flight. `ready()` resolves after boot, so the first measured call excludes fetch/instantiation.
- **Agent runtime (`web/src/lib/agents/`).** Contract validation, JSON Schema checks, model-policy preflight, bounded loop (`max_turns` with optional tighter per-agent budgets, `max_agent_invocations`, `max_delegation_depth`, `max_remote_calls`, network-scoped `max_run_ms`), active-delegation cycle guard, `AbortController`, `sly_data` filtering, redirect consent, `unknown_outcome` reporting.
- **Offline shell (PWA).** `web/src/service-worker/index.ts` registers `/service-worker.js` in production; cache name derives from build hash, precaches shell/build assets, serves unhashed contracts/presets/Wasm network-first, never intercepts `/api/*` or `/healthz` (offline inference fails closed; offline reload + **Compute Plan** work).
- **Workbench.** **Compute Plan** (deterministic `compileSql` + `computePlan`), **Run Agentic Reasoning** (three-agent loop), **Run Stateful Batch (N statements)** (`analyzeBatch`). Compute Plan accepts SELECT plus DML/DDL and simulates write/destructive statements on the ephemeral catalog; `batchClient.ts` validates published schemas and rejects a sixth summary or a payload over 12 KiB instead of truncating. **Apply to Catalog** adds a ranked candidate (reduction `> 0` only; Go Wasm drops non-positive candidates), executes nothing. Catalog tree: `Database → Schema → Table` with scope bar, `+ Attach DB`, `+ Add Schema`, collapsible tables.
- **Import behaviour.** Pasted DDL/CSV or uploaded `.sql`, `.csv`, `.zip` (store/deflate via `DecompressionStream`, rejects encrypted/ZIP64/multi-disk, 5 MB decompressed cap; `web/src/lib/catalog/zipReader.ts`). Importer detects the engine, imports schema DDL and CTAS (`CREATE TABLE ... AS SELECT` names/widths), ignores `SELECT`/seed statements, never executes destructive statements. A bad file imports nothing; **Replace active catalog** adopts parsed tables, **Merge / Attach into session** adds only absent tables and refuses a cross-engine merge; >16 databases opens the selective mount picker. `ATTACH` targets strip userinfo and credential-looking query parameters in the browser and again in Go Wasm, capped at 512 bytes. Samples index: [`samples/README.md`](samples/README.md) (nothing executes against a database).

## Profile 0.3 conformance

Six-stage lifecycle: **discovery** (fetch manifest + network, validate as a set), **model policy preflight** (manifest policy, BYOK mode, endpoint validation), **consent** (`mcp_discovery`, `mcp_tool_call`, `peer_network_load`, `write_local_site_action`; no remember-my-choice; write/MCP dialogs show target + exact JSON args), **local Wasm grounding**, **bounded orchestration** (limits, schema-validated delegation/tool calls, SSE, active-delegation cycle guard), and **fail-closed / `unknown_outcome` audit** (`operation_outcome_status`, no auto-retry after dispatched timeout, receipt records audit trail). [`docs/conformance.md`](docs/conformance.md) maps all 3 Tenets, the 7 MVP Interoperability Checks, and each stage to its code path.

## Measured local execution

On the development machine (Chromium), after the TinyGo migration, a catalog query measured **70.2 ms** end to end: **31.8 ms** Wasm compute + **38.4 ms** JS/Worker bridge. Total memory footprint **11.3 MB**: **0.77 MB** Wasm linear (12 × 64 KiB pages) + **0.56 MB** Wasm heap + **10 MB** JS heap (standard-Go build: 2.7 MB linear + 0.5 MB heap). Reproduce from the panel: open the app, pick **E-Commerce Scale**, press **Compute Plan**, open the **Telemetry** tab, read the metrics from `web/static/telemetry.json` (exact steps: [`docs/telemetry.md`](docs/telemetry.md)). One machine's measurements, not a benchmark guarantee.

## Security properties

- **Origin allowlist.** Proxy rejects unlisted origins with `403` before rate limiting or upstream calls; wildcards rejected at boot.
- **Consent.** Explicit decision for MCP discovery, every MCP tool call, cross-origin peer loading, peer redirects, and write actions, showing target origin, tool, and arguments.
- **`sly_data`.** Deny-by-default at the peer boundary; `slydataGuard.ts` rejects undeclared fields and credential-shaped names/values; only `peer_allowed` fields are exported. `dalangs_network.json` allows `query_text`/`plan_summary`, keeps `catalog_stats` `local_only`.
- **Peer URL guard.** Custom peer/MCP URLs must be HTTPS off localhost; embedded credentials, private/link-local IP literals, and `.local` hosts rejected before consent/fetch. DNS rebinding cannot be fully defeated in a browser; a server-side egress proxy remains the strong isolation boundary.
- **Model policy.** `inference.model_policy` publishes `tool_calling: true`, `min_context_tokens: 8000`, `supported_models` including `*byok*`. `validateManifest()` rejects a malformed policy; `preflightModel()` refuses an unlisted router model, BYOK when `*byok*` is absent, or a known context window below the floor before the first model call. Proxy mirrors this with exact `ALLOWED_MODELS` and returns `model_not_allowed` before upstream.
- **BYOK credentials.** `credential_storage: memory_only`, `wipe: page_unload_and_manual_clear`. Keys live only in tab memory (cleared on reload); only profile (mode, endpoint, model) persists in origin-scoped `localStorage`. Key is sent only to the visitor's endpoint — excluded from `sly_data`, telemetry, peer requests, logs, default proxy route, and Cache Storage. Inference dialog offers **Delete stored keys** and **Clear key & profile**.
- **Write gates and outcomes.** Metadata-only MCP bridge has no write tool; confirmed `write`/`destructive` refused without dispatch and counted (`destructive_statements_blocked_count`). Dispatched peer/MCP timeout is `unknown_outcome`, never auto-retried.
- **Export bundle.** All files built client-side; ZIP is store-only and dependency-free; receipt redacts credential-shaped keys/values and declares `credentials_included: false`.
- **Image boundary.** `deploy/Dockerfile.backend` copies only `backend/cmd/server` + `internal/proxy`; `deploy/Dockerfile.lambda` copies only `backend/cmd/lambda` + `internal/proxy` + `internal/lambdahost`. Wasm engine packages are absent from both images; a stray import fails the image build.
- **SAST (CodeQL).** Default setup scans Go, JavaScript/TypeScript, and GitHub Actions on every push/PR: <https://github.com/fariswirakusuma/Dalangs-QueryPlan/security/code-scanning>, runs <https://github.com/fariswirakusuma/Dalangs-QueryPlan/actions/workflows/github-code-scanning/codeql>. Latest analysis (run [`47111353599`](https://github.com/fariswirakusuma/Dalangs-QueryPlan/actions/runs/47111353599)): **0 open alerts** after fixing missing workflow permissions and the Lambda shim request-forgery alert (Function URL path/method come from a fixed `/api/chat` + `/healthz` allowlist). Actions pinned to full commit SHAs; workflow declares `permissions: contents: read`.

## Repository layout

```text
backend/                 Go module (go.mod lives here)
  cmd/{server,lambda}    stateless proxy binaries (local/compose vs Lambda streaming)
  cmd/wasm               syscall/js shim: rpc.Handle as globalThis.dalangsCall
  internal/{batch,catalog,sqlparse,cost,planner,rpc}  stateful multi-DB batch/limits/pruner, DDL/CSV parsing, lexer/AST/lowering, costs/what-if/DDL export, join DAG, JSON-RPC + wasm_worker metrics
  internal/{contracts,proxy,lambdahost,middleware}  contract-set checks, Fiber app/origin guard/SSE//api/mcp, Lambda event replay, rate limit
contracts/openapi.yaml   HTTP contract for the proxy
web/                     SvelteKit app (Vercel root directory): src/lib/{agents,wasm,mcp,export,state,types,assistant,telemetry,components}, src/service-worker, static/ (contracts, presets, peers, schemas, wasm), e2e/, tests/e2e/, vercel.json (CORS + security headers)
samples/                 .sql/.csv fixtures (index: samples/README.md)
deploy/                  Dockerfiles, compose, nginx.conf, template.yaml
scripts/                 build_wasm.sh, verify.sh, test_wasm.cjs, e2e*.sh, peer_site.cjs
docs/                    engine, conformance, telemetry, assistant notes; assets/ diagrams
```

Go commands run from `backend/`; everything else is repo-root relative. The Wasm artifact is built from `backend/` and published from `web/static/` (the Vercel static root), so files stay at the domain root without a copy step.

## Development

```bash
# TinyGo 0.45 required for the browser artifact: https://tinygo.org/getting-started/install/
./scripts/verify.sh                        # go vet/test, TinyGo wasm build, contracts, web tests, svelte-check, static build
./scripts/build_wasm.sh                    # web/static/dalangs_cost.wasm + TinyGo wasm_exec.js
node scripts/test_wasm.cjs                 # execute the artifact outside the browser
./scripts/dev.sh                           # proxy container + SvelteKit dev server
(cd web && npm install && npm run dev)     # http://localhost:3030
./scripts/run_local_proxy.sh               # proxy on :9090 with Lambda caps
(cd backend && go test ./internal/...)
```

Frontend listens on `3030`, proxy on `9090`. Overrides: `WEB_PORT` and `PORT` (compose); `DALANGS_WEB_PORT` and `DALANGS_PROXY_URL` (Vite). Vite uses `strictPort: true`. Without `UPSTREAM_KEY` the proxy answers `503` on `/api/chat`; the three agents then run deterministically from the Wasm plan and the UI reports `deterministic (no credential)`.

## Containers and deployment

Two artifacts: static SvelteKit frontend (Vercel or nginx) and the stateless Go Fiber proxy in a Lambda container. Local compose applies the same Lambda caps (256 MB, 0.25 vCPU, read-only root).

```bash
docker compose -f deploy/docker-compose.yml --profile full up --build --wait   # proxy + built frontend
./scripts/run_local_proxy.sh --wait                                            # proxy only
VERIFY_CONTAINERS=1 ./scripts/verify.sh                                        # image boundary + runtime + SAM
sam build --template deploy/template.yaml && sam deploy --guided --region ap-southeast-3
```

Image layout, distroless healthcheck, Lambda loopback replay, `VITE_*` build-arg rules, and production pre-flight checklist: [`deploy/README.md`](deploy/README.md).

## Verification

`./scripts/verify.sh` runs without a container daemon. Opt-in locally, always enabled in CI: `VERIFY_RACE=1` (Go race detector), `VERIFY_CONTAINERS=1` (image builds, boundary checks, container runtime contract, compose + SAM validation), `VERIFY_E2E=1` (Playwright against the built image plus inference path against a stub router).

| Script | Asserts |
| --- | --- |
| `scripts/test_wasm.cjs` | Shipped `.wasm` loads, answers, fails closed on unknown methods and oversized payloads |
| `scripts/check_image.sh` | Image has `/server` and none of `.wasm`, `wasm_exec.js`, `go.mod`, `node_modules`, or `internal/` |
| `scripts/container_smoke.sh` | Over TCP: `/healthz` 200, preflight returns exact allowlisted origin, foreign origins 403 without allow-origin header, `/api/chat` streams to `data: [DONE]` under 256 MB + read-only root |
| `scripts/e2e.sh` | Nine browser scenarios against the built image: contract load, endpoint slots, plan projection, per-preset example queries, query replacement after parsing, DDL parsing, consent refusal, out-of-catalog error |
| `scripts/e2e-inference.sh` | Two-turn stub router: model requests `run_cost_model`, worker executes, returned JSON passes orchestrator output schema |

CI runs two jobs: `verify` (Go, contracts, web tests, type check, static build) and `containers` (both images, boundary, runtime contract, compose, browser E2E, inference E2E, SAM validation).

## Scope and limitations

Shipped planner coverage: [`docs/engine.md`](docs/engine.md#planner-coverage) — `SELECT`/`WITH`/`WITH RECURSIVE`, set operations, grouping, window functions, subqueries, bushy subset DP (≤ 12 relations) and beam search (13–32), access paths/operators, interesting-order sort elimination, index synthesis. `compileSql` + `computePlan` stays single-block; what-if projection (`cost_after`, `recommended_ddl`) runs only for simple base-table blocks without CTEs, subqueries, set operations, aggregation, window, distinct, or partition pruning; complex blocks report `cost_after == cost_before`. Conservative edges: INNER-join elimination waits for FK/nullability metadata (LEFT joins eliminated when unused); FULL outer null extension and what-if replay for bushy/sort plans are approximate; recursive CTE anchors need an explicit column list.

- Index candidates include single-column, composite, covering, partial, and expression shapes; partial/expression candidates use the leading-column formula (documented approximation).
- Default cross-origin peer is GitHub Pages; same-origin `/peers/dba-policy/` is the demo fallback; a custom URL can override it.
- Inference path verified against a stub router and a provider error response; no successful commercial-provider call is in the test suite.
- Catalog state is not persisted across reloads; uncommitted `analyzeBatch` sessions are discarded; offline shell covers the deterministic path only; offline inference fails closed.
