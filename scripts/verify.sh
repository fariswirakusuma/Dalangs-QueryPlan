#!/usr/bin/env bash
# Verification gate for the OpenCode development agents.
# Every check is skipped until its inputs exist, so the loop is usable from day one.
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1

fail=0
step() { printf '\n== %s\n' "$1"; }
skip() { printf 'skip: %s\n' "$1"; }
fail_one() { printf 'FAIL: %s\n' "$1"; fail=1; }

step "go vet / test"
if [ -f go.mod ]; then
  go vet ./... || fail_one "go vet"
  go test ./... || fail_one "go test"
else
  skip "no go.mod yet"
fi

step "wasm build (GOOS=js GOARCH=wasm)"
if [ -f go.mod ] && [ -d cmd/wasm ]; then
  out="$(mktemp -d)/dalangs_cost.wasm"
  CGO_ENABLED=0 GOOS=js GOARCH=wasm go build -o "$out" ./cmd/wasm || fail_one "wasm build"
else
  skip "no cmd/wasm yet"
fi

step "public manifests"
for f in agent-manifest.json dalangs_network.json; do
  if [ -f "$f" ]; then
    # shortcut: syntax check only until contracts/*.schema.json exist, then validate against them
    python3 -m json.tool "$f" >/dev/null || fail_one "invalid JSON: $f"
  else
    skip "$f"
  fi
done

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
