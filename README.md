![Dalangs-QueryPlan Banner](docs/banner.png)

# Dalangs-QueryPlan

<p align="center"><img src="https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white" alt="Go 1.26" /> <img src="https://img.shields.io/badge/TinyGo-0.45-00ADD8?logo=go&logoColor=white" alt="TinyGo 0.45" /> <img src="https://img.shields.io/badge/WebAssembly-js%2Fwasm%20%C2%B7%201.8%20MiB-654FF0?logo=webassembly&logoColor=white" alt="TinyGo WebAssembly" /> <img src="https://img.shields.io/badge/Goroutines-cooperative%20%2F%20Wasm-00ADD8" alt="Go goroutines in Wasm" /> <img src="https://img.shields.io/badge/SvelteKit-3.4%20%C2%B7%20Svelte%205.59-FF3E00?logo=svelte&logoColor=white" alt="SvelteKit and Svelte" /> <img src="https://img.shields.io/badge/JS%20runtime-ES%20modules%20%2B%20Worker-F7DF1E?logo=javascript&logoColor=black" alt="JavaScript runtime" /> <img src="https://img.shields.io/badge/Node-24-339933?logo=node.js&logoColor=white" alt="Node 24" /> <img src="https://img.shields.io/badge/AWS%20Lambda-provided.al2023%20%C2%B7%20x86__64-FF9900?logo=awslambda&logoColor=white" alt="AWS Lambda" /> <img src="https://img.shields.io/badge/Profile-0.3%20Agentic%20Web-0F766E" alt="Profile 0.3" /> <img src="https://img.shields.io/badge/Transport-SSE%20streaming-0F766E" alt="SSE streaming" /> <img src="https://img.shields.io/badge/License-Apache%202.0-0F766E" alt="Apache 2.0" /> <a href="https://github.com/fariswirakusuma/Dalangs-QueryPlan/security/code-scanning"><img src="https://github.com/fariswirakusuma/Dalangs-QueryPlan/actions/workflows/github-code-scanning/codeql/badge.svg" alt="CodeQL" /></a></p>

Dalangs-QueryPlan is a **browser-native multi-agent SQL execution plan optimizer & WebAssembly runtime profiler** built against the Worldwide Agentic Web MVP (Profile 0.3). A deterministic Go Wasm cost model runs inside a module Web Worker over a multi-database `Database → Schema → Table` session catalog, while a stateless Go Fiber proxy provides optional default inference without persisting queries, stats, or credentials.

**Docs:** [`engine.md`](docs/engine.md) · [`conformance.md`](docs/conformance.md) · [`telemetry.md`](docs/telemetry.md) · [`assistant.md`](docs/assistant.md) · [`deploy/README.md`](deploy/README.md) · [`samples/README.md`](samples/README.md)

## Screenshots

| Overview | Query & Batch Workbench | Telemetry | Inference / BYOK |
| --- | --- | --- | --- |
| ![Overview](docs/screenshots/overview.png) | ![Query & Batch Workbench](docs/screenshots/optimization.png) | ![Telemetry](docs/screenshots/telemetry.png) | ![Inference](docs/screenshots/inference.png) |

## Architecture

![Dalangs-QueryPlan-Agentic architecture](assets/drawio/Architecture.png)

*Editable: [`assets/drawio/Architecture.drawio`](assets/drawio/Architecture.drawio).*

- **Agent network:** `query_orchestrator` delegates to `plan_detector` and `index_projector` with JSON Schema validation before every call. The SQL Assistant is a standalone UI capability ([`docs/assistant.md`](docs/assistant.md)).
- **Peer agent (second origin):** `web/static/peers/dba-policy/` (`dba_policy_peer` → `index_auditor`) runs cross-origin via `links.json`; BYOK keys are never forwarded.
- **MCP Database Connector:** Metadata-only JSON-RPC client with a closed allowlist (`introspect_catalog`, `explain_plan`), explicit consent, and destination-scoped credentials ([`docs/conformance.md`](docs/conformance.md#mcp-database-connector)).
- **Safe Migration & Audit Export:** Client-side store-only ZIP (`migration_up.sql`, `migration_down.sql`, `schema.sql`, `audit_receipt.json`) with `credentials_included: false` ([`docs/conformance.md`](docs/conformance.md#safe-migration--audit-export-bundle)).

![BYOK verified](docs/screenshots/byok-verified.png)

*BYOK verified on `openai/gpt-4o-mini` across all three agents; supports OpenRouter (default), OpenAI, Groq, Mistral, Together, or any CORS-enabled OpenAI-compatible endpoint.*

## Key Specs & Measured Execution

| Layer | Summary |
| --- | --- |
| Go / proxy | **Go 1.26**, **Fiber 2.52** (`CGO_ENABLED=0`), stateless SSE passthrough on AWS Lambda (`provided.al2023`, `x86_64`, **256 MB**, **120 s**, `ap-southeast-3`, `RESPONSE_STREAM`). |
| Wasm engine | **TinyGo 0.45** (`dalangs_cost.wasm`: **1.8 MiB** raw, **668 KiB** gzip, **12 pages / 768 KiB** initial linear memory, **64 MiB** max) — ~64% smaller binary and ~72% less initial memory than standard Go. |
| Frontend | **SvelteKit 3.4**, **Svelte 5.59**, **Vite 8.4**, **Node 24**, static adapter on Vercel. |
| Local measurement | **70.2 ms** end-to-end on Chromium (**31.8 ms** Wasm + **38.4 ms** JS/Worker bridge), **11.3 MB** total footprint. Steps: [`docs/telemetry.md`](docs/telemetry.md). |
| Security & SAST | Strict origin allowlist (`403` pre-limit), HTTPS-only off localhost, memory-only BYOK (`slydataGuard.ts`), **0** open CodeQL alerts (run [`47111353599`](https://github.com/fariswirakusuma/Dalangs-QueryPlan/actions/runs/47111353599)). |

## Published Contracts

Public manifests and schemas live under `web/static/` (`agent-manifest.json`, `dalangs_network.json`, `links.json`, `telemetry.json`, `schemas/*.schema.json`, `dalangs_cost.wasm` + `wasm_exec.js`) alongside [`contracts/openapi.yaml`](contracts/openapi.yaml). Both `validateContractSet()` (TS) and `checkContractSet()` (Go) block boot on any mismatch. The full contract field reference is in [`docs/conformance.md`](docs/conformance.md).

## Quickstart

```bash
./scripts/verify.sh                          # go vet/test, TinyGo build, contracts, web tests, svelte-check, static build
./scripts/build_wasm.sh                      # web/static/dalangs_cost.wasm + wasm_exec.js
./scripts/dev.sh                             # proxy container + SvelteKit dev server (web :3030, proxy :9090)
docker compose -f deploy/docker-compose.yml --profile full up --build --wait
```

TinyGo 0.45 is required for the browser artifact. Go commands run from `backend/`; everything else is repo-root relative. Deployment, image layout and env overrides: [`deploy/README.md`](deploy/README.md).

## Repository Layout

```text
backend/     Go module: cmd/{server,lambda,wasm}, internal/{batch,catalog,sqlparse,cost,planner,rpc,contracts,proxy,lambdahost,middleware}
web/         SvelteKit app: src/lib/{agents,wasm,mcp,export,state,types,assistant,telemetry,components}, static/, e2e/, vercel.json
contracts/   openapi.yaml
deploy/      Dockerfiles, compose, nginx.conf, template.yaml
scripts/     verify.sh, build_wasm.sh, test_wasm.cjs, container_smoke.sh, e2e*.sh, peer_site.cjs
samples/     .sql/.csv fixtures
docs/        engine.md, conformance.md, telemetry.md, assistant.md, screenshots/, assets/
```

## Known limitations

- Planner coverage is a deliberate subset (single-block `compileSql`/`computePlan`, what-if projection for simple base-table blocks) — full matrix: [`docs/engine.md`](docs/engine.md#planner-coverage).
- Catalog state is not persisted across reloads; the offline shell covers the deterministic path only (inference fails closed offline).
- DNS rebinding cannot be fully defeated in the browser; a server-side egress proxy remains the strong isolation boundary.
- Inference is verified against a stub router and a provider error response; no successful commercial-provider call is in the test suite.
