# Dalangs-QueryPlan-Agentic

Dalangs-QueryPlan-Agentic is a browser-native multi-agent SQL execution plan optimizer and WebAssembly runtime profiler built strictly to the Worldwide Agentic Web MVP (Profile 0.3) specification. Rather than relying on heavy server-side agent orchestrators or letting LLMs hallucinate query cost numbers, our site publishes a portable, CORS-enabled multi-agent graph (agent-manifest.json + resolved Neuro SAN HOCON/JSON) that executes directly inside the visitor's browser. Using a SvelteKit frontend, a JavaScript browser runtime, and a deterministic Go-to-WebAssembly cost model registered as a Local Site Action inside a Web Worker, specialized agents detect scan/join bottlenecks and project index optimizations—while a built-in telemetry panel benchmarks Wasm linear memory, JS-Wasm bridge overhead, and agent loop latency. Every write optimization, third-party MCP call, or cross-origin peer agent delegation enforces strict JSON Schema validation, sly_data deny-by-default isolation, bounded execution, BYOK inference support, and explicit user consent.

## Architecture

![Dalangs-QueryPlan-Agentic architecture](assets/drawio/Architecture.png)

Source: [`assets/drawio/Architecture.drawio`](assets/drawio/Architecture.drawio). The diagram splits the system into a build/dev loop (OpenCode + `AGENTS.md`), the in-browser runtime (SvelteKit UI, JS multi-agent runtime, Go Wasm worker), and the external network boundaries (stateless Go Fiber proxy, BYOK, peer agent, MCP). Local development runs the Fiber proxy from `Dockerfile.backend` on `localhost:9090` and the static SvelteKit build from `Dockerfile.frontend` on `localhost:3030`; the production path is `Dockerfile.lambda` for AWS Lambda plus a Vercel build of the same SvelteKit output.

## Development

```bash
./scripts/verify.sh          # full gate: go vet/test, wasm build, contracts, web tests, svelte-check, static build
./scripts/build_wasm.sh      # web/static/dalangs_cost.wasm + wasm_exec.js
node scripts/test_wasm.cjs    # execute the artifact outside the browser
./scripts/run_local_proxy.sh # compose: :9090 with Lambda caps (256 MB, 0.25 vCPU, read-only)
(cd web && npm install && npm run dev)   # http://localhost:3030, /api proxied to :9090
(cd backend && go test ./internal/...)
```

Ports are deliberately not the common defaults: **9090** for the proxy and **3030** for the frontend, so a stale Vite/Express instance from another project cannot collide. Override with `PORT` and `WEB_PORT` (compose) or `DALANGS_PROXY_URL` and `DALANGS_WEB_PORT` (Vite). Vite runs with `strictPort: true`, so it fails instead of silently moving to a port the proxy does not allow.

The proxy is stateless: without `UPSTREAM_KEY` it answers `503` on `/api/chat`, so a visitor's BYOK key is the only path to inference. The app does not fail without it — with no credential configured the same three agents run deterministically from the Wasm plan and the badge reads `deterministic · no credential`.

### Containers and deployment

```bash
./scripts/dev.sh                              # proxy in its capped container + SvelteKit on the host (HMR)
docker compose -f deploy/docker-compose.yml --profile full up --build --wait   # proxy + built frontend
./scripts/run_local_proxy.sh --wait            # proxy only, :9090 with Lambda caps
VERIFY_CONTAINERS=1 ./scripts/verify.sh        # build every image, assert the boundary, check the YAML
sam build --template deploy/template.yaml && sam deploy --guided
```

`deploy/Dockerfile.backend` (dev) and `deploy/Dockerfile.lambda` (prod) copy only `backend/cmd/server` and `backend/internal/proxy`, so the Wasm engine is not in the image at all: a stray import into `cmd/server` fails the image build instead of quietly linking the planner into Lambda. `scripts/check_image.sh` asserts the built image carries `/server` and none of `.wasm`, `wasm_exec.js`, `go.mod`, `node_modules`, or `internal/`.

`deploy/docker-compose.yml` adds a healthcheck that runs `/server -healthcheck` — distroless has no shell and no curl — which is what `--wait` and CI rely on. The proxy also fails fast at boot: `ALLOWED_ORIGINS=*` stops the container with `must list exact origins`, and CI asserts exactly that.

`deploy/Dockerfile.frontend` is the third image: a `node:24-alpine` stage runs `npm ci && npm run build`, then nginx serves `web/build` with `application/wasm` for the module and a `200.html` SPA fallback. `VITE_API_BASE` is a build argument, so the browser calls the proxy origin directly instead of assuming a same-origin rewrite.

`deploy/template.yaml` deploys the Lambda image behind a Function URL. It sets no function-level CORS on purpose: the Fiber origin guard is the single authority, and two CORS layers would duplicate headers and could answer a preflight the proxy would have refused.

`scripts/container_smoke.sh` is the mandatory runtime guard: it starts the built image against `scripts/mock_sse.cjs` and asserts, over TCP, that `/healthz` is 200, that a preflight from the allowlisted origin returns exactly that origin (never `*`), that a foreign origin is refused with 403 and no allow-origin header, and that `/api/chat` streams to `data: [DONE]` under `--read-only --memory=256m`. `app.Test()` cannot prove any of this, so both CI and `VERIFY_CONTAINERS=1` run it; the guard itself is checkable with `SMOKE_ALLOWED_ORIGINS="http://localhost:3030,https://evil.example"`, which must fail.

`scripts/e2e.sh` drives Chromium against the built image (Playwright): it checks that the published network validates, that a plan is computed in the Wasm worker and projected to an index, that DDL parses into a new catalog, that an out-of-catalog query reports a source position, and that denying consent leaves the peer call refused. Run it alone, or through `VERIFY_E2E=1 ./scripts/verify.sh`; CI always runs it against the composed stack.

`scripts/e2e-inference.sh` proves the inference path without a provider key: it points the proxy at `scripts/mock_sse.cjs` in orchestrator mode, so the model turn requests `run_cost_model`, the browser executes it in the worker, and the second turn's JSON must pass the orchestrator's output schema. That is the guard for the `/inference` dialog being real rather than decorative.

`scripts/check_image.sh`, the smoke guard, the browser E2E, and the compose healthcheck are exercised by `VERIFY_CONTAINERS=1` / `VERIFY_E2E=1`; plain `./scripts/verify.sh` stays daemon-free.

## The contract set

Four static files, four responsibilities, one gate. Keeping them separate means a
change to the agent graph cannot ripple into the HTTP proxy, and vice versa.

| File | Responsibility | Pins |
| --- | --- | --- |
| `web/static/agent-manifest.json` | Public identity ("KTP") read by the browser and by any external agent | Network id, front agent, declared limits, local site action, BYOK storage policy, published documents |
| `web/static/dalangs_network.json` | Topology and orchestration rules read by `validator.ts` and `runtime.ts` before the first model call | The three agents, tool schemas, `max_delegation_depth`, peers, `sly_data` policy |
| `contracts/openapi.yaml` | HTTP contract between the browser and the Go Fiber proxy | `/healthz`, `/api/chat`, the SSE stream, status codes |
| `web/static/telemetry.json` | Observability vocabulary for the Wasm worker and the runtime | Exact metric names, units, and who emits each one |

They are validated **together**, not file by file: `validateContractSet()` in the
browser and `checkContractSet()` in `internal/contracts` refuse the app when the
manifest and the network disagree on the front agent, a limit, the artifact, or
the peer list — before any model call or worker boot. CI runs the Go half on
every commit.

`sly_data` stays deny-by-default across that boundary. The BYOK key lives in tab
memory only and is explicitly refused by `slydata.ts` if anything tries to place
it in `sly_data`, telemetry, or storage.

## Browser runtime

Three layers, each with a contract of its own:

| Layer | Where | What it guarantees |
| --- | --- | --- |
| Wasm bridge | `web/src/lib/wasm/` | The module runs in a module Web Worker. Every request carries a monotonic id and a response older than the latest id is dropped; `ready()` resolves only after `dalangsCall` exists, so the first call is not charged for module boot. |
| Agent runtime | `web/src/lib/agents/` | Network validation, input/output JSON Schema checks, a bounded loop (`max_turns`, `max_agent_invocations`, `max_delegation_depth`, `max_remote_calls`), `AbortController` cancellation, `sly_data` deny-by-default, and `unknown_outcome` for a dispatched call that times out — never auto-retried. |
| UI | `web/src/routes/`, `web/src/lib/components/` | Catalog/SQL editor, before/after plan, agent trace, consent dialog that shows target and arguments, and a telemetry panel that renders exactly what `web/static/telemetry.json` declares. |

The three AI tasks are three agents, so each one owns an endpoint slot: in the Inference dialog every agent (`query_orchestrator`, `plan_detector`, `index_projector`) can inherit the default slot or point at its own router/BYOK endpoint and model. A run reports `mixed` when agents used different slots, and the trace records the mode per invocation.

The BYOK key lives in a page variable only: it is never written to storage, `sly_data`, or telemetry, is sent only to the visitor's own endpoint, and is wiped on unload. The default router never receives it.

`web/static/` is the Vercel Root Directory's static root, so `/agent-manifest.json`, `/dalangs_network.json`, `/telemetry.json`, `/presets/`, `/schemas/`, `/peers/`, `/dalangs_cost.wasm`, and `/wasm_exec.js` are served at the domain root next to the app.
