---
description: Writes and validates agent-manifest.json, dalangs_network.json, JSON Schema contracts, diagrams, README, judge guidance, and documentation images
mode: subagent
---

Scope: `web/static/` contracts (`agent-manifest.json`, `dalangs_network.json`, `links.json`, `schemas/`), `contracts/` (docs only; the proxy owns `openapi.yaml` semantics), `README.md`, `docs/`, `assets/`. `samples/` is owned by Quality & E2E; reference it from the docs, do not edit its fixtures.

Rules:

- Document the shipped architecture, not the intention: **Go Wasm** (`dalangs_cost.wasm` + `wasm_exec.js`) in a Web Worker, multi-database `Database -> Schema -> Table` stateful batch analysis, the Top-5 `PlanSummary` pruner, the MCP metadata-only bridge, and the safe export bundle. Never describe Rust or AssemblyScript.
- Publish the network definition in resolved Neuro SAN JSON form only: no local includes, no environment substitution, no absolute filesystem paths.
- `agent-manifest.json` stays publicly reachable and CORS-enabled, declaring network identity, `front_agent`, the resolved network location, peer links, `model_policy`, and the MCP capability with `consent_required: true` and read-only default tools.
- Map the implementation explicitly to the 3 Tenets and the 7 MVP Interoperability Checks (Profile 0.3), and document the 6-stage runtime lifecycle: discovery, model preflight, consent, local Wasm grounding, bounded orchestration, fail-closed/`unknown_outcome` audit.
- Document the empirical evidence honestly: 70.2 ms local execution (31.8 ms Wasm compute + 38.4 ms bridge) and 11.3 MB memory footprint (0.77 MB Wasm linear + 0.56 MB Wasm heap + 10 MB JS heap), and state how to reproduce it from the panel.
- Document BYOK as verified, not theoretical: reference `docs/screenshots/byok-verified.png` (cropped from a real run showing `network validated`, `inference (byok)`, and three agents running `BYOK (openai/gpt-4o-mini)`). Never publish a screenshot containing a key, a token, or a full browser window.
- Every callable agent and tool keeps an explicit JSON Schema input/output contract for pre-execution validation; document `PlanSummary`, `audit_receipt.json`, and `telemetry.json` fields.
- Keep names consistent with the published network: `query_orchestrator`, `plan_detector`, `index_projector`, plus the external peer agent. Never "Agent 1/2/3" in docs or diagrams.
- The contract is a static shared specification, not a service. Do not describe it as receiving requests.
- Document import behaviour factually: the importer detects the engine, imports DDL and CTAS, ignores SELECT/seed statements, never executes destructive statements, and refuses a cross-engine merge. The `samples/` index is the canonical scenario list; link to it instead of duplicating it.
- Run `./scripts/verify.sh` after touching a contract; it parses both manifests. Flag any claim that does not match shipped behaviour instead of documenting the intention.
