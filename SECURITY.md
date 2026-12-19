# Security Policy

## Supported Versions

| Version | Supported |
| ------- | ------------------ |
| MVP Profile 0.3 (`main`) | :white_check_mark: |
| < 0.3 | :x: |

## Security Architecture & Boundaries

- **Deterministic Local Execution:** SQL parsing, AST normalization, and cost estimation run locally in the browser via Go WebAssembly (`dalangs_cost.wasm`) without transmitting user SQL schemas or queries unless agentic inference is explicitly invoked.
- **Credential & Proxy Isolation:** Upstream LLM API credentials (`UPSTREAM_KEY`) are stored exclusively in server-side AWS Lambda environment variables and are never bundled into the SvelteKit frontend.
- **Edge Isolation & Admission Control:** The production Lambda Function URL uses `AWS_IAM` auth and is reachable only through a CloudFront distribution with Origin Access Control (OAC); direct invocation of the Function URL returns `403`. POST bodies through CloudFront carry the viewer-computed SHA-256 in `x-amz-content-sha256`. A WAFv2 WebACL (`Scope: CLOUDFRONT`, deployed in `us-east-1`) applies a per-IP rate-based rule and AWS managed rules before any Lambda invocation.
- **Origin & Rate Enforcement:** Inside the proxy, `/api/chat` and `/api/mcp` enforce exact `Origin` allowlisting, per-IP rate limiting, and fail-closed peer manifest validation. The browser origin guard is not authentication: forged non-browser origins are stopped at the CloudFront/WAF edge, not by CORS.

## Reporting a Vulnerability

If you discover a security vulnerability, credential exposure, or CORS/origin bypass in **Dalangs-QueryPlan**, please report it privately via **GitHub Security Advisories** (`Security` tab -> `Advisories` -> `Report a vulnerability`) rather than opening a public issue.

Initial triage and acknowledgment will be provided within 48 hours.
