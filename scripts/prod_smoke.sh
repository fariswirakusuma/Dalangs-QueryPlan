#!/usr/bin/env bash
# Live production smoke. Spends no model tokens: only /healthz, an invalid
# /api/chat request, and the public manifest are checked.
set -euo pipefail

BASE="${PROD_BASE:-https://dalangs-query-plan.vercel.app}"
ORIGIN="${PROD_ORIGIN:-$BASE}"
ATTEMPTS="${PROD_SMOKE_ATTEMPTS:-30}"
INTERVAL="${PROD_SMOKE_INTERVAL:-5}"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

fail_one() {
	echo "FAIL: $1" >&2
	exit 1
}

healthy=0
for _ in $(seq 1 "$ATTEMPTS"); do
	body="$(curl -fsS -m 10 "$BASE/healthz" 2>/dev/null || true)"
	if printf '%s' "$body" | grep -q '"upstream":"configured"'; then
		healthy=1
		break
	fi
	sleep "$INTERVAL"
done
[ "$healthy" = "1" ] || fail_one "$BASE/healthz did not report upstream configured"
echo "ok   GET $BASE/healthz -> upstream configured"

status="$(curl -sS -m 15 -o "$tmp/chat.json" -w '%{http_code}' -X POST "$BASE/api/chat" \
	-H "Origin: $ORIGIN" -H 'Content-Type: application/json' -d '{}')"
[ "$status" = "400" ] || fail_one "invalid POST /api/chat returned $status, want 400 (not 503 proxy_not_configured)"
grep -q 'invalid_body' "$tmp/chat.json" || fail_one "invalid POST /api/chat did not return invalid_body"
echo "ok   POST $BASE/api/chat invalid body -> 400 invalid_body"

curl -sS -m 15 -D "$tmp/headers" -o /dev/null "$BASE/agent-manifest.json"
grep -qi '^access-control-allow-origin: *\*' "$tmp/headers" ||
	fail_one "$BASE/agent-manifest.json is missing public Access-Control-Allow-Origin"
echo "ok   GET $BASE/agent-manifest.json -> CORS public"

curl -fsS -m 15 "$BASE/" >/dev/null || fail_one "$BASE/ root is not reachable"
echo "ok   GET $BASE/ -> 200"
echo "prod_smoke: ok"
