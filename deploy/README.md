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
| `template.yaml` | SAM template: Lambda image, AWS_IAM Function URL, CloudFront + OAC, optional WAF/ alarms/ reserved concurrency. |
| `waf.yaml` | Plain CloudFormation in `us-east-1`: CloudFront-scope WAFv2 WebACL + optional monthly budget. |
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
- The Function URL uses `AuthType: AWS_IAM` and is reachable only through
  CloudFront Origin Access Control (OAC, SigV4). A direct browser request to the
  raw Function URL returns 403. The distribution forwards only an explicit
  header allowlist: CORS headers, `Content-Type`, `Accept`, MCP protocol/session
  headers, `X-Request-Id`, and `X-Dalangs-Peer`. It does not forward viewer
  `Host`, `Authorization`, or `Cookie` (CloudFront sets Host to the origin
  domain and owns the OAC SigV4 Authorization).
- OAC POSTs require the browser to send `x-amz-content-sha256` (lowercase
  SHA-256 hex of the body). The proxy's strict header guard accepts it and CORS
  allows it on preflight. It is not listed in the origin request policy:
  CloudFront rejects `X-Amz-*` headers there, and OAC forwards the viewer's
  hash automatically in the signed origin request.
- Function-level CORS is intentionally disabled. The Fiber origin guard is the
  only CORS authority.
- The frontend image builds with `node:24-alpine` and serves from nginx with
  `application/wasm` and a `200.html` fallback. In the full compose profile the
  browser calls same-origin `/api/chat` and nginx forwards it to the proxy.
- `VITE_API_BASE` is a build argument for the proxy origin when the frontend is
  served elsewhere. `VITE_*` values are public client-side config (they ship in
  the bundle), so store them as Vercel Config, never as Secrets. `UPSTREAM_KEY`
  never goes in a `VITE_*` variable.

## Edge limits and safeguards

- **CloudFront + OAC:** the distribution is HTTPS-only, caches nothing
  (`CachingDisabled`), does not compress SSE, and has a 60 s origin read
  timeout. `ProxyUrl` is now the CloudFront URL; `FunctionUrl` is kept for
  diagnostics and must return 403 directly.
- **WAFv2 (`deploy/waf.yaml`, `us-east-1`):** rate-based rule per viewer IP
  (default 100 requests / 5 min), `AWSManagedRulesCommonRuleSet` with
  `SizeRestrictions_BODY` excluded (the proxy accepts 1 MiB JSON; the 8 KB CRS
  body rule would break chat/MCP), and `AWSManagedRulesAmazonIpReputationList`.
  No SQLi rule group: SQL text is legitimate payload data. Cost is roughly $5/mo
  for the WebACL plus managed-rule/request charges. Pass the stack's `WebAclArn`
  output to the proxy stack's `WebAclArn` parameter; association is via the
  distribution's `WebACLId`, not `AWS::WAFv2::WebACLAssociation`.
- **In-container limiter:** still per warm Lambda container and resets on cold
  start; WAF is the global per-IP edge limit. `cmd/lambda` overwrites
  `X-Forwarded-For` with the Function URL source IP, and the proxy trusts that
  header only over loopback, so a browser cannot spoof its key.
- **Reserved concurrency:** `ReservedConcurrency` defaults to 0 (omitted)
  because the account's default quota is 10 unreserved executions. Request a
  quota increase for `L-B99A9384` before setting it above 0.
- **Alarms:** set `AlertEmail` on the proxy stack to create an SNS topic and
  CloudWatch alarms for Lambda `Throttles` and `Errors` (5 in 5 minutes). Empty
  creates no resources.
- **Monthly budget:** set `AlertEmail` (and optionally `MonthlyBudgetUsd`,
  default 10) on the `us-east-1` WAF stack to create an `AWS::Budgets::Budget`
  with 80% and 100% email alerts. It lives there because AWS Budgets is only
  available in a few regions (not `ap-southeast-3`).
- **Spend cap:** reserved concurrency bounds Lambda execution, not upstream
  token spend. Also set a monthly or daily credit limit on the upstream provider
  key, and keep the default free-tier model allow-list small while the demo URL
  is public.

## Deployment order

Follow this order to avoid downtime or breaking inference. Never print or commit
`UPSTREAM_KEY`; carry the existing value forward on every stack update (it is
`NoEcho` and the template default `""` would clear it and make `/api/chat`
answer 503).

**Prerequisite for new AWS accounts:** AWS blocks the first CloudFront
distribution with `Your account must be verified before you can add new
CloudFront resources`. Contact AWS Support (Support Center case, include the
account ID and that error message) to complete CloudFront verification before
Phase 1. Other stack resources deploy without it.

### Phase 0 — WAF in `us-east-1`

```bash
aws cloudformation deploy \
  --region us-east-1 \
  --stack-name dalangs-queryplan-waf \
  --template-file deploy/waf.yaml \
  --parameter-overrides RateLimit=100
# Optional budget: add AlertEmail=ops@example.com MonthlyBudgetUsd=10

WEB_ACL_ARN=$(aws cloudformation describe-stacks --region us-east-1 \
  --stack-name dalangs-queryplan-waf \
  --query 'Stacks[0].Outputs[?OutputKey==`WebAclArn`].OutputValue' --output text)
```

### Phase 1 — proxy stack in `ap-southeast-3`

Build and push a fresh image tag as before (`docker buildx build
--platform linux/amd64 --provenance=false --sbom=false -f
deploy/Dockerfile.lambda ...`; a `:latest` push alone is not picked up). Then
update the existing stack, preserving all existing parameters and adding
`WebAclArn`:

```bash
# Export the existing key into the environment without echoing it:
# export UPSTREAM_KEY="$(...)"   # see deploy/samconfig.toml

sam deploy --config-file deploy/samconfig.toml \
  --image-repositories ProxyFunction=<ecr-repo> \
  --parameter-overrides "ImageUri=<ecr-repo>:<sha> \
    AllowedOrigins=https://dalangs-query-plan.vercel.app \
    UpstreamUrl=https://openrouter.ai/api/v1/chat/completions \
    UpstreamModel=openrouter/free \
    AllowedModels= FreeOnly=true RateLimitRpm=30 MaxTokensCap=1024 \
    UpstreamKey=$UPSTREAM_KEY \
    WebAclArn=$WEB_ACL_ARN"
# Optional: AlertEmail=ops@example.com ReservedConcurrency=3
```

This switches the Function URL to `AWS_IAM` and creates the CloudFront
distribution. Expect a brief inference outage for the old frontend (still
pointing at the raw Function URL, now 403) until Phase 2 finishes; CloudFront
takes a few minutes to deploy.

### Phase 2 — point the frontend at CloudFront

```bash
PROXY_URL=$(aws cloudformation describe-stacks --region ap-southeast-3 \
  --stack-name dalangs-queryplan-proxy \
  --query 'Stacks[0].Outputs[?OutputKey==`ProxyUrl`].OutputValue' --output text)
# Set VITE_API_BASE=$PROXY_URL in web/.env.production (public config, never a secret)
```

Redeploy the frontend (push to `main` / Vercel). The frontend origin must remain
in `AllowedOrigins`.

### Phase 3 — verify the edge

```bash
curl -sI "https://<distribution-domain>/healthz" -H 'Origin: https://dalangs-query-plan.vercel.app'
curl -s -o /dev/null -w '%{http_code}\n' -X OPTIONS \
  -H 'Origin: https://dalangs-query-plan.vercel.app' \
  -H 'Access-Control-Request-Method: POST' \
  -H 'Access-Control-Request-Headers: content-type,x-amz-content-sha256' \
  "https://<distribution-domain>/api/chat"                 # expect 204
curl -s -o /dev/null -w '%{http_code}\n' -X OPTIONS \
  -H 'Origin: https://example.invalid' \
  "https://<distribution-domain>/api/chat"                 # expect 403
curl -s -o /dev/null -w '%{http_code}\n' "https://<function-url>/healthz"  # expect 403

BODY='{"messages":[{"role":"user","content":"hi"}],"max_tokens":16}'
HASH=$(printf '%s' "$BODY" | sha256sum | cut -d' ' -f1)
curl -sS -N -X POST "https://<distribution-domain>/api/chat" \
  -H 'Origin: https://dalangs-query-plan.vercel.app' \
  -H 'Content-Type: application/json' \
  -H "x-amz-content-sha256: $HASH" \
  --data-raw "$BODY"
```

## Production pre-flight

The frontend origin has one source of truth: `network.origin` in
`web/static/agent-manifest.json`. `./scripts/verify.sh` fails when
`deploy/template.yaml` allows a different origin, so a domain change is always
two edits plus a green run.

Static contracts are readable cross-origin: `web/vercel.json` sends
`Access-Control-Allow-Origin: *` for `/agent-manifest.json`,
`/dalangs_network.json`, `/links.json`, `/telemetry.json`, `/presets/:file`,
`/peers/:path*` and `/schemas/:file`. `deploy/nginx.conf` carries the same rules
for the container stack. `go test ./internal/contracts` fails when a published
document has no such rule in either config.

Caps and statelessness: the function is `MemorySize: 256` with a read-only,
no-database design; docker compose applies the same limits locally, so
`docker stats` and `scripts/container_smoke.sh` are the local proof.
