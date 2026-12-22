#!/usr/bin/env bash
# Performance, concurrency and rate-limit gate.
#
# Runs the proxy in the same 256 MB / 0.25 vCPU capped container as Lambda
# against the mock SSE upstream. Any k6 threshold failure exits non-zero, so the
# CI merge-gate blocks the PR.
set -euo pipefail
cd "$(dirname "$0")/.." || exit 1

IMAGE="${IMAGE:-dalangs-proxy:k6}"
MOCK_PORT="${SMOKE_MOCK_PORT:-18098}"
PORT="${SMOKE_PORT:-18090}"
RATE_PORT="${SMOKE_RATE_PORT:-18091}"
NAME="dalangs-k6-$$"
RATE_NAME="dalangs-k6-rate-$$"
MOCK_LOG="$(mktemp)"
MOCK_PID=""

cleanup() {
	docker rm -f "$NAME" "$RATE_NAME" >/dev/null 2>&1 || true
	[ -n "$MOCK_PID" ] && kill "$MOCK_PID" >/dev/null 2>&1 || true
	rm -f "$MOCK_LOG"
}
trap cleanup EXIT

command -v docker >/dev/null || { echo "k6_smoke: docker required" >&2; exit 1; }
command -v node >/dev/null || { echo "k6_smoke: node required" >&2; exit 1; }
command -v k6 >/dev/null || { echo "k6_smoke: k6 required" >&2; exit 1; }

if ! docker image inspect "$IMAGE" >/dev/null 2>&1; then
	docker build -q -f deploy/Dockerfile.backend -t "$IMAGE" . >/dev/null
fi

MOCK_PORT="$MOCK_PORT" node scripts/mock_sse.cjs >"$MOCK_LOG" 2>&1 &
MOCK_PID=$!
for _ in $(seq 1 40); do
	curl -fsS "http://127.0.0.1:$MOCK_PORT/__ready" >/dev/null 2>&1 && break
	sleep 0.25
done
curl -fsS "http://127.0.0.1:$MOCK_PORT/__ready" >/dev/null 2>&1 ||
	{ echo "k6_smoke: mock upstream did not start" >&2; cat "$MOCK_LOG" >&2; exit 1; }

run_proxy() {
	local name="$1" port="$2" rpm="$3"
	docker run -d --name "$name" \
		-p "127.0.0.1:$port:8080" \
		--read-only \
		--memory=256m --memory-swap=256m --cpus=0.25 \
		--add-host=host.docker.internal:host-gateway \
		-e ALLOWED_ORIGINS=http://localhost:3030 \
		-e UPSTREAM_KEY=stub-key \
		-e UPSTREAM_URL="http://host.docker.internal:$MOCK_PORT/v1/chat/completions" \
		-e RATE_LIMIT_RPM="$rpm" \
		"$IMAGE" >/dev/null
}

run_proxy "$NAME" "$PORT" 0
for _ in $(seq 1 60); do
	curl -fsS "http://127.0.0.1:$PORT/healthz" >/dev/null 2>&1 && break
	sleep 0.25
done
curl -fsS "http://127.0.0.1:$PORT/healthz" >/dev/null 2>&1 ||
	{ echo "k6_smoke: performance proxy did not start" >&2; docker logs "$NAME" >&2; exit 1; }

# Separate fresh proxy for the quota check: no HTTP health probe touches this
# one, so the first two /api/chat requests are deterministic.
run_proxy "$RATE_NAME" "$RATE_PORT" 2
ready=0
for _ in $(seq 1 60); do
	if (exec 3<>"/dev/tcp/127.0.0.1/$RATE_PORT") >/dev/null 2>&1; then
		ready=1
		break
	fi
	sleep 0.25
done
[ "$ready" = "1" ] || { echo "k6_smoke: rate-limit proxy did not start" >&2; exit 1; }
sleep 1

BASE_URL="http://127.0.0.1:$PORT" k6 run scripts/k6/proxy.js
BASE_URL="http://127.0.0.1:$RATE_PORT" k6 run scripts/k6/rate-limit.js

echo "k6_smoke: ok"
