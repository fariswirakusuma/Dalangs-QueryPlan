# Dalangs-QueryPlan-Agentic

Dalangs-QueryPlan-Agentic is a browser-native multi-agent SQL execution plan optimizer and WebAssembly runtime profiler built strictly to the Worldwide Agentic Web MVP (Profile 0.3) specification. Rather than relying on heavy server-side agent orchestrators or letting LLMs hallucinate query cost numbers, our site publishes a portable, CORS-enabled multi-agent graph (agent-manifest.json + resolved Neuro SAN HOCON/JSON) that executes directly inside the visitor's browser. Using a SvelteKit frontend, a JavaScript browser runtime, and a deterministic Go-to-WebAssembly cost model registered as a Local Site Action inside a Web Worker, specialized agents detect scan/join bottlenecks and project index optimizations—while a built-in telemetry panel benchmarks Wasm linear memory, JS-Wasm bridge overhead, and agent loop latency. Every write optimization, third-party MCP call, or cross-origin peer agent delegation enforces strict JSON Schema validation, sly_data deny-by-default isolation, bounded execution, BYOK inference support, and explicit user consent.

## Architecture

![Dalangs-QueryPlan-Agentic architecture](assets/drawio/Architecture.png)

Source: [`assets/drawio/Architecture.drawio`](assets/drawio/Architecture.drawio). The diagram splits the system into a build/dev loop (OpenCode + `AGENTS.md`), the in-browser runtime (SvelteKit UI, JS multi-agent runtime, Go Wasm worker), and the external network boundaries (stateless Go Fiber proxy, BYOK, peer agent, MCP). Local development runs the Fiber proxy from `Dockerfile.backend` on `localhost:8080`; the production path is `Dockerfile.lambda` for AWS Lambda plus a Vercel build of the SvelteKit app — the frontend has no Dockerfile.

## Development

```bash
./scripts/verify.sh          # full gate: go vet/test, wasm build, contracts, npm check
./scripts/build_wasm.sh      # static/dalangs_cost.wasm + wasm_exec.js
node scripts/test_wasm.cjs    # execute the artifact outside the browser
./scripts/run_local_proxy.sh # compose: :8080 with Lambda caps (256 MB, 0.25 vCPU, read-only)
(cd backend && go test ./internal/...)
```

The proxy is stateless: without `UPSTREAM_KEY` it answers `503` on `/api/chat` so the browser BYOK path stays the only way to inference.
