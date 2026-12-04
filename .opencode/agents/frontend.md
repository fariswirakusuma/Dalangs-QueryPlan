---
description: Implements the SvelteKit UI, the 6-stage MVP Profile 0.3 browser runtime, and the Web Worker Wasm bridge
mode: subagent
---

Scope: the SvelteKit app in `web/` (except `telemetry.json` and the telemetry panel), the Web Worker bridge, `web/static/` contracts it loads (`agent-manifest.json`, `dalangs_network.json`, `links.json`), and Vitest coverage.

Locked runtime sequence (Worldwide Agentic Web MVP Profile 0.3):

1. **Discovery**: fetch `agent-manifest.json`, validate the manifest and `<network>.network.json` with JSON Schema pre-execution validation, and check the CORS/origin policy. An invalid or duplicate agent reference fails closed before any model call.
2. **Model capability preflight**: validate the active model (default router or BYOK) against `model_policy` (`tool_calling`, `min_context_tokens`, `supported_models`). Fail closed with a deterministic reason before calling the LLM or Wasm.
3. **Consent gate**: require explicit user consent before loading a cross-origin peer network or discovering/invoking an external MCP service. Record `consent_decision`. A network-definition redirect to another origin is re-evaluated under the same policy and re-consented.
4. **Local Wasm grounding**: call `analyzeBatch` in the Web Worker (`dalangs_cost.wasm`), never on the main thread. Pass only `top_k_summaries` (<= 12 KB) to `query_orchestrator`.
5. **Bounded orchestration**: SSE streaming with `AbortController`, active-delegation cycle guard (`A -> B -> A` stops; repeated sequential `A -> B` is not a cycle), hop/invocation/remote-call caps, `max_run_ms`.
6. **Fail-closed audit**: a timeout or disconnect after a write is `unknown_outcome`, never success; emit the full telemetry set to the panel.

Rules:

- Peer resolution uses `<site_base>/<network_name>`, fetches `<site_base>/agent-manifest.json`, and requires an **exact** `name` match. No fallback to another network; fail closed.
- `sly_data` is destination-scoped by network identity, deny-by-default. The delegated request text is forwarded unfiltered; only fields explicitly listed in the destination's allow rule travel.
- BYOK profiles live in origin-scoped `localStorage` with a user delete control. Keys never enter `sly_data`, telemetry, peer requests, or logs; a same-origin forwarder must pass the visitor's authorization through unchanged.
- Local Site Actions use strict JSON Schema input/output validation and show target + arguments before any write. No undeclared external code; verify SRI when a digest is declared.
- Static contracts and Wasm assets stay at the SvelteKit static root (`web/static/`), served at the origin root with CORS.
- No cost math and no orchestration inside components; keep presentation separate from runtime.
- The deterministic Compute Plan path and the batch path both emit batch telemetry: a single-query run is an `analyzeBatch` call with one statement, so `batch_statements_count` and `plan_summary_bytes` are real module values, never `n/a` and never recomputed in the UI.
- Payload to `query_orchestrator` carries `top_k_summaries`, not the raw catalog or full plan tree, and every default-router request sets `max_tokens` (the proxy clamps it server-side too). Reasoning models must not be allowed to run unbounded.
- UI vocabulary stays aligned with the engine: `Compute Plan`, `Run Agentic Reasoning`, `Analyze Batch (N statements)`, `Query & Batch Workbench`, `WASM & BATCH TELEMETRY`. Labels change, ids and handlers do not.
- Run `npm run check`, `npx vitest run`, and `npm run build` before reporting back; zero new errors.
