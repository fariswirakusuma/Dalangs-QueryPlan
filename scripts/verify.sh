#!/usr/bin/env bash
# Verification gate for the OpenCode development agents.
# Every check is skipped until its inputs exist, so the loop is usable from day one.
# Backend checks run inside backend/; published contracts are checked from the repo root.
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1

fail=0
step() { printf '\n== %s\n' "$1"; }
skip() { printf 'skip: %s\n' "$1"; }
fail_one() { printf 'FAIL: %s\n' "$1"; fail=1; }

step "backend: go vet / test"
if [ -f backend/go.mod ]; then
  # -race is opt-in locally (needs cgo) and always on in CI, where it fits the budget.
  race=""
  [ "${VERIFY_RACE:-0}" = "1" ] && race="-race"
  (cd backend && go vet ./... && go test $race ./...) || fail_one "go vet / go test"
else
  skip "no backend/go.mod yet"
fi

step "artifact separation"
if [ -f backend/go.mod ]; then
  for entry in ./cmd/server ./cmd/lambda; do
    entry_deps="$(cd backend && go list -deps "$entry")" || entry_deps=""
    for pkg in internal/cost internal/catalog internal/rpc internal/sqlparse; do
      if printf '%s\n' "$entry_deps" | grep -q "$pkg"; then
        fail_one "$entry must not link $pkg"
      fi
    done
  done
  # The container build context is the other half of the boundary: the proxy
  # image must not see the wasm engine, so a stray import fails the image build
  # instead of silently linking the engine into Lambda.
  for dockerfile in deploy/Dockerfile.backend deploy/Dockerfile.lambda; do
    if [ ! -f "$dockerfile" ]; then
      fail_one "$dockerfile is missing"
      continue
    fi
    if grep -qE '^COPY backend/internal/? ' "$dockerfile"; then
      fail_one "$dockerfile copies the whole internal tree; only internal/proxy and internal/middleware may enter the proxy image"
    fi
    for pkg in proxy middleware; do
      if ! grep -qE "^COPY backend/internal/$pkg ./internal/$pkg$" "$dockerfile"; then
        fail_one "$dockerfile must copy internal/$pkg explicitly"
      fi
    done
  done
  # One entrypoint per image: the local/compose image runs cmd/server, the
  # Lambda image runs cmd/lambda. Copying the other one is how the Lambda
  # handler silently stops being the deployed code.
  grep -qE '^COPY backend/cmd/server ./cmd/server$' deploy/Dockerfile.backend ||
    fail_one "deploy/Dockerfile.backend must copy backend/cmd/server"
  grep -qE '^COPY backend/cmd/lambda ./cmd/lambda$' deploy/Dockerfile.lambda ||
    fail_one "deploy/Dockerfile.lambda must copy backend/cmd/lambda"
  grep -qE '^COPY backend/internal/lambdahost ./internal/lambdahost$' deploy/Dockerfile.lambda ||
    fail_one "deploy/Dockerfile.lambda must copy backend/internal/lambdahost"
  grep -qE '^RUN .*-tags lambda\.norpc' deploy/Dockerfile.lambda ||
    fail_one "deploy/Dockerfile.lambda must build with -tags lambda.norpc for response streaming"
  wasm_deps="$(cd backend && GOOS=js GOARCH=wasm go list -deps ./cmd/wasm)" || wasm_deps=""
  for pkg in gofiber/fiber net/http; do
    if printf '%s\n' "$wasm_deps" | grep -q "$pkg"; then
      fail_one "cmd/wasm must not link $pkg"
    fi
  done
else
  skip "no backend/go.mod yet"
fi

step "toolchain shim"
if [ -f web/static/wasm_exec.js ]; then
  if ! command -v tinygo >/dev/null 2>&1; then
    fail_one "tinygo not found; install TinyGo 0.45.0"
  else
    ref="$(tinygo env TINYGOROOT)/targets/wasm_exec.js"
    if [ ! -f "$ref" ]; then
      fail_one "TinyGo wasm_exec.js not found under TINYGOROOT"
    elif cmp -s web/static/wasm_exec.js "$ref"; then
      :
    else
      fail_one "web/static/wasm_exec.js does not match the TinyGo toolchain (run ./scripts/build_wasm.sh)"
    fi
  fi
else
  skip "no web/static/wasm_exec.js yet"
fi

step "backend: wasm build (TinyGo -target=wasm)"
if [ -f backend/go.mod ] && [ -d backend/cmd/wasm ]; then
  ./scripts/build_wasm.sh >/dev/null || fail_one "wasm build"
else
  skip "no backend/cmd/wasm yet"
fi

step "wasm artifact execution"
if [ -f web/static/dalangs_cost.wasm ] && command -v node >/dev/null; then
  node scripts/test_wasm.cjs || fail_one "wasm artifact execution"
else
  skip "no wasm artifact or node"
fi

step "container artifacts"
# Opt-in like VERIFY_RACE: needs a docker daemon and rebuilds both images, so it
# is off locally and always on in CI (its own job). Everything here is about the
# Dockerfile/YAML side that the Go tests cannot see.
if [ "${VERIFY_CONTAINERS:-0}" = "1" ] && command -v docker >/dev/null; then
  docker build -q -f deploy/Dockerfile.backend -t dalangs-proxy:verify . >/dev/null ||
    fail_one "docker build deploy/Dockerfile.backend"
  docker build -q -f deploy/Dockerfile.lambda -t dalangs-proxy:verify-lambda . >/dev/null ||
    fail_one "docker build deploy/Dockerfile.lambda"
  docker build -q -f deploy/Dockerfile.frontend -t dalangs-web:verify . >/dev/null ||
    fail_one "docker build deploy/Dockerfile.frontend"
  ./scripts/check_image.sh dalangs-proxy:verify || fail_one "proxy image boundary"
  ./scripts/check_image.sh dalangs-proxy:verify-lambda lambda || fail_one "lambda image boundary"
  # The mandatory runtime guard: health, exact-origin CORS, fail-closed on a
  # foreign origin, and SSE piped to [DONE] over a real socket under the caps.
  # app.Test() cannot prove any of that, so this must not be skipped.
  IMAGE=dalangs-proxy:verify ./scripts/container_smoke.sh ||
    fail_one "container runtime contract (health/CORS/SSE)"
  docker compose -f deploy/docker-compose.yml config --quiet || fail_one "docker compose config"
  if command -v sam >/dev/null; then
    AWS_DEFAULT_REGION=us-east-1 sam validate --lint --template deploy/template.yaml >/dev/null ||
      fail_one "sam validate deploy/template.yaml"
    AWS_DEFAULT_REGION=us-east-1 sam validate --lint --template deploy/waf.yaml >/dev/null ||
      fail_one "sam validate deploy/waf.yaml"
  else
    skip "sam CLI not installed; deploy templates unchecked"
  fi
else
  skip "set VERIFY_CONTAINERS=1 (needs a docker daemon)"
fi

step "browser e2e"
# Opt-in like the others: needs docker for the stack plus a Playwright Chromium.
if [ "${VERIFY_E2E:-0}" = "1" ] && [ -d web/node_modules ]; then
  ./scripts/e2e.sh || fail_one "browser e2e"
  ./scripts/e2e-inference.sh || fail_one "inference e2e"
else
  skip "set VERIFY_E2E=1 (needs docker + the Playwright browser)"
fi

step "deploy: Lambda defaults match the published origin"
# A Lambda that allows a different origin than the manifest publishes is the one
# failure mode no browser test can see: the app works locally and the production
# preflight is refused. Keep both values in one place and compare them here.
if [ -f deploy/template.yaml ] && [ -f web/static/agent-manifest.json ]; then
  origin="$(sed -n 's/.*"origin": "\(https:\/\/[^"]*\)".*/\1/p' web/static/agent-manifest.json | head -1)"
  if [ -z "$origin" ]; then
    fail_one "agent-manifest.json declares no network origin"
  elif ! grep -qF "Default: $origin" deploy/template.yaml; then
    fail_one "deploy/template.yaml AllowedOrigins default must be $origin (the origin agent-manifest.json publishes)"
  fi
  grep -qE '^[[:space:]]+MemorySize: 256$' deploy/template.yaml ||
    fail_one "deploy/template.yaml must cap the function at MemorySize: 256"
  grep -qE '^[[:space:]]+InvokeMode: RESPONSE_STREAM$' deploy/template.yaml ||
    fail_one "deploy/template.yaml Function URL must use InvokeMode: RESPONSE_STREAM or /api/chat stops streaming"
  grep -qE '^[[:space:]]+AuthType: AWS_IAM$' deploy/template.yaml ||
    fail_one "deploy/template.yaml Function URL must use AuthType: AWS_IAM behind CloudFront OAC"
  if grep -qE '^[[:space:]]+AuthType: NONE$' deploy/template.yaml; then
    fail_one "deploy/template.yaml must not leave the Function URL public (AuthType: NONE)"
  fi
  grep -qE '^[[:space:]]+OriginAccessControlOriginType: lambda$' deploy/template.yaml ||
    fail_one "deploy/template.yaml must declare a Lambda origin access control"
  grep -qE '^[[:space:]]+SigningBehavior: always$' deploy/template.yaml ||
    fail_one "deploy/template.yaml OAC must sign every origin request"
  grep -qE '^[[:space:]]+SigningProtocol: sigv4$' deploy/template.yaml ||
    fail_one "deploy/template.yaml OAC must sign with SigV4"
  if grep -qE '^[[:space:]]+- x-amz-content-sha256$' deploy/template.yaml; then
    fail_one "deploy/template.yaml must not whitelist x-amz-content-sha256: CloudFront rejects X-Amz-* headers in an OriginRequestPolicy (OAC forwards it automatically)"
  fi
  grep -qF '4135ea2d-6df8-44a3-9df3-4b5a84be39ad' deploy/template.yaml ||
    fail_one "deploy/template.yaml CloudFront behavior must use CachingDisabled for SSE"
  if [ -f deploy/waf.yaml ]; then
    grep -qE '^[[:space:]]+Scope: CLOUDFRONT$' deploy/waf.yaml ||
      fail_one "deploy/waf.yaml WebACL must use Scope: CLOUDFRONT (deployed in us-east-1)"
    grep -qF 'RateBasedStatement' deploy/waf.yaml ||
      fail_one "deploy/waf.yaml must include a rate-based rule"
    grep -qF 'AWSManagedRulesCommonRuleSet' deploy/waf.yaml ||
      fail_one "deploy/waf.yaml must include the AWS managed common rule set"
  else
    fail_one "deploy/waf.yaml is missing"
  fi
else
  skip "no deploy/template.yaml or agent-manifest.json"
fi

step "public contracts"
if [ -d web/static ] && [ -f backend/go.mod ]; then
  (cd backend && go test ./internal/contracts -count=1) || fail_one "public contracts"
else
  skip "no web/static/ or backend/go.mod yet"
fi

step "web: unit tests"
if [ -f web/package.json ] && [ -d web/node_modules ]; then
  (cd web && npm run test --silent) || fail_one "web unit tests"
else
  skip "npm install first (no web/node_modules)"
fi

step "svelte check"
if [ -f web/package.json ] && [ -d web/node_modules ]; then
  npm --prefix web run check --if-present || fail_one "npm run check"
elif [ -f web/package.json ]; then
  skip "npm install first (no web/node_modules)"
else
  skip "no web/package.json yet"
fi

step "web: static build"
if [ -f web/package.json ] && [ -d web/node_modules ]; then
  npm --prefix web run build --silent >/dev/null || fail_one "npm run build"
  if [ -f web/build/dalangs_cost.wasm ] && [ -f web/build/agent-manifest.json ]; then
    :
  else
    fail_one "web/build is missing the published contracts or the wasm artifact"
  fi
else
  skip "npm install first (no web/node_modules)"
fi

printf '\n'
if [ "$fail" -ne 0 ]; then
  echo "verify: FAILED"
  exit 1
fi
echo "verify: ok"
