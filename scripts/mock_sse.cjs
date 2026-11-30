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
 */
"use strict";

const http = require("node:http");

const port = Number(process.env.MOCK_PORT || 18098);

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

	// The request body is irrelevant to this test: drain it so the connection
	// is not reset while the proxy is still writing.
	req.resume();
	req.on("end", () => {
		res.writeHead(200, {
			"Content-Type": "text/event-stream",
			"Cache-Control": "no-store"
		});
		for (const frame of [
			`data: ${JSON.stringify({ choices: [{ delta: { content: "hello" } }] })}`,
			`data: ${JSON.stringify({ choices: [{ delta: { content: " world" } }] })}`,
			"data: [DONE]"
		]) {
			res.write(`${frame}\n\n`);
		}
		res.end();
	});
});

server.listen(port, "0.0.0.0", () => {
	process.stdout.write(`mock-sse listening on ${port}\n`);
});

for (const signal of ["SIGINT", "SIGTERM"]) {
	process.on(signal, () => server.close(() => process.exit(0)));
}
