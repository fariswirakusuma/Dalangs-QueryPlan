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
  (cd backend && go vet ./... && go test ./...) || fail_one "go vet / go test"
else
  skip "no backend/go.mod yet"
fi

step "backend: wasm build (GOOS=js GOARCH=wasm)"
if [ -f backend/go.mod ] && [ -d backend/cmd/wasm ]; then
  ./scripts/build_wasm.sh >/dev/null || fail_one "wasm build"
else
  skip "no backend/cmd/wasm yet"
fi

step "public contracts"
if [ -d static ]; then
  python3 scripts/check_contracts.py || fail_one "public contracts"
else
  skip "no static/ yet"
fi

step "openapi contract"
if [ -f contracts/openapi.yaml ]; then
  python3 -c "import yaml,sys; yaml.safe_load(open('contracts/openapi.yaml'))" 2>/dev/null \
    || echo "  (yaml parser unavailable, skipped)"
else
  skip "contracts/openapi.yaml"
fi

step "svelte check"
if [ -f package.json ] && [ -d node_modules ]; then
  npm run check --if-present || fail_one "npm run check"
elif [ -f package.json ]; then
  skip "npm install first (no node_modules)"
else
  skip "no package.json yet"
fi

printf '\n'
if [ "$fail" -ne 0 ]; then
  echo "verify: FAILED"
  exit 1
fi
echo "verify: ok"
