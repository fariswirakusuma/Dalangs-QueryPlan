# Security Policy

## Supported Versions

| Version | Supported |
| ------- | ------------------ |
| MVP Profile 0.3 (`main`) | :white_check_mark: |
| < 0.3 | :x: |

## Security Architecture & Boundaries

- **Deterministic Local Execution:** SQL parsing, AST normalization, and cost estimation run locally in the browser via Go WebAssembly (`dalangs_cost.wasm`) without transmitting user SQL schemas or queries unless agentic inference is explicitly invoked.
- **Credential & Proxy Isolation:** Upstream LLM API credentials (`UPSTREAM_KEY`) are stored exclusively in server-side AWS Lambda environment variables and are never bundled into the SvelteKit frontend.
- **Origin & Rate Enforcement:** The browser calls same-origin `/api/chat` and `/api/mcp` through a server-side Vercel Function that enforces exact `Origin` allowlisting, applies per-IP rate limiting, and injects `X-Proxy-Secret`. Origin is a browser filter, not authentication; a Vercel WAF/bot rule and the provider hard cap remain the cost backstop. The Lambda refuses to boot without `PROXY_SECRET` and rejects requests without that secret (`401`) before decoding the body; fail-closed peer manifest validation stays in the browser runtime. The Function URL and secret are never bundled into the frontend.

## Reporting a Vulnerability

If you discover a security vulnerability, credential exposure, or CORS/origin bypass in **Dalangs-QueryPlan**, please report it privately via **GitHub Security Advisories** (`Security` tab -> `Advisories` -> `Report a vulnerability`) rather than opening a public issue.

Initial triage and acknowledgment will be provided within 48 hours.
