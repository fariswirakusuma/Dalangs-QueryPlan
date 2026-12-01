#!/usr/bin/env bash
# Proves the inference path is cancellable without a provider key.
#
# Starts scripts/mock_sse.cjs in slow mode (one frame, then a hang), points the
# proxy at it, and runs e2e/abort.spec.ts. The visitor clicks Stop mid-stream and
# the run must report "cancelled", not "failed", and must not retry.
#
#   ./scripts/e2e-abort.sh
set -euo pipefail
cd "$(dirname "$0")/.." || exit 1

command -v docker >/dev/null || { echo "e2e-abort: docker required" >&2; exit 1; }
command -v node >/dev/null || { echo "e2e-abort: node required" >&2; exit 1; }

compose=(docker compose -f deploy/docker-compose.yml --profile full)
mock_port="${SMOKE_MOCK_PORT:-18098}"
mock_log="$(mktemp)"
mock_pid=""

cleanup() {
	"${compose[@]}" down >/dev/null 2>&1 || true
	[ -n "$mock_pid" ] && kill "$mock_pid" >/dev/null 2>&1 || true
	rm -f "$mock_log"
}
trap cleanup EXIT

MOCK_MODE=slow MOCK_PORT="$mock_port" node scripts/mock_sse.cjs >"$mock_log" 2>&1 &
mock_pid=$!
for _ in $(seq 1 40); do
	curl -fsS "http://127.0.0.1:$mock_port/__ready" >/dev/null 2>&1 && break
	sleep 0.25
done
curl -fsS "http://127.0.0.1:$mock_port/__ready" >/dev/null 2>&1 ||
	{ echo "e2e-abort: stub never started" >&2; cat "$mock_log" >&2; exit 1; }

UPSTREAM_KEY=stub-key \
	UPSTREAM_URL="http://host.docker.internal:$mock_port/v1/chat/completions" \
	"${compose[@]}" up --build -d --wait

cd web
DALANGS_E2E_BASE="http://localhost:${WEB_PORT:-3030}" DALANGS_E2E_ABORT=1 \
	npx playwright test e2e/abort.spec.ts "$@"
# trap runs on exit
