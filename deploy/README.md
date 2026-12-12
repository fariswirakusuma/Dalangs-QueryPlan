# Deployment

Two artifacts are published from this repository:

- `web/` — SvelteKit static build (Vercel, or nginx in the compose profile).
- `backend/` — stateless Go Fiber proxy in a Lambda container image. It forwards
  inference only; planning, agents, and MCP calls stay in the browser.

The proxy has no database and no session. Local compose applies the same Lambda
caps (256 MB, 0.25 vCPU, read-only root) so OOM and write-to-disk bugs surface
before deployment.

## Images

| File | Purpose |
| --- | --- |
| `Dockerfile.backend` | Local/dev proxy from `cmd/server`. |
| `Dockerfile.lambda` | AWS Lambda container from `cmd/lambda`. |
| `Dockerfile.frontend` | Static build stage + nginx runtime. |
| `template.yaml` | SAM template: Lambda image, Function URL, `RESPONSE_STREAM`. |
| `docker-compose.yml` | Local proxy + built frontend with Lambda-equivalent caps. |

The backend images copy only their entrypoint and `backend/internal/proxy`; the
Wasm engine is not present in either image. `scripts/check_image.sh` enforces
that boundary and `scripts/verify.sh` keeps both Dockerfiles honest.

## Runtime details

- The backend image is distroless, so it has no shell or curl. The healthcheck
  invokes the binary directly: `/server -healthcheck`.
- `cmd/lambda` has no adapter extension. It replays each Function URL event onto
  the Fiber app over a loopback socket, so `/api/chat` keeps streaming SSE
  frames instead of buffering the completion. The Function URL source IP becomes
  the rate-limit key across that hop.
- Function-level CORS is intentionally disabled. The Fiber origin guard is the
  only CORS authority.
- The frontend image builds with `node:24-alpine` and serves from nginx with
  `application/wasm` and a `200.html` fallback. In the full compose profile the
  browser calls same-origin `/api/chat` and nginx forwards it to the proxy.
- `VITE_API_BASE` is a build argument for the proxy origin when the frontend is
  served elsewhere. `VITE_*` values are public client-side config (they ship in
  the bundle), so store them as Vercel Config, never as Secrets. `UPSTREAM_KEY`
  never goes in a `VITE_*` variable.

## Edge limits

The in-container rate limiter is per warm Lambda container and resets on cold
start. `cmd/lambda` overwrites `X-Forwarded-For` with the Function URL
`sourceIp`, and the proxy trusts that header only over loopback, so a browser
cannot spoof its key. That is a best-effort backstop, not a global quota: put a
CloudFront/WAF rate-based rule and a Lambda concurrency cap in front when the
deployment needs a hard per-IP or global limit.

- **Spend cap:** reserved concurrency bounds Lambda execution, not upstream token
  spend. Set a monthly or daily credit limit on the upstream provider key, and
  keep the default free-tier model allow-list small while the demo URL is public.

## Production pre-flight

The frontend origin has one source of truth: `network.origin` in
`web/static/agent-manifest.json`. `./scripts/verify.sh` fails when
`deploy/template.yaml` allows a different origin, so a domain change is always
two edits plus a green run.

```bash
# 1. Proxy: 256 MB, 3 reserved concurrency, no database, no session.
sam build --template deploy/template.yaml
sam deploy --guided --region ap-southeast-3   # AllowedOrigins=..., UpstreamKey=...
# A `docker push` of a hand-built :latest is NOT picked up: SAM deploys the
# image it built under its own `proxyfunction-<hash>-latest` tag, and two
# deploys that hash the same reuse the old digest ("No changes to deploy").
# Force a fresh tag, and build for the Lambda platform without provenance, or
# UpdateFunctionCode rejects the manifest:
#   docker buildx build --platform linux/amd64 --provenance=false --sbom=false \
#     -f deploy/Dockerfile.lambda -t <ecr>/dalangs-proxy:<sha> --push .
#   aws lambda update-function-code --function-name <fn> --image-uri <ecr>:<sha>

# 2. Frontend: Vercel Root Directory = web/, build variable
#    VITE_API_BASE=https://<function-url>   (public Config, never a Secret)
#    (the same origin must be in AllowedOrigins)

# 3. Static contracts are readable cross-origin: web/vercel.json sends
#    Access-Control-Allow-Origin: * for /agent-manifest.json, /dalangs_network.json,
#    /links.json, /telemetry.json, /presets/:file, /peers/:path* and /schemas/:file.
#    deploy/nginx.conf carries the same rules for the container stack.
#    go test ./internal/contracts fails when a published document has no such rule
#    in either config.

# 4. Caps and statelessness: the function is MemorySize 256 with a read-only,
#    no-database design; docker compose applies the same limits locally, so
#    `docker stats` and scripts/container_smoke.sh are the local proof.
```

Prove the deployed pair, not only the local one:

```bash
curl -sI -H 'Origin: <frontend origin>' https://<function-url>/healthz
curl -s -o /dev/null -w '%{http_code}\n' -X OPTIONS \
  -H 'Origin: <frontend origin>' -H 'Access-Control-Request-Method: POST' \
  https://<function-url>/api/chat                       # expect 204
curl -s -o /dev/null -w '%{http_code}\n' -X OPTIONS \
  -H 'Origin: https://example.invalid' https://<function-url>/api/chat   # expect 403
curl -sI https://<frontend origin>/agent-manifest.json | grep -i access-control-allow-origin
```
