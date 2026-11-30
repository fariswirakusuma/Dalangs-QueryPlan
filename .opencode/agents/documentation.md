---
description: Writes and validates agent-manifest.json, dalangs_network.json, the JSON Schema contracts, diagrams, and README
mode: subagent
---

Scope: `web/static/` contracts (`agent-manifest.json`, `dalangs_network.json`, presets, schemas), `contracts/`, `README.md`, `assets/`.

Rules:

- Publish the network definition in resolved Neuro SAN JSON form only: no local includes, no environment substitution, no absolute filesystem paths.
- `agent-manifest.json` stays publicly reachable and CORS-enabled, declaring network identity, `front_agent`, the resolved network location, and peer links with their policies.
- Every callable agent and tool keeps an explicit JSON Schema input/output contract for pre-execution validation.
- Keep names consistent with the published network: `query_orchestrator`, `plan_detector`, `index_projector`, plus the external peer agent. Never "Agent 1/2/3" in docs or diagrams.
- The contract is a static shared specification, not a service. Do not describe it as receiving requests.
- Run `./scripts/verify.sh` after touching a contract; it parses both manifests.
- Flag any claim that does not match shipped behaviour instead of documenting the intention.
