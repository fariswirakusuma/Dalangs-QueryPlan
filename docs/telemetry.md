# Telemetry and measured evidence

`web/static/telemetry.json` is the metric vocabulary. The Wasm module emits the `wasm_worker` subset in response `meta`; runtime and UI emit the rest. The **Telemetry** tab renders declared rows and flags any metric emitted without a declaration.

## Rules

- Credentials never recorded as a value, at most a boolean such as `byok_present`.
- Durations and counts only: no SQL text, table names, peer payloads, or visitor identity.
- Panel shows the value the emitter reported; only unit display converts the 64 KiB page count to bytes/MB and byte values to MB in the gauge.

## Measured sample

One run on the development machine (Chromium), **E-Commerce Scale** preset, deterministic **Compute Plan**, after TinyGo migration:

| Measurement | Value | Source metric |
| --- | --- | --- |
| Local execution, end to end | **70.2 ms** | `wasm_exec_duration_ms` + `js_wasm_bridge_overhead_ms` |
| TinyGo Wasm compute | **31.8 ms** | `wasm_exec_duration_ms` |
| JS ↔ Worker bridge | **38.4 ms** | `js_wasm_bridge_overhead_ms` |
| Memory footprint, total | **11.3 MB** | Wasm linear + Wasm heap + JS heap |
| Wasm linear memory | **0.77 MB** (12 × 64 KiB) | `wasm_linear_memory_pages` |
| Wasm heap | **0.56 MB** | `wasm_heap_alloc_bytes` |
| JS heap | **10 MB** | `js_heap_used_bytes` |

Wasm footprint is ~1.3 MB; JS heap is browser-wide and varies with the page, not the module. Standard-Go build measured 2.7 MB linear + 0.5 MB heap for the same query. Values are measured evidence, not a benchmark guarantee; hardware, browser, cold boot, and GC timing move them. Deterministic path makes no LLM call, so `llm_ttft_ms` and `llm_stream_duration_ms` show `—`.

### Reproduce it from the panel

1. Open the app and pick **E-Commerce Scale**.
2. Press **Compute Plan** (or Ctrl+Enter); local Wasm path, no inference request.
3. Open the **Telemetry** tab.
4. **Execution Latency Breakdown**: *Wasm Compute* = `wasm_exec_duration_ms`, *JS-Wasm Bridge* = `js_wasm_bridge_overhead_ms`; sum = local execution figure.
5. **Memory Footprint Gauge**: *Wasm linear* = `wasm_linear_memory_pages` × 64 KiB (page count shown beside it), *Wasm heap* = `wasm_heap_alloc_bytes`, *JS heap* = `js_heap_used_bytes`.
6. `—` means the run produced no such measurement; a first run also reports `wasm_cold_boot_ms` injected by the worker (Go cannot measure its own instantiation).

`wasm_linear_memory_pages` is Go runtime `Sys` bytes / 64 KiB, not a direct `WebAssembly.Memory.buffer.byteLength` read; treat it as a deterministic proxy and the panel labels it as reported.

## Published metrics

All entries from `web/static/telemetry.json` (version 1.0, sampled per run).

| Group | Metric | Unit | Emitter | Meaning |
| --- | --- | --- | --- | --- |
| Local Site Action | `wasm_exec_duration_ms` | ms | wasm_worker | TinyGo Wasm work for the call |
| Local Site Action | `js_wasm_bridge_overhead_ms` | ms | runtime | Round trip minus module execution: postMessage + JSON |
| Local Site Action | `wasm_linear_memory_pages` | pages_64kb | wasm_worker | Go runtime `Sys` / 64 KiB, linear-memory proxy |
| Local Site Action | `wasm_heap_alloc_bytes` | bytes | wasm_worker | Go `HeapAlloc` inside module |
| Local Site Action | `wasm_gc_pause_ms` | ms | wasm_worker | GC pause delta for the call |
| Local Site Action | `js_heap_used_bytes` | bytes | runtime | `performance.memory.usedJSHeapSize` after run |
| Local Site Action | `batch_statements_count` | count | wasm_worker | Statements analyzed in one `analyzeBatch` call |
| Local Site Action | `plan_summary_bytes` | bytes | wasm_worker | Serialized `top_k_summaries` payload size |
| Import / export | `catalog_import_files_count` | count | runtime | Files read in one catalog import (after parse) |
| Import / export | `catalog_import_databases_count` | count | runtime | Databases declared by that import, mount candidates included |
| Import / export | `export_receipt_status` | enum | ui | Audit-receipt state for export UI: `ready`, `blocked`, or `unknown` |
| Wasm internals | `wasm_cold_boot_ms` | ms | wasm_worker | Fetch + instantiate time, measured by worker |
| Wasm internals | `wasm_parse_lower_ms` | ms | wasm_worker | Lex → parse → lower time |
| Wasm internals | `wasm_cost_solve_ms` | ms | wasm_worker | Cost/plan computation time |
| Wasm internals | `go_heap_inuse_bytes` | bytes | wasm_worker | Go `HeapInuse` |
| Wasm internals | `go_gc_cycles` | count | wasm_worker | GC cycles during call |
| Wasm internals | `go_goroutines` | count | wasm_worker | Goroutines at call boundary |
| Agent loop / consent | `agent_loop_total_ms` | ms | runtime | Whole agent run, start to finish |
| Agent loop / consent | `llm_ttft_ms` | ms | runtime | Wait for first model token |
| Agent loop / consent | `llm_stream_duration_ms` | ms | runtime | Full model stream including TTFT |
| Agent loop / consent | `llm_inference_ms` | ms | runtime | Same measured span, Profile 0.3 metric name |
| Agent loop / consent | `orchestration_overhead_ms` | ms | runtime | `agent_loop_total_ms` minus Wasm, bridge, and LLM spans |
| Agent loop / consent | `delegation_depth` | count | runtime | Deepest delegation reached |
| Agent loop / consent | `total_agent_invocations` | count | runtime | Agent invocations in run |
| Agent loop / consent | `tool_call_count` | count | runtime | Tool calls executed |
| Agent loop / consent | `tool_validation_duration_ms` | ms | runtime | JSON Schema validation of tool arguments |
| Agent loop / consent | `user_consent_wait_ms` | ms | runtime | Time consent dialog was open |
| Agent loop / consent | `consent_decision` | enum | runtime | `granted` / `denied` / `not_required` |
| Agent loop / consent | `sly_data_filtered_fields_count` | count | runtime | Private fields withheld from peer |
| Agent loop / consent | `operation_outcome_status` | enum | runtime | `success` / `failed` / `cancelled` / `refused` / `unknown_outcome` |
| Agent loop / consent | `mcp_calls_count` | count | runtime | JSON-RPC requests dispatched by metadata-only MCP bridge |
| Agent loop / consent | `destructive_statements_blocked_count` | count | runtime | MCP apply attempts refused by metadata-only bridge (no write tool) |
| Environment / IPC | `main_thread_blocking_ms` | ms | ui | Long tasks on UI thread |
| Environment / IPC | `os_logical_cores` | cores | runtime | `navigator.hardwareConcurrency` |
| Environment / IPC | `js_heap_limit_bytes` | bytes | runtime | `performance.memory.jsHeapSizeLimit` when exposed |
| Environment / IPC | `worker_ipc_bytes_in` | bytes | runtime | JSON request bytes posted to worker |
| Environment / IPC | `worker_ipc_bytes_out` | bytes | runtime | JSON response bytes received from worker |
| Environment / IPC | `proxy_sse_chunks` | count | runtime | SSE frames received from proxy |
| Environment / IPC | `proxy_bytes_transferred` | bytes | runtime | SSE bytes received from proxy |

## Wasm `meta` mapping

`rpc.Meta` in `backend/internal/rpc` is the `meta` object on every worker response, carrying `wasm_exec_duration_ms`, `wasm_linear_memory_pages`, `wasm_heap_alloc_bytes`, `wasm_gc_pause_ms`, `wasm_cold_boot_ms`, `wasm_parse_lower_ms`, `wasm_cost_solve_ms`, `go_heap_inuse_bytes`, `go_gc_cycles`, `go_goroutines`, `batch_statements_count`, and `plan_summary_bytes`. `wasm_cold_boot_ms` is `0` inside Go; the worker overwrites it with its own measurement before posting.
