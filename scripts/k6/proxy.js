import http from 'k6/http';
import { check } from 'k6';

const BASE_URL = __ENV.BASE_URL || 'http://127.0.0.1:18090';
const ORIGIN = __ENV.ORIGIN || 'http://localhost:3030';
const CHAT_BODY = JSON.stringify({
	messages: [{ role: 'user', content: 'SELECT * FROM orders WHERE total_cents = 4999' }]
});

export const options = {
	scenarios: {
		healthz: {
			executor: 'constant-vus',
			vus: 20,
			duration: '20s',
			exec: 'healthz'
		},
		chat: {
			executor: 'constant-vus',
			vus: 3,
			duration: '20s',
			exec: 'chat'
		}
	},
	thresholds: {
		http_req_failed: ['rate==0'],
		checks: ['rate==1'],
		'http_req_duration{scenario:healthz}': ['p(95)<100'],
		'http_req_duration{scenario:chat}': ['p(95)<1000']
	}
};

export function healthz() {
	const res = http.get(`${BASE_URL}/healthz`, { tags: { name: 'healthz' } });
	check(res, {
		'healthz 200': (r) => r.status === 200,
		'healthz upstream configured': (r) => typeof r.body === 'string' && r.body.includes('"upstream":"configured"')
	});
}

export function chat() {
	const res = http.post(`${BASE_URL}/api/chat`, CHAT_BODY, {
		headers: { 'Content-Type': 'application/json', Origin: ORIGIN },
		tags: { name: 'chat' }
	});
	check(res, {
		'chat 200': (r) => r.status === 200,
		'chat stream reaches [DONE]': (r) => typeof r.body === 'string' && r.body.includes('data: [DONE]')
	});
}

export function handleSummary(data) {
	const dur = data.metrics.http_req_duration?.values || {};
	const reqs = data.metrics.http_reqs?.values || {};
	const fail = data.metrics.http_req_failed?.values || {};
	const md = [
		'### k6 Performance Gate (`/healthz` + `/api/chat` SSE)',
		'| Metric | Value |',
		'| --- | --- |',
		`| Requests/sec | ${(reqs.rate ?? 0).toFixed(2)} req/s |`,
		`| Total requests | ${reqs.count ?? 0} |`,
		`| Error rate | ${((fail.rate ?? 0) * 100).toFixed(2)}% |`,
		`| p50 latency | ${(dur.med ?? 0).toFixed(2)} ms |`,
		`| p95 latency | ${(dur['p(95)'] ?? 0).toFixed(2)} ms |`,
		`| p99 latency | ${(dur['p(99)'] ?? 0).toFixed(2)} ms |`
	].join('\n');
	return {
		'k6-summary.md': md,
		'k6-summary.json': JSON.stringify(data, null, 2)
	};
}
