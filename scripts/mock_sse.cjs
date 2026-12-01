#!/usr/bin/env node
/*
 * Minimal OpenAI-compatible SSE provider for the container smoke test.
 *
 * The proxy must be exercised against a real socket, so the smoke script starts
 * this, points UPSTREAM_URL at it, and drives the container from outside.
 * Node is used rather than Python (this repo has none) or Go (not installed on
 * the containers runner).
 *
 *   MOCK_PORT=18098 node scripts/mock_sse.cjs
 *   MOCK_MODE=orchestrator MOCK_PORT=18098 node scripts/mock_sse.cjs
 *
 * MOCK_MODE=orchestrator answers like the front agent: turn one asks for the
 * run_cost_model tool, turn two (the request already carries a tool result)
 * returns the JSON object the orchestrator's output schema requires. That makes
 * the inference path provable end to end without a provider key.
 */
"use strict";

const http = require("node:http");

const port = Number(process.env.MOCK_PORT || 18098);
const orchestrate = process.env.MOCK_MODE === "orchestrator";

const TOOL_CALL = {
	choices: [
		{
			delta: {
				tool_calls: [
					{
						index: 0,
						id: "call_stub_1",
						function: {
							name: "run_cost_model",
							arguments: JSON.stringify({
								id: "stub-1",
								method: "computePlan",
								params: {
									sql: "SELECT * FROM orders WHERE total_cents = 4999",
									catalog: {
										tables: [
											{
												name: "orders",
												rows: 5000000,
												pageSize: 8192,
												columns: [
													{ name: "id", distinct: 5000000 },
													{ name: "total_cents", distinct: 900000 }
												],
												indexes: [{ name: "pk_orders", columns: ["id"] }]
											}
										]
									}
								}
							})
						}
					}
				]
			}
		}
	]
};

const FINAL_ANSWER = {
	choices: [
		{
			delta: {
				content: JSON.stringify({
					plan_summary: "stub router: index scan projected on orders",
					recommendations: ["stub router: the tool result is the only source of cost numbers"],
					export_sql: "-- stub router\n",
					executive_diagnosis: "stub router: the query filtered orders without a supporting index; the Wasm-scored index path reduces cost.",
					tradeoffs: ["stub router: added indexes increase write amplification on INSERT/UPDATE."],
					verification_steps: ["stub router: run EXPLAIN (ANALYZE, BUFFERS) before and after applying the index."]
				})
			}
		}
	]
};

const server = http.createServer((req, res) => {
	if (req.method === "GET" && req.url === "/__ready") {
		res.writeHead(200, { "Content-Type": "text/plain" });
		res.end("ok");
		return;
	}
	if (req.method !== "POST") {
		res.writeHead(405, { Allow: "POST" });
		res.end();
		return;
	}

	const chunks = [];
	req.on("data", (chunk) => chunks.push(chunk));
	req.on("end", () => {
		if (process.env.MOCK_MODE === "slow") {
			res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-store" });
			res.write(`data: ${JSON.stringify({ choices: [{ delta: { content: "streaming" } }] })}\n\n`);
			// Hang until the client aborts or a long timeout elapses.
			const timer = setTimeout(() => res.end(), 30000);
			req.on("close", () => clearTimeout(timer));
			return;
		}
		res.writeHead(200, {
			"Content-Type": "text/event-stream",
			"Cache-Control": "no-store"
		});

		let frames;
		if (!orchestrate) {
			frames = [
				{ choices: [{ delta: { content: "hello" } }] },
				{ choices: [{ delta: { content: " world" } }] }
			];
		} else {
			// A request that already carries a tool result is the second turn.
			let hasToolResult = false;
			try {
				const body = JSON.parse(Buffer.concat(chunks).toString("utf8"));
				hasToolResult = (body.messages ?? []).some((message) => message.role === "tool");
			} catch {
				hasToolResult = false;
			}
			frames = [hasToolResult ? FINAL_ANSWER : TOOL_CALL];
		}

		for (const frame of frames) {
			res.write(`data: ${JSON.stringify(frame)}\n\n`);
		}
		res.write("data: [DONE]\n\n");
		res.end();
	});
});

server.listen(port, "0.0.0.0", () => {
	process.stdout.write(`mock-sse listening on ${port}\n`);
});

for (const signal of ["SIGINT", "SIGTERM"]) {
	process.on(signal, () => server.close(() => process.exit(0)));
}
