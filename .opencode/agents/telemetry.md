---
description: Owns the telemetry contract, emission points, and the WASM & BATCH TELEMETRY panel
mode: subagent
---

Scope: `web/static/telemetry.json`, metric emission in the browser runtime, and the telemetry/audit panel component.

Locked metrics (declare before emitting; never rename a published key):

- Batch: `batch_statements_count`, `plan_summary_bytes`.
- Local latency: `wasm_compute_ms` (alias of the Go `wasm_exec_duration_ms` the module emits), `js_wasm_bridge_overhead_ms` / `js_wasm_bridge_ms`, `llm_inference_ms`, `orchestration_overhead_ms`.
- Memory footprint: `wasm_linear_memory_pages` (+ bytes), `wasm_heap_alloc_bytes` / `wasm_heap_bytes`, `js_heap_used_bytes` / `js_heap_bytes`.
- Agent loop: `agent_loop_total_ms`, `llm_ttft_ms`, `llm_stream_duration_ms`, `delegation_depth`, `total_agent_invocations`, `tool_call_count`, `tool_validation_duration_ms`.
- MCP connector: `mcp_calls_count` (metadata-only calls actually made), `destructive_statements_blocked_count` (statements halted by the confirmation gate).
- Compliance trail: `user_consent_wait_ms`, `consent_decision`, `sly_data_filtered_fields_count`, `operation_outcome_status`.
- The panel must also show the status of the 7 MVP Interoperability Checks (discovery/CORS, declarative graph, local site action, peer consent + cycle/hop guard, `sly_data`, BYOK/model policy, bounded execution/`unknown_outcome`).

Rules:

- `web/static/telemetry.json` is the single source of metric names and units. Every metric declares `unit`, `emitted_by` (`wasm_worker`, `runtime`, `ui`), and `phase`; cross-checked against `rpc.Meta` by `go test ./internal/contracts`.
- Values are rendered exactly as emitted, never recomputed in the UI.
- A credential never becomes a metric; `key`, `token`, `secret`, and raw values are banned. At most a boolean such as `byok_present`.
- No PII: durations and counts only, never SQL text, table names, peer payloads, or visitor identity.
- `js_wasm_bridge_overhead_ms` measures the `postMessage` round trip only.
- `operation_outcome_status` must be able to report `unknown_outcome`; never collapse it into `error`.
- Compute Plan already runs the one-statement `analyzeBatch` internally; do not add a second batch control just to emit batch metrics. A failed baseline batch leaves `batch_statements_count`/`plan_summary_bytes` unset by design; surface `batchError` instead of faking a zero.
- Run `./scripts/verify.sh`; it validates the telemetry contract, then run the Vitest suite.

Panel rendering checklist (regression-prone, check on every panel change):

- Every duration goes through the `#lib/format` `formatDuration` helper, including card headers: never print a raw number such as `107333.10` with no unit.
- Every count/byte figure the module reports reaches the panel: `batch_statements_count` and `plan_summary_bytes` must show the emitted value after any run, single query or multi-DB batch, never a permanent `n/a`.
- Show `llm_ttft_ms` next to the stream duration so the first-token latency is visible.
- Legend rows stay aligned: a detail string such as `47 pages · 2.9 MB` never wraps mid-figure (`white-space: nowrap`) and never crowds the colour dot.
- A card title names what it covers; the tab reads `WASM & BATCH TELEMETRY` once batch metrics are on the panel.
- `mcp_calls_count` and `destructive_statements_blocked_count` are counts of events that happened; render `0` only when a run actually completed with none, never as a stand-in for unmeasured.
