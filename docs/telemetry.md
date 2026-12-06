# Telemetry and measured evidence

`web/static/telemetry.json` is the metric vocabulary. The Wasm module emits the
`wasm_worker` subset in its response `meta`; the runtime and UI emit the rest.
The **WASM & BATCH TELEMETRY** panel renders the declared rows and flags any
metric that was emitted without a declaration.

## Rules

- Credentials are never recorded as a value, at most a boolean such as
  `byok_present`.
- Durations and counts only: no SQL text, table names, peer payloads, or visitor
  identity.
- The panel shows the value the emitter reported. The only conversion is unit
  display: the 64 KiB page count becomes a byte/MB figure, and byte values are
  formatted as MB in the gauge.

## Measured sample

One run on the development machine, Chromium, with the E-Commerce Scale preset
and the deterministic **Compute Plan** path, after the TinyGo migration. The
panel reported:

| Measurement | Value | Source metric |
| --- | --- | --- |
| Local execution, end to end | **70.2 ms** | `wasm_exec_duration_ms` + `js_wasm_bridge_overhead_ms` |
| TinyGo Wasm compute | **31.8 ms** | `wasm_exec_duration_ms` |
| JS ↔ Worker bridge | **38.4 ms** | `js_wasm_bridge_overhead_ms` |
| Memory footprint, total | **11.3 MB** | Wasm linear + Wasm heap + JS heap |
| Wasm linear memory | **0.77 MB** (12 × 64 KiB) | `wasm_linear_memory_pages` |
| Wasm heap | **0.56 MB** | `wasm_heap_alloc_bytes` |
| JS heap | **10 MB** | `js_heap_used_bytes` |

The Wasm-side footprint is **~1.3 MB** (0.77 MB linear + 0.56 MB heap); the JS
heap is browser-wide and varies with the page, not the module. The standard-Go
build measured 2.7 MB linear memory and 0.5 MB heap for the same query.

These are measured values from the panel, not a benchmark guarantee. Different
hardware, browser, cold boot, and garbage-collection timing move them. The
deterministic path makes no LLM call, so `llm_ttft_ms` and
`llm_stream_duration_ms` are `n/a` for this sample.

### Reproduce it from the panel

1. Open the app and pick the **E-Commerce Scale** preset.
2. Press **Compute Plan** (or Ctrl+Enter). This runs the local Wasm path with no
   inference request.
3. Open the **WASM & BATCH TELEMETRY** panel (the *Telemetry & Audit* tab in the current build).
4. Read **Execution Latency Breakdown**: *Wasm Compute* is
   `wasm_exec_duration_ms`, *JS-Wasm Bridge* is `js_wasm_bridge_overhead_ms`.
   Their sum is the local execution figure.
5. Read **Memory Footprint Gauge**: *Wasm linear* is
   `wasm_linear_memory_pages` × 64 KiB (the page count is shown beside it),
   *Wasm heap* is `wasm_heap_alloc_bytes`, and *JS heap* is
   `js_heap_used_bytes`.
6. `n/a` means this run did not produce that measurement. A first run also
   reports `wasm_cold_boot_ms`, which the worker injects because the Go module
   cannot measure its own instantiation.

The module computes `wasm_linear_memory_pages` from the Go runtime's `Sys`
bytes divided by 64 KiB rather than from a direct
`WebAssembly.Memory.buffer.byteLength` read. Treat the linear-memory figure as a
deterministic proxy; the panel labels it the way the module reports it.

## Published metrics

All entries are from `web/static/telemetry.json` (version 1.0, sampled per run).

### Local Site Action

| Metric | Unit | Emitter | Meaning |
| --- | --- | --- | --- |
| `wasm_exec_duration_ms` | ms | wasm_worker | TinyGo Wasm work for the call |
| `js_wasm_bridge_overhead_ms` | ms | runtime | Round trip minus module execution: postMessage + JSON |
| `wasm_linear_memory_pages` | pages_64kb | wasm_worker | Go runtime `Sys` / 64 KiB, used as the linear-memory proxy |
| `wasm_heap_alloc_bytes` | bytes | wasm_worker | Go `HeapAlloc` inside the module |
| `wasm_gc_pause_ms` | ms | wasm_worker | GC pause delta for the call |
| `js_heap_used_bytes` | bytes | runtime | `performance.memory.usedJSHeapSize` after the run |
| `batch_statements_count` | count | wasm_worker | Statements analyzed in one `analyzeBatch` call |
| `plan_summary_bytes` | bytes | wasm_worker | Serialized `top_k_summaries` payload size |

### Catalog import and export

| Metric | Unit | Emitter | Meaning |
| --- | --- | --- | --- |
| `catalog_import_files_count` | count | runtime | Files read in one catalog import; recorded after the import parses |
| `catalog_import_databases_count` | count | runtime | Databases declared by that import, mount candidates included |
| `export_receipt_status` | enum | ui | Declared audit-receipt states for the export UI: `ready`, `blocked`, or `unknown` |

### Wasm internals

| Metric | Unit | Emitter | Meaning |
| --- | --- | --- | --- |
| `wasm_cold_boot_ms` | ms | wasm_worker | Fetch + instantiate time, measured by the worker |
| `wasm_parse_lower_ms` | ms | wasm_worker | Lex → parse → lower time |
| `wasm_cost_solve_ms` | ms | wasm_worker | Cost/plan computation time |
| `go_heap_inuse_bytes` | bytes | wasm_worker | Go `HeapInuse` |
| `go_gc_cycles` | count | wasm_worker | GC cycles during the call |
| `go_goroutines` | count | wasm_worker | Goroutines at the call boundary |

### Agent loop, consent, and outcome

| Metric | Unit | Emitter | Meaning |
| --- | --- | --- | --- |
| `agent_loop_total_ms` | ms | runtime | Whole agent run, start to finish |
| `llm_ttft_ms` | ms | runtime | Wait for the first model token |
| `llm_stream_duration_ms` | ms | runtime | Full model stream, including TTFT |
| `llm_inference_ms` | ms | runtime | Same measured span, published under the Profile 0.3 metric name |
| `orchestration_overhead_ms` | ms | runtime | `agent_loop_total_ms` minus the measured Wasm, bridge, and LLM spans |
| `delegation_depth` | count | runtime | Deepest delegation reached |
| `total_agent_invocations` | count | runtime | Agent invocations in the run |
| `tool_call_count` | count | runtime | Tool calls executed |
| `tool_validation_duration_ms` | ms | runtime | JSON Schema validation of tool arguments |
| `user_consent_wait_ms` | ms | runtime | Time the consent dialog was open |
| `consent_decision` | enum | runtime | `granted` / `denied`, or `not_required` |
| `sly_data_filtered_fields_count` | count | runtime | Private fields withheld from a peer |
| `operation_outcome_status` | enum | runtime | `success` / `failed` / `cancelled` / `refused` / `unknown_outcome` |
| `mcp_calls_count` | count | runtime | JSON-RPC requests dispatched by the metadata-only MCP bridge |
| `destructive_statements_blocked_count` | count | runtime | MCP apply attempts refused by the metadata-only bridge (no write tool) |

### Environment, IPC, and network

| Metric | Unit | Emitter | Meaning |
| --- | --- | --- | --- |
| `main_thread_blocking_ms` | ms | ui | Long tasks observed on the UI thread |
| `os_logical_cores` | cores | runtime | `navigator.hardwareConcurrency` |
| `js_heap_limit_bytes` | bytes | runtime | `performance.memory.jsHeapSizeLimit` when exposed |
| `worker_ipc_bytes_in` | bytes | runtime | JSON request bytes posted to the worker |
| `worker_ipc_bytes_out` | bytes | runtime | JSON response bytes received from the worker |
| `proxy_sse_chunks` | count | runtime | SSE frames received from the proxy |
| `proxy_bytes_transferred` | bytes | runtime | SSE bytes received from the proxy |

## Wasm `meta` mapping

`rpc.Meta` in `backend/internal/rpc` is the `meta` object in every worker
response. It
carries `wasm_exec_duration_ms`, `wasm_linear_memory_pages`,
`wasm_heap_alloc_bytes`, `wasm_gc_pause_ms`, `wasm_cold_boot_ms`,
`wasm_parse_lower_ms`, `wasm_cost_solve_ms`, `go_heap_inuse_bytes`,
`go_gc_cycles`, `go_goroutines`, `batch_statements_count`, and
`plan_summary_bytes`. The `wasm_cold_boot_ms` field is always `0` inside Go; the
worker overwrites it with its own measurement before posting the response.
