# Dalangs-QueryPlan-Agentic

Dalangs-QueryPlan-Agentic is a browser-native multi-agent SQL execution plan optimizer and WebAssembly runtime profiler built strictly to the Worldwide Agentic Web MVP (Profile 0.3) specification. Rather than relying on heavy server-side agent orchestrators or letting LLMs hallucinate query cost numbers, our site publishes a portable, CORS-enabled multi-agent graph (agent-manifest.json + resolved Neuro SAN HOCON/JSON) that executes directly inside the visitor's browser. Using a SvelteKit frontend, a JavaScript browser runtime, and a deterministic Go-to-WebAssembly cost model registered as a Local Site Action inside a Web Worker, specialized agents detect scan/join bottlenecks and project index optimizations—while a built-in telemetry panel benchmarks Wasm linear memory, JS-Wasm bridge overhead, and agent loop latency. Every write optimization, third-party MCP call, or cross-origin peer agent delegation enforces strict JSON Schema validation, sly_data deny-by-default isolation, bounded execution, BYOK inference support, and explicit user consent.

## Architecture

![Dalangs-QueryPlan-Agentic architecture](assets/drawio/Architecture.png)

Source: [`assets/drawio/Architecture.drawio`](assets/drawio/Architecture.drawio). The diagram splits the system into a build/dev loop (OpenCode + `AGENTS.md`), the in-browser runtime (SvelteKit UI, JS multi-agent runtime, Go Wasm worker), and the external network boundaries (stateless Go Fiber proxy, BYOK, peer agent, MCP). Local development runs the Fiber proxy from `Dockerfile.backend` on `localhost:8080`; the production path is `Dockerfile.lambda` for AWS Lambda plus a Vercel build of the SvelteKit app — the frontend has no Dockerfile.

## Development

```bash
./scripts/verify.sh          # full gate: go vet/test, wasm build, contracts, web tests, svelte-check, static build
./scripts/build_wasm.sh      # web/static/dalangs_cost.wasm + wasm_exec.js
node scripts/test_wasm.cjs    # execute the artifact outside the browser
./scripts/run_local_proxy.sh # compose: :8080 with Lambda caps (256 MB, 0.25 vCPU, read-only)
(cd web && npm install && npm run dev)   # http://localhost:5173, /api proxied to :8080
(cd backend && go test ./internal/...)
```

The proxy is stateless: without `UPSTREAM_KEY` it answers `503` on `/api/chat` so the browser BYOK path stays the only way to inference. The app does not fail without it — with no credential configured the same three agents run deterministically from the Wasm plan and the badge reads `deterministic · no credential`.

## Browser runtime

Three layers, each with a contract of its own:

| Layer | Where | What it guarantees |
| --- | --- | --- |
| Wasm bridge | `web/src/lib/wasm/` | The module runs in a module Web Worker. Every request carries a monotonic id and a response older than the latest id is dropped; `ready()` resolves only after `dalangsCall` exists, so the first call is not charged for module boot. |
| Agent runtime | `web/src/lib/agents/` | Network validation, input/output JSON Schema checks, a bounded loop (`max_turns`, `max_agent_invocations`, `max_delegation_depth`, `max_remote_calls`), `AbortController` cancellation, `sly_data` deny-by-default, and `unknown_outcome` for a dispatched call that times out — never auto-retried. |
| UI | `web/src/routes/`, `web/src/lib/components/` | Catalog/SQL editor, before/after plan, agent trace, consent dialog that shows target and arguments, and a telemetry panel that renders exactly what `web/static/telemetry.json` declares. |

The BYOK key lives in a page variable only: it is never written to storage, `sly_data`, or telemetry, is sent only to the visitor's own endpoint, and is wiped on unload. The default router never receives it.

`web/static/` is the Vercel Root Directory's static root, so `/agent-manifest.json`, `/dalangs_network.json`, `/telemetry.json`, `/presets/`, `/schemas/`, `/peers/`, `/dalangs_cost.wasm`, and `/wasm_exec.js` are served at the domain root next to the app.
