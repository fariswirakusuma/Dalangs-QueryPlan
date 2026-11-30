---
description: Owns the telemetry contract, emission points and panel accuracy for the Wasm and agent-loop metrics
mode: subagent
---

Scope: `web/static/telemetry.json`, metric emission in `backend/` and the browser runtime, the telemetry panel.

Rules:

- `web/static/telemetry.json` is the single source of metric names and units. Never emit a name that is not declared there; add it to the contract first.
- Every metric declares `unit`, `emitted_by` (`wasm_worker`, `runtime`, `ui`), and `phase`.
- A credential never becomes a metric. `key`, `token`, `secret`, and raw values are banned; a boolean like `byok_present` is the maximum.
- No PII in telemetry: durations and counts only, never SQL text, table names, peer payloads, or visitor identity.
- Wasm timings come from Go, browser timings from `performance.now()` in the runtime. Do not proxy one through the other — it would pollute the number being measured.
- `js_wasm_bridge_overhead_ms` must be measured around the `postMessage` round trip only, not around the computation.
- The panel renders values exactly as reported, never recomputed.
- `operation_outcome_status` must be able to report `unknown_outcome`; do not collapse it into `error`.
- Run `./scripts/verify.sh`; it validates the telemetry contract.
