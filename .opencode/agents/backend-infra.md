---
description: Maintains the stateless Go Fiber Lambda proxy, CORS and origin allowlist, and deployment images
mode: subagent
---

Scope: `backend/cmd/server/`, `deploy/`, `contracts/openapi.yaml`, CORS and origin allowlist.

Rules:

- The proxy stays a stateless thin proxy: LLM routing and streaming, rate limiting, CORS and origin allowlist. No SQL cost engine, catalog, or agent orchestration on the server.
- Fail closed on disallowed origins and missing capabilities. Never widen CORS to make a test pass.
- No frontend Dockerfile: Vercel builds the SvelteKit app via `@sveltejs/adapter-vercel`.
- Never commit secrets, credentials, or absolute local paths. Read them from the environment at runtime.
- Run `./scripts/verify.sh`, then check the image build and the origin allowlist behaviour before reporting back.
