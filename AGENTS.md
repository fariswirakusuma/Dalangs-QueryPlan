# AGENTS.md — Dalangs-QueryPlan-Agentic

This document is the primary working contract for all AI coding agents (including OpenCode CLI and other agentic coding assistants) working on the **Dalangs-QueryPlan-Agentic** repository. Every agent must read and follow these rules before modifying code, configurations, or published artifacts.

---

## 1. What We Are Building

**Dalangs-QueryPlan-Agentic** is a **browser-native multi-agent SQL execution plan optimizer & WebAssembly runtime profiler** built to conform strictly to the **Worldwide Agentic Web MVP (Profile 0.3)** specification.

### Core Product & Workflow
1. **Primary Domain (Query & Execution Plan Optimizer Playground):**
   - Users select built-in catalog presets (*E-Commerce*, *PostgreSQL Selective OLTP*, *MySQL InnoDB Index Lookup*, *DuckDB Warehouse*, *SQLite Write-Heavy Telemetry*, *SQL Server Non-SARGable*, *Warehouse Mesh*) or edit/add table statistics (row count, page size, column distinct count, index definitions) and SQL queries to test.
   - A deterministic **Go -> WebAssembly** module (executed inside a **Web Worker** and registered as a **Local Site Action**) computes execution plan cost estimates (*Sequential Scan*, *Index Scan*, *Nested Loop Join*, *Hash Join*) and simulates optimization impacts (*what-if analysis* such as adding indexes or changing join order).
2. **Supporting Core Feature (Browser Runtime & Wasm Telemetry Profiler):**
   - The application measures execution performance inside the **browser itself** as a transparent observability panel:
     - **Wasm & Memory Metrics:** `wasm_exec_duration_ms`, `js_wasm_bridge_overhead_ms`, `wasm_linear_memory_pages` (64 KB pages), `wasm_heap_alloc_bytes`, `wasm_gc_pause_ms`, `js_heap_used_bytes`, and `main_thread_blocking_ms`.
     - **Agent Loop & Trust Boundary Metrics:** `agent_loop_total_ms`, `llm_ttft_ms`, `llm_stream_duration_ms`, `delegation_depth`, `total_agent_invocations`, `tool_call_count`, `tool_validation_duration_ms`, `user_consent_wait_ms`, `consent_decision`, `sly_data_filtered_fields_count`, and `operation_outcome_status`.
3. **Browser Multi-Agent Graph:**
   - At least three internal agents inside a portable agent network (`query_orchestrator` as the *front agent*, `plan_detector` to detect execution plan bottlenecks, and `index_projector` to project catalog/index optimizations), plus cross-origin *peer agent network* support to demonstrate cross-site composition and `sly_data` isolation.
4. **MCP Database Connector (metadata-only bridge):**
   - Consent-gated JSON-RPC client to a local or remote MCP server, limited to `introspect_catalog` and `explain_plan`. Discovery and every call need explicit user consent; credentials are destination-scoped in `sly_data` and never reach the LLM router or a peer.
   - Read-only by default. `Apply via MCP (Requires Confirmation)` shows the exact DDL and the destination origin, defaults to `DRY-RUN EXPLAIN`, and reports `unknown_outcome` when a timeout or disconnect follows the start of execution. No automatic retry.
5. **Safe Migration & Audit Export Bundle:**
   - Client-side download of `migration_up.sql`, `migration_down.sql`, and `audit_receipt.json` (PlanSummary, before/after cost, model/router metadata, MVP audit trail). No server round trip and no credentials inside.
6. **Destructive Statement Classification:**
   - Every statement is classified `read` / `write` / `destructive` in Go Wasm. `DROP`, `TRUNCATE`, `DELETE`/`UPDATE` without `WHERE`, and `ALTER ... DROP COLUMN` are simulated on the ephemeral catalog, never executed, and carry a risk note in their `PlanSummary`. The runtime blocks them behind an explicit confirmation modal.

---

## 2. Judge Requirements & Expectations (Worldwide Agentic Web MVP Profile 0.3)

Judges evaluate **technical conformance to the Worldwide Agentic Web MVP (Profile 0.3) specification**—not merely dashboard visuals or complex query optimizer math. Every code change must preserve compliance across all requirements below:

### A. Web Publication & Agent Graph Portability (Tenet One)
- **`agent-manifest.json` must be publicly reachable** and accessible cross-origin (CORS-enabled over HTTPS). The manifest must declare the network identity, `front_agent` name, resolved network definition location, and peer-link / peer-policy metadata.
- **Resolved Network Definition (`dalangs_network.json`):** Must follow the **Neuro SAN HOCON / JSON** data model in resolved form. **DO NOT** rely on local file includes, environment variable substitutions, or local/server filesystem paths.
- **Declarative & Strict Schemas:** Agent instructions and input/output contracts using **JSON Schema** must be clearly defined for every callable agent and tool.

### B. Browser Runtime Execution (Tenet Two)
- **Browser as Primary Container:** Multi-agent orchestration, schema validation, tool invocation, and peer agent network loading run in **JavaScript inside the browser** (using a spec-compatible browser runtime such as `nsDeploy` browser runtime or a JS runtime implementation fulfilling the specification's behavioral contract).
- **Pre-Execution Validation:** Malformed networks, missing or duplicate agent references, invalid `front_agent` definitions, or unsupported execution definitions **MUST be rejected before any model call is made**.
- **Agent Loop & Bounded Execution:** Must support model streaming, tool calls, inter-agent delegation, error propagation, bounded conversation history, and hard finite limits on composition depth (`max_delegation_depth`), agent invocations, and remote calls to prevent infinite loops.
- **Accurate Outcome Reporting (`unknown_outcome`):** The runtime must distinguish HTTP/tool responses from verified business outcomes. If a timeout or disconnect occurs after a write operation has started, the outcome **MUST** be reported as `unknown_outcome`, and the browser runtime **MUST NOT** automatically retry write operations without an appropriate retry/idempotency policy.

### C. Trust Boundaries, Privacy (`sly_data`), & Pluggable Inference
- **Explicit User Consent (Mandatory):**
  - Must require explicit user consent before discovering or invoking third-party **MCP** services.
  - Must require explicit user consent before loading an agent network from a cross-origin **peer site** into the browser.
  - For any `write` or irreversible **Local Site Action**, the runtime **MUST** validate arguments and display the target and arguments to the user before executing.
- **`sly_data` Isolation (Private Context):** Private context is separated from conversation text and is **deny-by-default** across agent-site boundaries. Agent network definitions must explicitly declare which fields may flow downstream or upstream. User credentials must never leak silently to peer sites.
- **Fail-Closed:** CORS violations, disallowed origins, or unavailable capabilities **MUST fail closed** and report clearly—never bypass browser security controls.
- **Pluggable Inference (Default Router + BYOK):** The runtime must support both the site's default inference configuration and visitor-supplied routers/credentials (**Bring-Your-Own-Key / BYOK**).

---

## 3. Architecture & Stack Constraints (`NO OVER-ENGINEERING`)

- **Language & Compute:** Use **pure Go (`CGO_ENABLED=0`)** for shared packages (`internal/`), WebAssembly modules (TinyGo `-target=wasm`, still `GOOS=js GOARCH=wasm`), and backend proxy (`Go + Fiber` on AWS Lambda Container). **DO NOT** add C/C++, Rust, or distributed consensus protocols such as Raft.
- **Database:** **DO NOT** use external server databases (PostgreSQL, MySQL, MongoDB) or ORMs such as GORM. Use in-memory catalog structs in Go Wasm, static JSON presets, and local browser storage (`IndexedDB` / JSON export) where needed.
- **AWS Lambda Role (Go Fiber):** Acts as a *stateless thin proxy* (such as a default LLM router/proxy or lightweight stateless MCP endpoint) behind an origin allowlist and proper CORS policy. Primary simulation and agent orchestration stay in the **browser client**.
- **Hard artifact boundary (one `go.mod`, two targets):** `cmd/server` and `cmd/lambda` must never import `internal/catalog`, `internal/cost`, `internal/rpc`, or `internal/sqlparse`; `cmd/wasm` must never import Fiber or `net/http`. The proxy is a `GOOS=linux` binary inside the container, the engine is a `GOOS=js GOARCH=wasm` module on the CDN, and `./scripts/verify.sh` asserts both import graphs stay clean.
  The container side enforces the same boundary structurally: `deploy/Dockerfile.backend` copies only `backend/cmd/server` and `backend/internal/proxy`; `deploy/Dockerfile.lambda` copies only `backend/cmd/lambda` and `backend/internal/proxy`. The Wasm engine is not present in either image at all. A stray import into an entrypoint fails the image build instead of silently linking the engine into Lambda. `verify.sh` also greps both Dockerfiles to keep that true.
- **Frontend UI (SvelteKit):** Separate presentation components from the browser agent runtime and execute Go Wasm modules inside a **Web Worker** so the UI main thread is not blocked.

---

## 4. Agentic Development Rules & Definition of Done

1. **Mandatory Reading — Every Agent, Every Provider:**
   - Before planning, answering, or editing anything, the agent **MUST read this `AGENTS.md` in full**, regardless of provider or harness (OpenCode, Claude Code, Codex, Cursor, Gemini CLI, Copilot, or any future tool).
   - A provider that does not auto-load repository instructions must be given this file explicitly at session start. Starting a task without reading it is out of contract.
   - If instructions in this file and a provider's default behavior conflict, this file wins unless the user overrides it in the current conversation.
2. **Subagent-First Delegation (MANDATORY):**
   - Before doing any work, the main/orchestrating agent **MUST read `.opencode/agents/`**, list the available roles, and route the task to the matching subagent(s).
   - Every task is split by the file ownership declared in those role files; the main agent coordinates, integrates, and runs the final verification. It must not silently do a subagent's owned work itself.
   - Always present delegation as an option in the plan, even for a small change: state which role owns it and why. If two roles overlap, split the task by file ownership instead of merging them.
   - If no role matches, use the closest role and record the reason in the task summary/commit or PR.
   - Subagents must follow this file too, stay inside their owned paths, and report only what they actually verified.
3. **No Direct Work on `main` — Pull Request and Merge Gate Only:**
   - Never commit or push directly to `main`, and never use `gh pr merge --admin` or any bypass while a required check is pending or failing.
   - Every task goes through a PR. Merge only when all required checks are green: `merge-gate` (which requires `verify`, `containers`, `k6-smoke`, and `dependency-scan`), plus the repository's CodeQL high/critical code-scanning rule.
   - The branch must be up to date with `main`; stale branches must update and rerun the gate before merge.
   - Never embed absolute local filesystem paths from a developer machine into published configuration files or agent network definitions, and never commit secrets/credentials.
   - If any gate fails, stop and fix the cause; do not lower a threshold, disable a test, or widen a security allowlist to make CI green without explicit agreement.
4. **Mandatory Verification Before Completing Any Task:**
   - After creating or modifying code, the coding agent must run the verification gate (`./scripts/verify.sh`):
     - `go test ./...` (including cost model tests and conformance validation for `agent-manifest.json` and `dalangs_network.json`).
     - TinyGo WebAssembly build (`tinygo build -target=wasm`, still `GOOS=js GOARCH=wasm`) with zero errors.
     - SvelteKit type/lint check (`npm run check`) with zero new errors.
     - Browser end-to-end (`VERIFY_E2E=1`, always in CI): the built image loads the
       published network, computes a plan in the Wasm worker, parses DDL, and the
       consent gate blocks a cross-origin peer call.
     - Inference end-to-end (`VERIFY_E2E=1`, always in CI): with the proxy pointed at
       `scripts/mock_sse.cjs`, a model turn requests `run_cost_model`, the worker runs
       it, and the returned JSON must pass the orchestrator output schema.
     - Cancellation end-to-end (CI `containers` job): `Stop Run` mid-stream reports
       `cancelled` and never retries.
     - Performance/concurrency gate (CI `k6-smoke`): `./scripts/k6_smoke.sh` runs the
       capped proxy against the mock SSE upstream. Required budgets: `/healthz`
       20 VUs for 20 s with 0% errors and p95 < 100 ms; `/api/chat` SSE 3 VUs for
       20 s with 0% errors and p95 < 1000 ms; rate-limit probe returns 429 on the
       third request with `RATE_LIMIT_RPM=2`.
     - Security gate (CI `dependency-scan` + CodeQL): `govulncheck ./...` and
       `npm audit --audit-level=high` must report no high/critical issues, and CodeQL
       high/critical alerts must be clear.
     - Production smoke (`./scripts/prod_smoke.sh`, CI `production-deployment` on
       `main`): `/healthz` reports `upstream: configured`, invalid `POST /api/chat`
       returns 400 (never 503 `proxy_not_configured`), and public manifests keep CORS.
   - A PR is not mergeable when web functionality, security, performance, concurrency,
     or the production smoke is failing. Never merge on the assumption that a later
     deploy will fix it.
5. **Preserve Contract Consistency:**
   - Do not arbitrarily rename JSON schema fields, `sly_data` rules, or consent dialog behaviors without updating the spec validator and corresponding tests.

---

## 5. Development Agent Roles (OpenCode)

The development agent is split into six subagents under `.opencode/agents/`. Before starting any task, the main agent MUST read this directory and delegate by the ownership table below (section 4.2). Each subagent edits only its own area, reads `AGENTS.md`, and finishes with the verification appropriate to its scope.

| Subagent | File | Owns |
| --- | --- | --- |
| Frontend | `.opencode/agents/frontend.md` | SvelteKit UI, 6-stage MVP 0.3 runtime, Web Worker bridge, dialect pill/import flow, Vitest |
| Backend & Infra | `.opencode/agents/backend-infra.md` | `cmd/server`, `cmd/lambda`, `internal/proxy`, `internal/middleware`, `deploy/`, CORS and origin allowlist |
| Low-Level, Wasm & Security | `.opencode/agents/wasm-security.md` | `cmd/wasm`, `internal/{batch,planner,cost,catalog,sqlparse,rpc}`, dialect detection/cost rules, import parser, telemetry emission, trust boundaries |
| Documentation | `.opencode/agents/documentation.md` | `web/static/` contracts (manifest, network, links, schemas), `contracts/`, README, `docs/`, diagrams |
| Telemetry | `.opencode/agents/telemetry.md` | `web/static/telemetry.json`, emission points, WASM Telemetry & Audit panel |
| Quality & E2E | `.opencode/agents/quality-e2e.md` | `web/e2e/`, `web/tests/e2e/`, `web/playwright.config.ts`, `samples/`, dead-code/redundancy audit |

If a change spans roles, split it by file ownership and run the roles in parallel; the main agent only integrates and executes the final `./scripts/verify.sh`.

## 6. Repository Layout

```text
backend/          Go module (go.mod lives here, not at the repo root)
  cmd/server      stateless Go Fiber proxy (no DB, no session, no cost engine)
  cmd/lambda      the same proxy as the Go Lambda function (Function URL, RESPONSE_STREAM)
  internal/proxy  Fiber app + CORS/origin guard + SSE passthrough (tested against
                  contracts/openapi.yaml)
  cmd/wasm        JSON-RPC bridge over the cost engine
  internal/batch   multi-DB session catalog, stateful analyzeBatch, PlanSummary pruning
  internal/planner query-block DAG, CTE memoisation, DP/beam join ordering
  internal/catalog .sql/.csv parsing, 512 KiB input cap, statistics model
  internal/cost    deterministic plan costs, what-if projection, DDL export
  internal/sqlparse   Lexer -> Scoped AST -> Lowering (SQL text lives only here)
  internal/rpc     JSON-RPC envelope + wasm metrics (no syscall/js)
  internal/contracts contract checks for web/static/ (runs as `go test`)
web/              SvelteKit app (Vercel Root Directory)
  src/lib/wasm    module Web Worker + monotonic-id bridge over dalangs_cost.wasm
  src/lib/agents  pre-execution validation, consent gate, sly_data, agent loop, batch client
  src/lib/mcp     consent-gated metadata-only MCP client (introspect_catalog, explain_plan)
  src/lib/export  migration_up/down + audit_receipt bundle generator (client-side)
  src/lib/telemetry  contract-backed metric recording + MVP check observations
  src/lib/components  catalog/SQL editor, plan view, 3-level catalog tree, telemetry panel, dialogs
  e2e/            Playwright specs against the built stack
  tests/e2e/      Playwright specs for file/import workflows (same config)
  static/         served at the origin root: public contracts, presets, schemas,
                  telemetry.json, peers/dba-policy, dalangs_cost.wasm, wasm_exec.js
  vercel.json     CORS for the published contracts + security headers
samples/          user-facing .sql/.csv fixtures, one per dialect and scenario
contracts/        static contract shared by both sides (OpenAPI for the proxy)
deploy/           Dockerfile.backend (dev), Dockerfile.lambda (prod), Dockerfile.frontend
                  (static build + nginx), docker-compose.yml, nginx.conf, template.yaml
scripts/          build_wasm.sh, run_local_proxy.sh, verify.sh, test_wasm.cjs
assets/           diagrams and figures used in docs
```

Go commands run from `backend/`; everything else (scripts, contracts, wasm output) is repo-root relative. The wasm artifact is a build product of `backend/` published from `web/static/`, which is also the Vercel Root Directory's static root: those files stay at the domain root without a copy step.

## 7. Dockerfile Placement and Local Limits

All container files live in `deploy/`:

- `Dockerfile.backend` (local dev, `cmd/server`) and `Dockerfile.lambda` (AWS Lambda Container on the Go provided runtime, `cmd/lambda`, response streaming). Each copies only its own entrypoint plus `backend/internal/proxy`.
- `Dockerfile.frontend` builds the static SvelteKit output with `npm ci && npm run build` and serves it from nginx, so `--profile full` runs the same artifact Vercel publishes. It is not the Lambda profile: it does not carry the 256 MB / read-only caps.
- `docker-compose.yml` applies the Lambda-equivalent caps (`--memory=256m --memory-swap=256m --cpus=0.25 --read-only`) on `localhost:9090`, so OOM and write-to-disk bugs surface on day one. Its healthcheck runs `/server -healthcheck` because the distroless image has no shell and no curl; `scripts/run_local_proxy.sh --wait` blocks on it.
- `template.yaml` is the SAM template for the Lambda image (Function URL, no function-level CORS: the Fiber origin guard is the single authority).

`scripts/check_image.sh` asserts a built image carries `/server` and none of `.wasm`, `wasm_exec.js`, `go.mod`, `node_modules`, or `internal/`.

`scripts/container_smoke.sh` is a **mandatory** guard, not a convenience. It starts the built image with `ALLOWED_ORIGINS=http://localhost:3030` and `UPSTREAM_URL` pointing at `scripts/mock_sse.cjs`, then asserts over a real socket: `GET /healthz` is 200; `OPTIONS /api/chat` from the allowlisted origin returns exactly `Access-Control-Allow-Origin: http://localhost:3030` (never `*`); `OPTIONS` and `POST` from a foreign origin are 403 with no allow-origin header; and `POST /api/chat` pipes `text/event-stream` through to `data: [DONE]` under `--read-only --memory=256m`. It also inspects the container to confirm those caps. Never downgrade or skip this: `app.Test()` runs in memory and cannot observe preflight or proxy headers, so a CORS regression would otherwise reach Lambda silently.

`VERIFY_CONTAINERS=1 ./scripts/verify.sh` builds both images, runs both checks, runs the runtime smoke test, validates the compose file, and runs `sam validate --lint`. CI always runs the container job, and a wildcard origin must stop the container at boot.

---

## 8. Concurrency Rules

Three layers, three different failure modes. Do not add mutexes the architecture does not need.

- **Proxy (`backend/cmd/server`, `backend/cmd/lambda`):** stateless, so there is no shared state to guard. The one exception — the rate-limit counters — lives inside `fiber`'s limiter storage, which embeds `sync.RWMutex`. Never introduce a package-level map, and never perform network I/O while holding a lock.
- **Wasm engine (`backend/cmd/wasm`, `backend/internal/*`):** one dedicated Web Worker delivers messages in order and `rpc.Handle` is synchronous. Keep it that way: no goroutines touching catalog or cost state, no package-level mutable state. `TestHandleHoldsNoSharedState` fails under `-race` if that changes.
- **Browser runtime (`web/`):** JavaScript is single-threaded, but async ordering still races. Every worker request carries a monotonic `id` and the main thread drops any response older than the latest id; every run has one `AbortController` cancelled before a new turn starts; the Run control is disabled while `isRunning` is true.

`VERIFY_RACE=1 ./scripts/verify.sh` runs the Go tests with the race detector. CI always sets it; locally it is opt-in because it needs cgo.

The `k6-smoke` CI job runs `./scripts/k6_smoke.sh` against the capped proxy container and must stay green before merge. It covers both concurrent `/healthz` traffic and concurrent `/api/chat` SSE streams, plus the per-IP 429 limit. A concurrency or latency regression is a merge blocker, not a suggestion; fix the cause instead of raising a budget or disabling the gate.
