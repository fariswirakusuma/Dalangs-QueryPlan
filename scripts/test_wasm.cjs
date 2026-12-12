#!/usr/bin/env node
/*
 * Executes the built wasm artifact outside the browser.
 *
 * The Go tests cover internal/rpc, but they never prove the shipped .wasm loads,
 * exports dalangsCall, and fails closed. This script does, using the same
 * wasm_exec.js that the browser will load.
 */
"use strict";

const fs = require("fs");
const path = require("path");

const root = path.resolve(__dirname, "..");
const wasmPath = process.argv[2] || path.join(root, "web", "static", "dalangs_cost.wasm");
const execPath = path.join(root, "web", "static", "wasm_exec.js");

let failures = 0;
function check(name, ok, detail) {
  console.log(`${ok ? "ok  " : "FAIL"} ${name}${detail ? ` — ${detail}` : ""}`);
  if (!ok) failures++;
}

function waitFor(globalName, timeoutMs = 10000) {
  return new Promise((resolve, reject) => {
    const started = Date.now();
    const tick = () => {
      if (typeof globalThis[globalName] === "function") return resolve();
      if (Date.now() - started > timeoutMs) return reject(new Error(`${globalName} never appeared`));
      setTimeout(tick, 20);
    };
    tick();
  });
}

/** Reads the single memory's declared limits from the module's memory section. */
function readMemoryLimits(bytes) {
  let at = 8; // magic + version
  const uleb = () => {
    let result = 0, shift = 0, byte;
    do { byte = bytes[at++]; result |= (byte & 0x7f) << shift; shift += 7; } while (byte & 0x80);
    return result >>> 0;
  };
  while (at < bytes.length) {
    const id = bytes[at++];
    const size = uleb();
    const end = at + size;
    if (id === 5) {
      const count = uleb();
      const limits = [];
      for (let n = 0; n < count; n++) {
        const flags = uleb();
        const min = uleb();
        limits.push({ flags, min, max: flags & 1 ? uleb() : null });
      }
      return limits.length === 1 ? limits[0] : { flags: -1, min: 0, max: null, count: limits.length };
    }
    at = end;
  }
  return { flags: -1, min: 0, max: null };
}

async function main() {
  require(execPath);

  // wasm32 cannot grow past a declared maximum, so this is the hard stop that
  // keeps a pathological catalog from growing until the tab dies.
  const limits = readMemoryLimits(fs.readFileSync(wasmPath));
  check("module declares a linear-memory maximum", limits.max === 1024,
    `${limits.max ?? "unbounded"} pages, min ${limits.min}`);

  const go = new Go();
  const { instance } = await WebAssembly.instantiate(fs.readFileSync(wasmPath), go.importObject);
  go.run(instance); // never resolves: main blocks on select{}
  await waitFor("dalangsCall");

  const call = (payload) => JSON.parse(globalThis.dalangsCall(JSON.stringify(payload)));

  const parsed = call({
    id: "csv",
    method: "parseCatalog",
    params: { format: "csv", table: "orders", content: "id,status\n1,new\n2,new\n3,done\n" },
  });
  check("parseCatalog returns a catalog", parsed.error === undefined && parsed.result?.tables?.[0]?.rows === 3,
    JSON.stringify(parsed).slice(0, 120));
  check("parseCatalog computes distinct counts", parsed.result?.tables?.[0]?.columns?.[1]?.distinct === 2);

  const meta = parsed.meta || {};
  check("artifact reports wasm_worker metrics", meta.wasm_exec_duration_ms >= 0 && meta.wasm_linear_memory_pages >= 1 && meta.wasm_heap_alloc_bytes > 0 && meta.wasm_gc_pause_ms >= 0,
    JSON.stringify(meta));

  const plan = call({
    id: "plan",
    method: "computePlan",
    params: {
      catalog: {
        tables: [{
          name: "orders", rows: 1000000, pageSize: 8192,
          columns: [{ name: "customer_id", distinct: 250000 }],
          indexes: [],
        }],
      },
      query: { table: "orders", filterColumn: "customer_id", selectivity: 0.001 },
    },
  });
  check("computePlan projects a what-if", plan.error === undefined && plan.result?.deltaPercent > 0,
    `delta=${plan.result?.deltaPercent}`);
  check("computePlan exports DDL", String(plan.result?.exportSql || "").includes("CREATE INDEX"),
    plan.result?.exportSql);

  // analyzeBatch: two databases, an index DDL, then a query that must see it.
  const batch = call({
    id: "batch",
    method: "analyzeBatch",
    params: {
      default_database: "shop",
      databases: [
        {
          name: "shop", dialect: "postgres",
          schemas: [{ name: "public", tables: [{
            name: "orders", rows: 1000000, pageSize: 8192,
            columns: [{ name: "id", distinct: 1000000 }, { name: "customer_id", distinct: 250000 }],
            indexes: [],
          }] }],
        },
        {
          name: "crm", dialect: "mysql",
          schemas: [{ name: "public", tables: [{
            name: "customers", rows: 500000, pageSize: 8192,
            columns: [{ name: "id", distinct: 500000 }, { name: "country", distinct: 40 }],
            indexes: [],
          }] }],
        },
      ],
      statements: [
        { sql: "CREATE INDEX idx_orders_customer ON shop.public.orders (customer_id)" },
        { sql: "SELECT o.id FROM shop.public.orders o JOIN crm.public.customers c ON c.id = o.customer_id WHERE o.customer_id = 42" },
      ],
    },
  });
  check("analyzeBatch returns top-k summaries",
    batch.error === undefined && batch.result?.top_k_summaries?.length === 1,
    JSON.stringify(batch.result?.top_k_summaries || batch.error));
  check("analyzeBatch applies DDL before the later statement",
    batch.result?.statements?.[1]?.cost_before > 0 && Number(batch.result?.statements?.[0]?.index) === 0,
    JSON.stringify(batch.result?.statements));
  check("analyzeBatch flags the cross-database join",
    batch.result?.top_k_summaries?.[0]?.cross_database === true && batch.result?.cross_database_joins === 1,
    JSON.stringify(batch.result?.top_k_summaries?.[0]));
  check("analyzeBatch reports its module metrics",
    batch.meta?.batch_statements_count === 2 && batch.meta?.plan_summary_bytes > 0,
    JSON.stringify(batch.meta));

  // A selective predicate must report "fewer than one row" as 1, not 0.
  const selectiveBatch = call({
    id: "batch-selective",
    method: "analyzeBatch",
    params: {
      default_database: "tiny",
      databases: [{ name: "tiny", dialect: "postgres", schemas: [{ name: "public", tables: [{
        name: "events", rows: 10, pageSize: 8192,
        columns: [{ name: "id", distinct: 1000000 }],
        indexes: [],
      }] }] }],
      statements: [{ sql: "SELECT id FROM tiny.public.events WHERE id = 42" }],
    },
  });
  check("analyzeBatch reports a sub-row estimate as at least 1 row",
    selectiveBatch.error === undefined &&
      (selectiveBatch.result?.top_k_summaries || []).length === 1 &&
      selectiveBatch.result.top_k_summaries[0].rows >= 1,
    JSON.stringify(selectiveBatch.result?.top_k_summaries || selectiveBatch.error));

  // analyzeBatch: the DuckDB columnar profile plus a destructive simulation.
  const duckBatch = call({
    id: "batch-duckdb",
    method: "analyzeBatch",
    params: {
      default_database: "analytics",
      databases: [{
        name: "analytics", dialect: "duckdb",
        schemas: [{ name: "main", tables: [{
          name: "events", rows: 1000000, pageSize: 8192,
          columns: [
            { name: "id", distinct: 1000000 },
            { name: "user_id", distinct: 250000 },
            { name: "status", distinct: 5 },
            { name: "created_at", distinct: 365 },
            { name: "region", distinct: 20 },
            { name: "amount", distinct: 10000 },
            { name: "currency", distinct: 5 },
            { name: "channel", distinct: 8 },
          ],
          indexes: [],
          partitions: ["created_at"],
        }] }],
      }],
      statements: [
        { sql: "SELECT id, user_id FROM analytics.main.events WHERE created_at = '2024-01-01'" },
        { sql: "DROP TABLE analytics.main.events" },
      ],
    },
  });
  const duckSummary = (duckBatch.result?.top_k_summaries || []).find((s) => s.statement === 0);
  const dropSummary = (duckBatch.result?.top_k_summaries || []).find((s) => s.statement === 1);
  check("analyzeBatch models the duckdb profile",
    duckBatch.error === undefined && duckSummary?.cost > 0 &&
      (duckBatch.result?.statements?.[0]?.features || []).includes("dialect:duckdb"),
    JSON.stringify(duckSummary || duckBatch.error));
  check("analyzeBatch classifies a destructive statement without executing it",
    duckBatch.result?.statements?.[1]?.effect_classification === "destructive" &&
      /^destructive:/.test(dropSummary?.risk || "") &&
      /DROP TABLE/.test(dropSummary?.plan || ""),
    JSON.stringify(duckBatch.result?.statements?.[1] || {}));

  // ATTACH credentials are stripped at the parser boundary: the secret must not
  // appear in the reply at all, and the mounted database stays usable.
  const attachBatch = call({
    id: "batch-attach",
    method: "analyzeBatch",
    params: {
      databases: [{ name: "shop", dialect: "postgres", schemas: [{ name: "public", tables: [] }] }],
      statements: [
        { sql: "ATTACH 'postgres://appuser:s3cr3t-pass@db.internal:5432/app?password=s3cr3t-pass&ssl=true' AS app (TYPE postgres)" },
        { sql: "USE app" },
        { sql: "CREATE TABLE main.events (id INTEGER)" },
        { sql: "SELECT id FROM app.main.events" },
      ],
    },
  });
  const attachJSON = JSON.stringify(attachBatch);
  check("analyzeBatch strips ATTACH credentials and still mounts the database",
    attachBatch.error === undefined &&
      (attachBatch.result?.statements || []).every((s) => s.error === undefined) &&
      attachBatch.result?.statements?.[2]?.affected_objects?.[0] === "table app.main.events" &&
      attachBatch.result?.statements?.[3]?.effect_classification === "read" &&
      !/appuser|s3cr3t-pass|password=/.test(attachJSON) &&
      attachJSON.includes("postgres://db.internal:5432/app?ssl=true"),
    JSON.stringify(attachBatch.result?.statements || attachBatch.error));

  const tooMany = call({
    id: "batch-limit",
    method: "analyzeBatch",
    params: {
      databases: [{ name: "d", schemas: [{ name: "public", tables: [] }] }],
      statements: Array.from({ length: 501 }, () => ({ sql: "SELECT 1" })),
    },
  });
  check("analyzeBatch fails closed above 500 statements", /E_LIMIT_STATEMENTS/.test(tooMany.error || ""), tooMany.error);

  const shop = {
    tables: [
      { name: "orders", rows: 1000000, pageSize: 8192, columns: [{ name: "id", distinct: 1000000 }, { name: "customer_id", distinct: 250000 }], indexes: [] },
      { name: "customers", rows: 500000, pageSize: 8192, columns: [{ name: "id", distinct: 500000 }, { name: "country", distinct: 40 }], indexes: [] },
    ],
  };
  const fromSQL = call({
    id: "sql",
    method: "computePlan",
    params: { catalog: shop, sql: "SELECT * FROM orders o JOIN customers c ON o.customer_id = c.id WHERE o.customer_id = 42" },
  });
  check("raw SQL is translated to a plan spec",
    fromSQL.error === undefined && fromSQL.result?.spec?.table === "orders" && fromSQL.result?.spec?.joins?.length === 1,
    JSON.stringify(fromSQL.result?.spec || fromSQL.error));

  // compileSql returns a PlanSpec that computePlan accepts verbatim.
  const compiled = call({
    id: "compile",
    method: "compileSql",
    params: { catalog: shop, sql: "SELECT * FROM orders o JOIN customers c ON o.customer_id = c.id WHERE o.customer_id = 42" },
  });
  check("compileSql returns a PlanSpec",
    compiled.error === undefined && compiled.result?.table === "orders" && compiled.result?.joins?.length === 1,
    JSON.stringify(compiled.result || compiled.error));

  const viaSpec = call({
    id: "spec",
    method: "computePlan",
    params: { catalog: shop, query: compiled.result },
  });
  check("computePlan accepts a compiled PlanSpec",
    viaSpec.error === undefined && viaSpec.result?.deltaPercent > 0,
    `delta=${viaSpec.result?.deltaPercent}`);

  // A raw SQL string passed as params.query must be compiled, not rejected.
  const viaString = call({
    id: "strq",
    method: "computePlan",
    params: { catalog: shop, query: "SELECT * FROM orders o JOIN customers c ON o.customer_id = c.id WHERE o.customer_id = 42" },
  });
  check("computePlan compiles a string passed as query",
    viaString.error === undefined && viaString.result?.deltaPercent > 0,
    viaString.error || `delta=${viaString.result?.deltaPercent}`);

  // Full flow from the issue's SQL, end to end, no unmarshal error.
  const issueCatalog = {
    tables: [
      { name: "orders", rows: 1000000, pageSize: 8192, columns: [
        { name: "id", distinct: 1000000 }, { name: "total_cents", distinct: 5000 }, { name: "customer_id", distinct: 250000 }
      ], indexes: [] },
      { name: "customers", rows: 500000, pageSize: 8192, columns: [
        { name: "id", distinct: 500000 }, { name: "country", distinct: 40 }
      ], indexes: [] },
    ],
  };
  const issueSql = "SELECT o.id, o.total_cents FROM orders o JOIN customers c ON o.customer_id = c.id WHERE c.country = 'US' AND o.total_cents = 4999";
  const issueCompiled = call({ id: "ic", method: "compileSql", params: { catalog: issueCatalog, sql: issueSql } });
  check("issue SQL compiles to a PlanSpec",
    issueCompiled.error === undefined && issueCompiled.result?.table === "orders" && issueCompiled.result?.joins?.length === 1,
    issueCompiled.error || JSON.stringify(issueCompiled.result?.spec || issueCompiled.result));
  const issuePlan = call({ id: "ip", method: "computePlan", params: { catalog: issueCatalog, query: issueCompiled.result } });
  check("issue SQL yields a valid PLAN COST",
    issuePlan.error === undefined && typeof issuePlan.result?.before?.total === "number",
    issuePlan.error || JSON.stringify(issuePlan.result));

  const badSQL = call({ id: "badsql", method: "computePlan", params: { catalog: shop, sql: "SELECT * FROM orders UNION SELECT 1" } });
  check("unsupported SQL is rejected with a position", /line 1, column/.test(badSQL.error || "") && /UNION/.test(badSQL.error || ""),
    badSQL.error);

  const unknown = call({ id: "u", method: "dropTables", params: {} });
  check("unknown method fails closed", /unknown method/.test(unknown.error || ""), unknown.error);

  // computePlan deliberately allows 2 MiB for large catalogs, so the 512 KiB
  // guard is exercised through a method that still has the small envelope.
  const big = call({
    id: "big",
    method: "compileSql",
    params: { padding: "a".repeat(512 * 1024 + 16) },
  });
  check("oversized payload is rejected", /512 KiB/.test(big.error || ""), big.error);

  const broken = JSON.parse(globalThis.dalangsCall("{not json"));
  check("malformed json is contained", /invalid request/.test(broken.error || ""), broken.error);

  const after = call({
    id: "after",
    method: "parseCatalog",
    params: { format: "sql", content: "CREATE TABLE t (id BIGINT PRIMARY KEY);" },
  });
  check("module still answers after errors", after.error === undefined && after.result?.tables?.[0]?.name === "t");

  console.log(failures === 0 ? "\nwasm: ok" : `\nwasm: ${failures} failure(s)`);
  process.exit(failures === 0 ? 0 : 1);
}

main().catch((error) => {
  console.error(`wasm: ${error.message}`);
  process.exit(1);
});
