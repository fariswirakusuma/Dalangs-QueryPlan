// Second-origin peer site for local proof and E2E.
//
//   node scripts/peer_site.cjs            # http://localhost:3031
//   PEER_PORT=3034 node scripts/peer_site.cjs
//
// Serves the published peer bundle with CORS so the caller origin (3030) can
// fetch the manifest and network definition. The Profile 0.3 URL is
// http://localhost:3031/dba_policy (final segment is the network name). Deploy
// the same directory as a second static project in production; its vercel.json
// sets the same headers and outputDirectory: ".
const http = require('node:http');
const fs = require('node:fs');
const path = require('node:path');

const root = path.join(__dirname, '..', 'web', 'static', 'peers', 'dba-policy');
const port = Number(process.env.PEER_PORT || 3031);
const types = { '.json': 'application/json' };

const server = http.createServer((req, res) => {
	res.setHeader('Access-Control-Allow-Origin', '*');
	res.setHeader('Access-Control-Allow-Methods', 'GET, OPTIONS');
	res.setHeader('Access-Control-Allow-Headers', 'Content-Type');
	res.setHeader('Cache-Control', 'no-store');
	if (req.method === 'OPTIONS') {
		res.writeHead(204);
		res.end();
		return;
	}
	const url = new URL(req.url, `http://localhost:${port}`);
	let file = path.join(root, decodeURIComponent(url.pathname));
	if (url.pathname === '/') file = path.join(root, 'agent-manifest.json');
	if (!file.startsWith(root)) {
		res.writeHead(403);
		res.end('forbidden');
		return;
	}
	fs.readFile(file, (error, data) => {
		if (error) {
			res.writeHead(404);
			res.end('not found');
			return;
		}
		res.writeHead(200, { 'Content-Type': types[path.extname(file)] || 'application/octet-stream' });
		res.end(data);
	});
});

server.listen(port, '127.0.0.1', () => {
	console.log(`peer site: http://localhost:${port}/agent-manifest.json`);
});
