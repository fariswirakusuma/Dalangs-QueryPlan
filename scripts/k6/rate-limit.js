import http from 'k6/http';
import { check } from 'k6';

const BASE_URL = __ENV.BASE_URL || 'http://127.0.0.1:18091';
const ORIGIN = __ENV.ORIGIN || 'http://localhost:3030';
const BODY = JSON.stringify({ messages: [{ role: 'user', content: 'rate limit probe' }] });
const PARAMS = {
	headers: { 'Content-Type': 'application/json', Origin: ORIGIN }
};

export const options = {
	vus: 1,
	iterations: 1,
	thresholds: {
		checks: ['rate==1']
	}
};

export default function () {
	// The test proxy starts with RATE_LIMIT_RPM=2. No health request precedes
	// this script, so the first two requests must pass and the third must 429.
	const first = http.post(`${BASE_URL}/api/chat`, BODY, PARAMS);
	const second = http.post(`${BASE_URL}/api/chat`, BODY, PARAMS);
	const third = http.post(`${BASE_URL}/api/chat`, BODY, PARAMS);
	check(first, { 'first request allowed': (r) => r.status === 200 });
	check(second, { 'second request allowed': (r) => r.status === 200 });
	check(third, { 'third request rate limited': (r) => r.status === 429 });
}
