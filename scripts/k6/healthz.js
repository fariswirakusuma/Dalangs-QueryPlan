import http from 'k6/http';
import { check } from 'k6';

export const options = {
	vus: 20,
	duration: '20s',
	thresholds: {
		http_req_failed: ['rate==0'],
		http_req_duration: ['p(95)<100']
	}
};

export default function () {
	const res = http.get('http://localhost:8080/healthz');
	check(res, { 'status is 200': (r) => r.status === 200 });
}

export function handleSummary(data) {
	const dur = data.metrics.http_req_duration?.values || {};
	const reqs = data.metrics.http_reqs?.values || {};
	const fail = data.metrics.http_req_failed?.values || {};

	const md = [
		'### k6 Smoke Test (`/healthz`)',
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
