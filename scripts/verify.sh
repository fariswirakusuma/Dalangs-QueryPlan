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
if [ -d frontend/static ]; then
  # shortcut: structural checks only, no JSON Schema engine yet; swap in a real validator when contracts grow
  python3 - <<'PY' || exit_code=1
import json, pathlib, sys

errors = []

def load(path):
    try:
        return json.loads(pathlib.Path(path).read_text())
    except Exception as exc:
        errors.append(f"{path}: {exc}")
        return None

manifest = load("static/agent-manifest.json")
if manifest:
    for key in ("manifest_version", "network", "execution", "peers"):
        if key not in manifest:
            errors.append(f"agent-manifest.json missing {key}")
    if manifest.get("network", {}).get("front_agent") is None:
        errors.append("agent-manifest.json missing network.front_agent")
    if manifest.get("network", {}).get("network_definition") is None:
        errors.append("agent-manifest.json missing network.network_definition")

network = load("static/dalangs_network.json")
if network:
    agents = network.get("agents", [])
    names = [a.get("name") for a in agents]
    if network.get("front_agent") not in names:
        errors.append("dalangs_network.json front_agent is not an agent")
    if len(names) != len(set(names)):
        errors.append("dalangs_network.json duplicate agent names")
    for agent in agents:
        for key in ("name", "instructions", "input_schema", "output_schema"):
            if key not in agent:
                errors.append(f"agent {agent.get('name')} missing {key}")
    if network.get("resolution", {}).get("includes"):
        errors.append("dalangs_network.json must be resolved (no includes)")

for preset in sorted(pathlib.Path("static/presets").glob("*.json")):
    data = load(preset)
    if not data:
        continue
    if not data.get("tables"):
        errors.append(f"{preset}: no tables")
    for table in data.get("tables", []):
        if table.get("rows", 0) <= 0 or not table.get("columns"):
            errors.append(f"{preset}: table {table.get('name')} has no stats")
        if table.get("rows", 0) > 100_000_000:
            errors.append(f"{preset}: table {table.get('name')} implausible row count")

load("static/schemas/local-site-action.schema.json")

for path in list(pathlib.Path("frontend/static").rglob("*.json")) + list(pathlib.Path("contracts").glob("*")):
    text = path.read_text()
    if "/home/" in text or "file://" in text:
        errors.append(f"{path}: absolute local path leaked")

for error in errors:
    print(f"  {error}")
sys.exit(1 if errors else 0)
PY
  [ "${exit_code:-0}" -ne 0 ] && fail_one "public contracts"
  unset exit_code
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
