#!/usr/bin/env bash
# Runs the real proxy container and asserts the security contract over TCP.
#
# app.Test() never crosses a socket: it cannot exercise the preflight a browser
# actually sends, a reverse proxy's headers, or the container's memory ceiling.
# This script does, against the same image CI ships, under the Lambda-equivalent
# caps (--read-only, --memory=256m, 0.25 vCPU).
#
#   IMAGE=dalangs-proxy:verify ./scripts/container_smoke.sh
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1

IMAGE="${IMAGE:-dalangs-proxy:verify}"
PORT="${SMOKE_PORT:-18099}"
MOCK_PORT="${SMOKE_MOCK_PORT:-18098}"
ORIGIN="http://localhost:3030"
FOREIGN="https://evil.example"
# Overridable so the guard itself can be checked: point this at a permissive
# allowlist and the fail-closed assertions must fail.
ALLOW="${SMOKE_ALLOWED_ORIGINS:-$ORIGIN}"
NAME="dalangs-smoke-$$"

fail=0
fail_one() { printf 'FAIL: %s\n' "$1"; fail=1; }
ok() { printf 'ok   %s\n' "$1"; }

tmp="$(mktemp -d)"
cleanup() {
	docker rm -f "$NAME" >/dev/null 2>&1
	[ -n "${MOCK_PID:-}" ] && kill "$MOCK_PID" >/dev/null 2>&1
	rm -rf "$tmp"
}
trap cleanup EXIT

command -v docker >/dev/null || { echo "container_smoke: docker not installed" >&2; exit 1; }
command -v curl >/dev/null || { echo "container_smoke: curl not installed" >&2; exit 1; }

# --- mock upstream ---------------------------------------------------------
MOCK_PORT="$MOCK_PORT" node scripts/mock_sse.cjs >"$tmp/mock.log" 2>&1 &
MOCK_PID=$!
for _ in $(seq 1 40); do
	curl -fsS "http://127.0.0.1:$MOCK_PORT/__ready" >/dev/null 2>&1 && break
	sleep 0.25
done
curl -fsS "http://127.0.0.1:$MOCK_PORT/__ready" >/dev/null 2>&1 ||
	{ echo "container_smoke: mock upstream never started" >&2; cat "$tmp/mock.log" >&2; exit 1; }
ok "mock SSE upstream on 127.0.0.1:$MOCK_PORT"

# --- the container under test ---------------------------------------------
docker run -d --name "$NAME" \
	-p "127.0.0.1:$PORT:8080" \
	--read-only \
	--memory=256m --memory-swap=256m --cpus=0.25 \
	--add-host=host.docker.internal:host-gateway \
	-e ALLOWED_ORIGINS="$ALLOW" \
	-e UPSTREAM_KEY=smoke-server-key \
	-e UPSTREAM_URL="http://host.docker.internal:$MOCK_PORT/v1/chat/completions" \
	-e RATE_LIMIT_RPM=1000 \
	"$IMAGE" >/dev/null || { echo "container_smoke: cannot start $IMAGE" >&2; exit 1; }

base="http://127.0.0.1:$PORT"
ready=0
for _ in $(seq 1 60); do
	if curl -fsS "$base/healthz" >/dev/null 2>&1; then ready=1; break; fi
	sleep 0.25
done
if [ "$ready" -ne 1 ]; then
	echo "container_smoke: the proxy never answered /healthz" >&2
	docker logs "$NAME" >&2 2>&1
	exit 1
fi

# One request, capture status, headers and body separately.
request() {
	curl -sS -D "$tmp/headers" -o "$tmp/body" "$@" || return 1
}
status() { head -1 "$tmp/headers" | awk '{print $2}'; }
# The allow-origin header, with any duplicate lines joined so a duplicate shows.
acao() { tr -d '\r' <"$tmp/headers" | grep -i '^access-control-allow-origin:' | cut -d: -f2- | sed 's/^ *//' | paste -sd ',' -; }

# --- 1. health -------------------------------------------------------------
request "$base/healthz"
[ "$(status)" = "200" ] && ok "GET /healthz -> 200" || fail_one "GET /healthz returned $(status)"
grep -q '"status":"ok"' "$tmp/body" && ok "healthz body reports status ok" || fail_one "healthz body: $(cat "$tmp/body")"

# --- 2. preflight from the allowlisted origin ------------------------------
request -X OPTIONS "$base/api/chat" \
	-H "Origin: $ORIGIN" \
	-H "Access-Control-Request-Method: POST" \
	-H "Access-Control-Request-Headers: content-type"
preflight_status="$(status)"
case "$preflight_status" in
2??) ok "OPTIONS preflight from $ORIGIN -> $preflight_status" ;;
*) fail_one "OPTIONS preflight from an allowed origin returned $preflight_status" ;;
esac
[ "$(acao)" = "$ORIGIN" ] && ok "Access-Control-Allow-Origin is exactly $ORIGIN" ||
	fail_one "Access-Control-Allow-Origin is '$(acao)', want '$ORIGIN'"
[ "$(acao)" = "*" ] && fail_one "preflight answered with a wildcard origin" || true
tr -d '\r' <"$tmp/headers" | grep -qi '^access-control-allow-methods:.*POST' &&
	ok "preflight allows POST" || fail_one "preflight does not allow POST"

# --- 3. fail-closed on a foreign origin ------------------------------------
request -X OPTIONS "$base/api/chat" \
	-H "Origin: $FOREIGN" \
	-H "Access-Control-Request-Method: POST"
[ "$(status)" = "403" ] && ok "OPTIONS from $FOREIGN -> 403" || fail_one "foreign preflight returned $(status)"
[ -z "$(acao)" ] && ok "foreign preflight carries no Access-Control-Allow-Origin" ||
	fail_one "foreign preflight leaked Access-Control-Allow-Origin: $(acao)"

request -X POST "$base/api/chat" \
	-H "Origin: $FOREIGN" \
	-H "Content-Type: application/json" \
	--data '{"messages":[{"role":"user","content":"hi"}]}'
[ "$(status)" = "403" ] && ok "POST from $FOREIGN -> 403" || fail_one "foreign POST returned $(status)"
grep -q 'origin_not_allowed' "$tmp/body" && ok "foreign POST is refused by name" ||
	fail_one "foreign POST body: $(cat "$tmp/body")"
[ -z "$(acao)" ] && ok "foreign POST carries no Access-Control-Allow-Origin" ||
	fail_one "foreign POST leaked Access-Control-Allow-Origin: $(acao)"

# No Origin at all: CORS never constrains curl, so the guard must refuse the
# mutation itself. The health probe above (a GET) is the only Origin-free pass.
request -X POST "$base/api/chat" \
	-H "Content-Type: application/json" \
	--data '{"messages":[{"role":"user","content":"hi"}]}'
[ "$(status)" = "403" ] && ok "POST /api/chat without Origin -> 403" || fail_one "no-Origin POST returned $(status)"
grep -q 'origin_required' "$tmp/body" && ok "no-Origin POST is refused by name" ||
	fail_one "no-Origin POST body: $(cat "$tmp/body")"
[ -z "$(acao)" ] && ok "no-Origin POST carries no Access-Control-Allow-Origin" ||
	fail_one "no-Origin POST leaked Access-Control-Allow-Origin: $(acao)"
request "$base/healthz"
[ "$(status)" = "200" ] && ok "GET /healthz without Origin still answers 200" ||
	fail_one "no-Origin healthz returned $(status)"

# --- 4. SSE piped from a real upstream ------------------------------------
request -N -X POST "$base/api/chat" \
	-H "Origin: $ORIGIN" \
	-H "Content-Type: application/json" \
	--data '{"messages":[{"role":"user","content":"hi"}]}'
[ "$(status)" = "200" ] && ok "POST /api/chat from $ORIGIN -> 200" || fail_one "streaming POST returned $(status)"
tr -d '\r' <"$tmp/headers" | grep -qi '^content-type: *text/event-stream' &&
	ok "response is text/event-stream" || fail_one "stream content type: $(tr -d '\r' <"$tmp/headers" | grep -i '^content-type:')"
grep -q '"hello"' "$tmp/body" && ok "delta frames were piped through" || fail_one "no delta frame in the stream"
last_frame="$(tr -d '\r' <"$tmp/body" | grep '^data:' | tail -1)"
[ "$last_frame" = "data: [DONE]" ] && ok "stream terminates with data: [DONE]" ||
	fail_one "stream ends with '${last_frame}', want 'data: [DONE]'"
[ "$(acao)" = "$ORIGIN" ] && ok "stream carries the exact allow-origin" ||
	fail_one "stream Access-Control-Allow-Origin is '$(acao)'"

# --- 5. the caps it was actually run under --------------------------------
if docker inspect "$NAME" >/dev/null 2>&1; then
	read -r mem readonly <<EOF
$(docker inspect -f '{{.HostConfig.Memory}} {{.HostConfig.ReadonlyRootfs}}' "$NAME")
EOF
	[ "$mem" = "268435456" ] && ok "container memory cap is 256 MiB" || fail_one "memory cap is $mem, want 268435456"
	[ "$readonly" = "true" ] && ok "container root filesystem is read-only" || fail_one "root filesystem is writable"
fi

printf '\n'
if [ "$fail" -ne 0 ]; then
	echo "container smoke: FAILED"
	exit 1
fi
echo "container smoke: ok"
