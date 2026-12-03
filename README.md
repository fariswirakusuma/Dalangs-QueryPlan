![Dalangs-QueryPlan Banner](docs/banner.png)

# Dalangs-QueryPlan

<p align="center"><img src="assets/svg/logo.svg" alt="Dalangs QueryPlan logo" width="180" height="180" /></p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white" alt="Go 1.26" />
  <img src="https://img.shields.io/badge/WebAssembly-js%2Fwasm%20%C2%B7%204.16%20MB-654FF0?logo=webassembly&logoColor=white" alt="Go WebAssembly" />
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

A browser-native SQL execution plan optimizer with a deterministic Go/WebAssembly cost model and a three-agent orchestration runtime, built against the Worldwide Agentic Web MVP (Profile 0.3) specification.

The cost model runs inside the visitor's browser as a Local Site Action in a Web Worker. A stateless Go Fiber proxy provides optional default inference. Agent orchestration, schema validation, and tool invocation execute client-side; the proxy persists no query text, catalog statistics, or credentials.

## Screenshots

| Overview | Query Optimization |
| --- | --- |
| ![Overview](docs/screenshots/overview.png) | ![Query Optimization](docs/screenshots/optimization.png) |

| Telemetry & Audit | Inference / BYOK |
| --- | --- |
| ![Telemetry & Audit](docs/screenshots/telemetry.png) | ![Inference](docs/screenshots/inference.png) |

Banner source: [`docs/banner.html`](docs/banner.html). Industrial light enterprise theme, captured on Chromium at 1440 px wide. Figma source: [Dalangs QueryPlan — UI & Motion](https://www.figma.com/design/RFWVJq1T807hHXz4wRbly7).

### Interaction design

The theme stays light and instrument-like, but the engine's activity is visible:

- **Agent loop:** the active agent pill gets a slow shimmer and a pulsing dot; completed agents lock to a green check; the arrow to the next agent pulses while streaming.
- **Streaming status:** the live line carries a blinking terminal cursor; completed trace cards rise in with a 200 ms transform/opacity transition and a teal left edge for LLM steps.
- **Plan cost:** before/after bars grow from zero with `scaleX`, then transition width when a new plan is computed; the cheaper bar carries a soft teal glow.
- **Plan tree:** connector edges flow with a dashed offset, the bottleneck node pulses amber, and hovering a node raises it with a teal stroke and shadow.
- **Chrome:** the active tab underline scales in, the header has a navy gradient and a live inference dot, and panels lift on hover with a deeper elevation shadow.
- **Functional controls:** every panel `ⓘ` is a real click/keyboard/touch disclosure, not a hover-only tooltip; **Ask Peer Network** uses the published GitHub Pages peer by default and reports `unknown_outcome` instead of retrying a timed-out call.

All motion is CSS/SVG only (no animation library) and collapses under `prefers-reduced-motion: reduce`.

## Runtime & versions

| Layer | Version / runtime |
| --- | --- |
| Go (proxy + Wasm engine) | **Go 1.26**, `CGO_ENABLED=0` |
| Wasm engine | `GOOS=js GOARCH=wasm` → `dalangs_cost.wasm` (~4.16 MB) with `wasm_exec.js` from the same Go 1.26 toolchain |
| Goroutines | Go scheduler inside the single-threaded module Web Worker; cooperative goroutines, no OS threads. `go_goroutines` is exported in telemetry |
| Browser JavaScript | SvelteKit **3.4**, Svelte **5.59**, Vite **8.4**, ES modules + module Web Worker |
| Node (image build) | **Node 24** (`deploy/Dockerfile.frontend`) |
| Proxy | Go **Fiber 2.52** on `net/http`, SSE passthrough, no session or database |
| AWS Lambda | Container image on **`provided.al2023`**, **x86_64**, **256 MB**, **120 s**, **`ap-southeast-3` (Jakarta)**, unreserved concurrency (account minimum; reserve after a quota increase), `InvokeMode: RESPONSE_STREAM`, built with `-tags lambda.norpc` |
| Frontend hosting | Static SvelteKit (adapter-static) on Vercel; `nginx:1.29-alpine` for the local full-profile image |

## Architecture

![Dalangs-QueryPlan-Agentic architecture](assets/drawio/Architecture.png)

Source: [`assets/drawio/Architecture.drawio`](assets/drawio/Architecture.drawio).

Three zones:

- **Build and verification.** Go module in `backend/`, SvelteKit app in `web/`, one CI workflow.
- **Browser runtime.** SvelteKit UI, JavaScript agent runtime, Wasm worker, WASM telemetry panel.
- **External boundaries.** Stateless proxy (`Dockerfile.lambda`, also runnable locally), visitor-supplied inference (BYOK), optional cross-origin peer agent, optional MCP services.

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

It returns the manifest with `Access-Control-Allow-Origin: *`; `agent-manifest.json`, `dalangs_network.json`, and `links.json` all reference that URL, so **Ask Peer Network** works without typing a URL. The GitHub Pages repo is public and contains only the two public artifacts.

### MCP scope

The MCP dialog supports **multiple third-party servers** in one tab. Discovery performs JSON-RPC `initialize`, `notifications/initialized`, and paginated `tools/list`; each tool is then callable with `tools/call`. A call shows the destination, tool, and exact JSON arguments and waits for explicit consent; requests are credential-less, size/time bounded, and a dispatched call that times out is reported as `unknown_outcome` without retry. OAuth-protected servers fail closed because this build does not acquire MCP credentials. MCP tools are invoked manually from the dialog; the agent loop still grounds its cost reasoning in the local site action `run_cost_model`.

## Repository layout

```text
backend/                 Go module
  cmd/server             stateless proxy binary (local, compose, container smoke)
  cmd/lambda             the same proxy on the Go Lambda runtime, SSE streaming
  cmd/wasm               JSON-RPC bridge over the cost engine
  internal/catalog       DDL and CSV parsing, statistics model
  internal/sqlparse      lexer, scoped AST, lowering to a plan spec
  internal/cost          deterministic plan costs, what-if projection, DDL export
  internal/rpc           JSON-RPC envelope and wasm_worker metrics
  internal/proxy         Fiber app, origin guard, SSE relay
  internal/contracts     contract set validation (runs under `go test`)
contracts/openapi.yaml   HTTP contract for the proxy
web/                     SvelteKit app (Vercel root directory)
  src/lib/contracts      types for the published JSON and rpc.Meta
  src/lib/wasm           module worker and monotonic-id bridge
  src/lib/agent          validation, agent loop, consent, sly_data, slots
  src/lib/components     presentation components
  static/                published contracts, presets, peers, wasm artifact
  vercel.json            CORS and security headers for the static root
deploy/                  Dockerfiles, compose file, nginx config, SAM template
scripts/                 build, verification, smoke and end-to-end scripts
```

## Contracts

| File | Scope | Contents |
| --- | --- | --- |
| `web/static/agent-manifest.json` | Public identity, read by browsers and external agents | Network id, front agent, declared limits, local site action, BYOK storage policy, published documents |
| `web/static/dalangs_network.json` | Agent topology and orchestration rules | Agent list, tool schemas, limits, peers, `sly_data` policy |
| `web/static/dalangs_network.neuro.json` | Neuro SAN `tools`-shaped compatibility artifact | `tool.function.description`, instructions, sub-tools, input/output schemas; published as the manifest's `hocon` |
| `contracts/openapi.yaml` | HTTP surface between the browser and the proxy | `/healthz`, `/api/chat`, SSE framing, status codes |
| `web/static/telemetry.json` | Metric vocabulary for the worker and the runtime | Metric names, units, emitter |

The files are validated as one set. `validateContractSet()` in `web/src/lib/agent/validator.ts` runs before the runtime is constructed; `checkContractSet()` in `backend/internal/contracts` runs under `go test`. Both reject the deployment when the manifest and the network disagree on the front agent, a limit, the local site action artifact or transport, or the peer list, and when the manifest stops publishing a document the app fetches. Validation failures block execution before the first model call or worker boot.

## Browser runtime

| Layer | Path | Behaviour |
| --- | --- | --- |
| Wasm bridge | `web/src/lib/wasm/` | Module worker runs `dalangs_cost.wasm`. Each request carries a monotonic id; responses older than the latest id are dropped. `ready()` resolves after `dalangsCall` exists, so the first call excludes module boot time. |
| Agent runtime | `web/src/lib/agent/` | Contract validation, JSON Schema checks on inputs and outputs, bounded loop (`max_turns`, `max_agent_invocations`, `max_delegation_depth`, `max_remote_calls`), `AbortController` cancellation, `sly_data` filtering, and `unknown_outcome` reporting for dispatched calls that time out. |
| UI | `web/src/routes/`, `web/src/lib/components/` | Catalog and SQL editor, before/after plan comparison, agent trace, consent dialog showing target and arguments, telemetry panel rendered from `web/static/telemetry.json`. |

`query_orchestrator` is the front agent. Delegation to `plan_detector` and `index_projector` is declared per agent in the network definition, and every tool call passes through the runtime for schema validation before execution.

Each of the three agents can use its own inference endpoint. In the Inference dialog an agent either inherits the default slot or declares a router or BYOK endpoint and model. A run whose agents used different slots reports mode `mixed`; the trace records the mode per invocation.

BYOK ships provider presets for **OpenRouter** (the default), **OpenAI**, **Groq**, **Mistral**, and **Together**, plus a **Custom endpoint** option. The endpoint and model remain editable, so any OpenAI-compatible provider that permits browser CORS works; the key must belong to the selected provider.

## Security properties

- **Origin allowlist.** The proxy rejects unlisted origins with `403` before rate limiting or any upstream call. Wildcards are rejected at boot.
- **Consent.** MCP discovery, every MCP tool call, cross-origin peer loading, and write actions each require an explicit decision. The dialog displays the target origin, tool, and arguments.
- **`sly_data`.** Private context is deny-by-default at the peer boundary. `web/src/lib/agent/slydata.ts` rejects undeclared fields and credential-shaped names or values.
- **BYOK credentials.** A visitor key is held in tab memory, sent only to the visitor's endpoint, excluded from `sly_data`, telemetry, and storage, and cleared on unload. The default proxy route never receives it.
- **Outcome reporting.** A peer call that was dispatched and then timed out is reported as `unknown_outcome` and is not retried automatically.
- **Image boundary.** `deploy/Dockerfile.backend` copies `backend/cmd/server` plus `backend/internal/proxy`; `deploy/Dockerfile.lambda` copies `backend/cmd/lambda` plus the same proxy. The Wasm engine is absent from both images: an import of `backend/internal/cost`, `backend/internal/catalog`, `backend/internal/rpc`, or `backend/internal/sqlparse` from either entrypoint fails the image build.

### SAST (CodeQL)

Static Application Security Testing runs on every push and pull request through GitHub's CodeQL **default setup**. It analyzes the three languages in this repository: **Go**, **JavaScript/TypeScript**, and the **GitHub Actions** workflows.

- Code scanning results: <https://github.com/fariswirakusuma/Dalangs-QueryPlan/security/code-scanning>
- CodeQL workflow runs: <https://github.com/fariswirakusuma/Dalangs-QueryPlan/actions/workflows/github-code-scanning/codeql>

The latest analysis (run [`47111353599`](https://github.com/fariswirakusuma/Dalangs-QueryPlan/actions/runs/47111353599)) completed all language jobs with **0 open alerts**. The three initial findings were fixed in code: missing workflow permissions, and the Lambda shim's request-forgery alert (the Function URL path/method now come from a fixed `/api/chat` + `/healthz` allowlist; no user-controlled value can choose the network target). Workflow actions are pinned to full commit SHAs and the workflow declares `permissions: contents: read`.

## Development

```bash
./scripts/verify.sh                        # go vet/test, wasm build, contracts, web tests, svelte-check, static build
./scripts/build_wasm.sh                    # web/static/dalangs_cost.wasm + wasm_exec.js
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
#    /dalangs_network.neuro.json,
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

- Index recommendations cover single-column indexes. Composite indexes are not modelled.
- `LEFT JOIN` and `RIGHT JOIN` parse, but are costed as inner joins.
- The default cross-origin peer is published on GitHub Pages. The same-origin `/peers/dba-policy/` bundle remains a demo fallback; a custom URL (or the local `peer_site.cjs`) can override the default in **Peer Network URL**.
- MCP supports multiple servers, `tools/list`, and `tools/call` from the dialog. OAuth-protected MCP servers fail closed, and the agent loop does not auto-select MCP tools; those calls are visitor-initiated.
- The inference path is verified against a stub router and against a provider error response. No successful call to a commercial provider is part of the test suite.
- Catalog state is not persisted across reloads.
