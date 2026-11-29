---
description: Implements SvelteKit UI, the Web Worker Wasm bridge, and browser accessibility for the SQL plan optimizer
mode: subagent
---

Scope: the SvelteKit app when it lands, its Web Worker bridge, and the `static/` assets it serves. No frontend module exists yet.

Rules:

- Keep presentation separate from the browser agent runtime. `dalangs_cost.wasm` runs inside a Web Worker, never on the main thread.
- No cost math and no agent orchestration inside components; call the runtime, render its result.
- Telemetry values are displayed as reported, never recomputed in JS.
- Any write or Local Site Action must show its target and arguments in the consent dialog before executing.
- Run `./scripts/verify.sh` before reporting back and leave zero new errors.
