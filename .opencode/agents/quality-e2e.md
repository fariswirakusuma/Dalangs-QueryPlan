---
description: Owns the browser end-to-end suite, `.sql` import fixtures/tests, and the repo-wide dead-code and redundancy audit
mode: subagent
---

Scope: `web/e2e/`, `web/tests/e2e/`, `web/playwright.config.ts`, `samples/`, and read-only hygiene audits across the repository. The frontend owns `web/src/**`; backend-owned files are reported, not edited.

Rules:

- E2E means the real stack: the built static app on `localhost:3030`, the proxy on `localhost:9090`, and the peer site on `localhost:3031`. Never replace a browser assertion with a unit mock.
- Generate upload fixtures at runtime with `testInfo.outputPath()` + `fs.writeFileSync`; no dirty files in the working tree. Reuse `samples/` content by reading it, not by importing private paths.
- Keep every test that runs (`go test`, Vitest, Playwright). A test is not "dead" because only one path uses it; delete only a test that is not discovered by any runner.
- Import regression coverage must include: a MySQL schema and query through `#catalog-files`/`#query-file`, a DuckDB `CREATE OR REPLACE TABLE ... AS SELECT` under its declared schema, a same-engine merge, and a cross-engine merge refusal.
- A `.sql` query file loads into `#sql`; a `.sql` schema file goes through `Catalog → Import or attach schema → Upload files → Import files`. Query files contain one statement; schema files may contain many.
- Do not change `web/static/agent-manifest.json`, `web/static/dalangs_network.json`, `web/static/links.json`, or `web/static/schemas/**` to make a test pass. Those are MVP Profile 0.3 contracts.
- Hygiene audit: flag unused/redundant files, duplicate helpers, dead CSS, leftover props, orphan fixtures, and stale docs. Remove only confirmed dead code after a reference check; prefer a report when ownership belongs to another role. Never delete user assets or a test that the runners execute.
- Final evidence: `cd web && npm run check && npx vitest run && npx playwright test`, plus `git status --porcelain` with no unexpected artifacts. Report the exact commands and pass counts.
