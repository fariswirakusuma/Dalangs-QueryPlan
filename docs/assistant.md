# SQL Assistant

The **SQL Assistant** (`AssistantPanel.svelte`) is a collapsible panel in the right column of **Query & Batch Workbench**. It answers questions about SQL, execution plans, indexes, the active catalog, and database engineering, grounded in the catalog already loaded.

It is a **UI capability, not a fourth agent**. It has its own `sql_assistant` inference slot (default router or BYOK), configured independently in the **Inference** dialog like the three agent slots. On inherit, it uses the default slot and then `query_orchestrator`. `agent-manifest.json` and `dalangs_network.json` stay unchanged: the published graph remains `query_orchestrator` → `plan_detector` / `index_projector`, the assistant is not declared, has no network identity, and cannot be delegated to.

## What a turn sends

`session.askAssistant()` builds one plain chat request in the browser:

1. Fixed system prompt (`ASSISTANT_SYSTEM_PROMPT`): limits scope to SQL authoring/rewriting, execution-plan interpretation, indexes, and database engineering for supported engines; anything else gets exactly one short refusal sentence. Forbids arithmetic: costs, page I/O, selectivity, join order, index size, and write amplification may only be quoted verbatim from `PlanSummary`.
2. Compact catalog block from `buildCatalogContext()`: detected dialect, table count, one line per table with columns + declared types, row count, and indexes; active-SQL tables listed first. Capped at **4,096 characters** (`CATALOG_CONTEXT_LIMIT`), ending `… (catalog truncated)` when it overflows. Schema metadata only; no row data or credentials.
3. Active SQL if present, reference only, capped at **1,200 characters** (`SQL_CONTEXT_LIMIT`); never executed by the assistant.
4. Selected statement's `PlanSummary`, capped at **800 characters** (`PLAN_SUMMARY_LIMIT`). If no plan exists, context says so and the assistant must ask for **Compute Plan**, never calculate.
5. Last **six** messages (`ASSISTANT_HISTORY_LIMIT`) then the new question; the visible thread is trimmed to six after every turn.

Endpoint/model comes from `#assistantConfig()`: `agentConfig()['sql_assistant']` first, then `inference.config()` (default slot), then `agentConfig()['query_orchestrator']`. With no configured slot it stops before any request and shows *Configure inference or BYOK in Settings to use the SQL Assistant.*

## No arithmetic, no mutation

The TinyGo Wasm module owns SQL parsing, join ordering, page I/O, selectivity, index size, and write-amplification math. The chat receives only `PlanSummary`; it must not compute, estimate, or show formulas. For a number not in the summary, it asks the visitor to press **Compute Plan** (or **Run Agentic Reasoning**). A query with 10–12 joins or thousands of catalog tables does not grow the prompt: context stays bounded. The assistant has no tools, cannot run the engine, and never mutates state. Proposed SQL is only text in a fenced block; **Load into SQL Editor** replaces the editor contents for review, and DDL/apply still passes the normal effect classification and explicit confirmation flow.

## Keys and telemetry

A BYOK key is attached only as the request's `Authorization: Bearer …` header by `streamChat()` in `web/src/lib/agents/inference.ts`; never in a message, catalog block, prompt, trace, or telemetry record. The default-router path keeps the key in the proxy rather than the browser. The key lives in tab memory only (`credential_storage: memory_only`) and is dropped on reload; only the endpoint/model profile persists. Assistant turns emit no agent-loop telemetry and are not written to `audit_receipt.json`.

## Generated SQL

The prompt requests executable SQL in fenced `sql` blocks. `extractSqlBlocks()` collects each non-empty block in document order; the panel renders one **Load into SQL Editor** button per block. `loadAssistantSql()` only replaces editor text and resets the statement index — nothing is parsed, costed, or executed by the click. **Compute Plan** or **Run Stateful Batch** remains the explicit next action; destructive statements still pass effect classification and guards.

## Limitations

- **No separate model preflight.** The assistant calls `streamChat()` directly and skips `preflightModel()`, so endpoint/model is not checked against `inference.model_policy` or the context window before the request. Inference dialog and `validateInferenceEndpoint()` still apply.
- **Router turns inherit the 700-token cap** (`ROUTER_MAX_TOKENS`, clamped again by the proxy); BYOK calls send no `max_tokens` and use the provider default.
- **Bounded by the 115 s turn limit** (`MAX_TURN_MS`), with the panel's 45 s first-byte and 15 s idle timeouts; **Stop** aborts the active turn.
- Catalog, SQL, and `PlanSummary` blocks are character budgets, not token counts; a large catalog is truncated, not summarised.
- Off-topic refusal is prompt guidance, not a runtime content filter; the chat has no tools and no ability to execute or apply SQL.

## Where it lives

| Path | Role |
| --- | --- |
| `web/src/lib/components/AssistantPanel.svelte` | Collapsible `<details>` panel, thread, fenced-SQL load buttons, Stop/Send |
| `web/src/lib/assistant/assistant.ts` | System prompt, catalog context, SQL-block extraction, six-message trim |
| `web/src/lib/agents/session.svelte.ts` | `askAssistant()` / `loadAssistantSql()`, slot selection, cancellation |
| `web/src/lib/agents/inference.ts` | Shared `streamChat()`; BYOK `Authorization` header, router cap, turn limit |
| `web/src/lib/assistant/assistant.test.ts` | Prompt scope, catalog cap/truncation, block extraction, history trim |
| `web/tests/e2e/assistant.spec.ts` | Mocked BYOK turn: catalog-grounded SQL, key absent from request body, load into editor |

To reproduce: open **Inference**, set the **SQL Assistant** slot to the default router or a BYOK endpoint and save; expand **SQL Assistant**; ask about the active catalog; click **Load into SQL Editor** on a returned block and inspect the SQL before running anything.
