#!/usr/bin/env bash
# Proves the inference path end to end without a provider key.
#
# Starts scripts/mock_sse.cjs in orchestrator mode (a two-turn OpenAI-compatible
# stub), points the proxy's UPSTREAM_URL at it, and runs e2e/inference.spec.ts.
# This is the guard that would have caught the plan not being recorded in
# inference mode, and the proxy rejecting the "tool" role.
#
#   ./scripts/e2e-inference.sh
set -euo pipefail
cd "$(dirname "$0")/.." || exit 1
# Absolute compose path: cleanup runs from web/ after the cd below, so a
# relative -f would silently fail and leave the stack running.
ROOT_DIR="$(pwd)"

command -v docker >/dev/null || { echo "e2e-inference: docker required" >&2; exit 1; }
command -v node >/dev/null || { echo "e2e-inference: node required" >&2; exit 1; }

compose=(docker compose -f "$ROOT_DIR/deploy/docker-compose.yml" --profile full)
mock_port="${SMOKE_MOCK_PORT:-18098}"
mock_log="$(mktemp)"
mock_pid=""

cleanup() {
	"${compose[@]}" down >/dev/null 2>&1 || true
	[ -n "$mock_pid" ] && kill "$mock_pid" >/dev/null 2>&1 || true
	rm -f "$mock_log"
}
trap cleanup EXIT

MOCK_MODE=orchestrator MOCK_PORT="$mock_port" node scripts/mock_sse.cjs >"$mock_log" 2>&1 &
mock_pid=$!
for _ in $(seq 1 40); do
	curl -fsS "http://127.0.0.1:$mock_port/__ready" >/dev/null 2>&1 && break
	sleep 0.25
done
curl -fsS "http://127.0.0.1:$mock_port/__ready" >/dev/null 2>&1 ||
	{ echo "e2e-inference: stub never started" >&2; cat "$mock_log" >&2; exit 1; }

# host.docker.internal is not reliably injected on every Docker setup, so
# resolve the bridge gateway here and talk to the stub through it directly.
gateway="$(docker network inspect deploy_default --format '{{(index .IPAM.Config 0).Gateway}}' 2>/dev/null || true)"
if [ -z "$gateway" ]; then
	gateway="172.17.0.1"
fi
UPSTREAM_KEY=stub-key \
	UPSTREAM_URL="http://${gateway}:$mock_port/v1/chat/completions" \
	"${compose[@]}" up --build -d --wait

[ "$(curl -fsS "http://localhost:${PORT:-9090}/healthz")" = '{"status":"ok","upstream":"configured"}' ] ||
	{ echo "e2e-inference: the proxy is not configured with a key" >&2; exit 1; }

cd web
# No `exec`: replacing the shell would skip the EXIT trap and leak the stack.
DALANGS_E2E_BASE="http://localhost:${WEB_PORT:-3030}" DALANGS_E2E_INFERENCE=1 \
	npx playwright test e2e/inference.spec.ts "$@"
