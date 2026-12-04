---
description: Maintains the stateless Go Fiber Lambda proxy (model policy, token budget, SSE cancellation, rate limits) and deployment images
mode: subagent
---

Scope: `backend/cmd/server/`, `backend/cmd/lambda/`, `backend/internal/proxy/`, `backend/internal/middleware/`, `deploy/`, `contracts/openapi.yaml`, CORS and origin allowlist.

Rules:

- The proxy stays stateless: LLM routing/streaming, model policy, token budget, rate limiting, CORS/origin allowlist. No SQL engine, catalog, session store, MCP client, or agent orchestration on the server.
- Enforce `model_policy` on the default router (allowlist of supported models, `tool_calling`, `min_context_tokens`) and fail closed for a model outside the list before opening the upstream request.
- Own the completion budget: `MAX_TOKENS_CAP` (default 1024) injects a cap when the request omits `max_tokens` and clamps larger values down. A reasoning model must never run unbounded; the browser-side cap is advisory, the proxy cap is the authority.
- Propagate SSE cancellation from `c.Context().Done()` to the upstream request; send `: ping\n\n` heartbeats so a dead stream is visible; never buffer the whole response.
- Per-IP rate limiting, an explicit origin allowlist (never `*`), and no credential, SQL, or query logging. `UPSTREAM_KEY` is server-side only; a BYOK forwarder passes the visitor's authorization header through unchanged instead of substituting the publisher key.
- Build the module layout so `backend/` produces both the proxy binary and the `dalangs_cost.wasm` artifact, with the `.wasm` copied to `web/static/`; both Dockerfiles copy only their own entrypoint plus `internal/proxy`.
- Fail closed on disallowed origins and missing capabilities. Never widen CORS to make a test pass.
- Never commit secrets, credentials, or absolute local paths; read them from the environment at runtime.
- Run `./scripts/verify.sh`; with `VERIFY_CONTAINERS=1` also build the images and run `scripts/container_smoke.sh` before reporting back.
