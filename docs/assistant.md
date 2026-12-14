# SQL Assistant

The **SQL Assistant** is a collapsible panel in the right column of the
**Query & Batch Workbench** (`AssistantPanel.svelte`). It answers
questions about SQL, execution plans, indexes, the active catalog, and database
engineering, grounded in the catalog already loaded into the session.

It is a **UI capability**, not a fourth agent. It has its own `sql_assistant`
inference slot: the default router or a BYOK endpoint, configured independently
in the **Inference** dialog like the three agent slots. When that slot is left on
inherit, the assistant uses the default slot and then `query_orchestrator`.
`web/static/agent-manifest.json` and `web/static/dalangs_network.json` stay
unchanged. The published delegation graph remains the three-agent network
(`query_orchestrator` → `plan_detector` / `index_projector`); the assistant is
not declared in either contract, has no network identity, and cannot be
delegated to.

## What a turn sends

`session.askAssistant()` builds one plain chat request in the browser:

1. A fixed system prompt (`ASSISTANT_SYSTEM_PROMPT`) that limits the assistant
   to SQL authoring and rewriting, execution-plan interpretation, indexes, and
   database engineering for the supported engines. Anything else gets exactly
   one short refusal sentence. It also forbids arithmetic: costs, page I/O,
   selectivity, join order, index size, and write amplification may only be
   quoted verbatim from the engine's `PlanSummary`.
2. A compact catalog block from `buildCatalogContext()`: the detected dialect,
   the table count, and one line per table with its columns and declared types,
   row count, and indexes. Tables referenced by the active SQL are listed first.
   The block is capped at **4,096 characters** (`CATALOG_CONTEXT_LIMIT`) and
   ends with `… (catalog truncated)` when it does not fit. It is schema metadata
   only; no row data or credentials are included.
3. The active SQL, capped at **1,200 characters** (`SQL_CONTEXT_LIMIT`), as a
   reference only. It is never executed by the assistant.
4. The engine's `PlanSummary` for the selected statement, capped at **800
   characters** (`PLAN_SUMMARY_LIMIT`). If no plan has been computed, the
   context says so and the assistant must ask the visitor to run
   **Compute Plan**, never calculate the number itself.
5. The last **six** messages of the thread (`ASSISTANT_HISTORY_LIMIT`), then the
   new question. The visible thread is trimmed back to six after every turn.

The endpoint and model come from `#assistantConfig()`:
`agentConfig()['sql_assistant']` first, then `inference.config()` (the default
slot), then `agentConfig()['query_orchestrator']`. Each slot is set in the
**Inference** dialog and can be router or BYOK. A run with no configured slot
stops before any request and shows *Configure inference or BYOK in Settings to
use the SQL Assistant.*

## No arithmetic

The assistant is a reasoning/chat layer, not a second cost engine. The TinyGo
Wasm module owns SQL parsing, join ordering, page I/O, selectivity, index size,
and write-amplification math. The chat receives only the engine's compact
`PlanSummary`; it must not compute, estimate, or show formulas. If the visitor
asks for a number that is not in that summary, the answer is to press
**Compute Plan** (or **Run Agentic Reasoning**) and let the Wasm worker produce
it. A query with 10–12 joins or thousands of catalog tables therefore does not
grow the chat prompt: the prompt stays bounded while the engine does the work.

The assistant also never mutates state. It has no tools, so it cannot run the
engine itself; it may ask the visitor to press **Compute Plan** (or **Run
Agentic Reasoning**) and then reason over the returned `PlanSummary`. Proposed
SQL is only text in a fenced block; **Load into SQL Editor** replaces the editor
contents for review, and DDL/apply still passes through the normal effect
classification and explicit confirmation flow.

## Keys and telemetry

A BYOK key is attached only as the request's `Authorization: Bearer …` header
by `streamChat()` in `web/src/lib/agents/inference.ts`. The key is never placed
in a message, the catalog block, the prompt, the trace, or a telemetry record,
and the default-router path keeps the key in the proxy rather than the browser.
The key lives in the active tab's memory only (`credential_storage: memory_only`
in the manifest) and is dropped on reload; only the endpoint/model profile
persists.
Assistant turns emit no agent-loop telemetry and are not written to the export
bundle's `audit_receipt.json`.

## Generated SQL

The system prompt asks for executable SQL in fenced `sql` blocks.
`extractSqlBlocks()` collects each non-empty block in document order, and the
panel renders one **Load into SQL Editor** button per block.
`loadAssistantSql()` only replaces the editor text and resets the statement
index. Nothing is parsed, costed, or executed by the click; **Compute Plan** or
**Run Stateful Batch** remains an explicit next action, and destructive
statements still pass through the normal effect classification and guards.

## Limitations

- **No separate model preflight.** The assistant calls `streamChat()` directly
  and skips `preflightModel()`, so its endpoint/model is not checked against
  `inference.model_policy` or the context window before the request. The
  Inference dialog and `validateInferenceEndpoint()` still apply.
- **Router turns inherit the 700-token cap** (`ROUTER_MAX_TOKENS`, clamped again
  by the proxy). BYOK calls send no `max_tokens` and use the provider's default.
- **Both are bounded by the 115 s turn limit** (`MAX_TURN_MS`), with the panel's
  45 s first-byte and 15 s idle timeouts. **Stop** aborts the active turn.
- The catalog, SQL, and `PlanSummary` blocks are character budgets, not token
  counts; a very large catalog is truncated, not summarised.
- Off-topic refusal is prompt guidance, not a runtime content filter. The chat
  has no tools and no ability to execute or apply SQL.

## Where it lives

| Path | Role |
| --- | --- |
| `web/src/lib/components/AssistantPanel.svelte` | Collapsible `<details>` panel, thread, fenced-SQL load buttons, Stop/Send |
| `web/src/lib/assistant/assistant.ts` | System prompt, catalog context, SQL-block extraction, six-message trim |
| `web/src/lib/agents/session.svelte.ts` | `askAssistant()` / `loadAssistantSql()`, slot selection, cancellation |
| `web/src/lib/agents/inference.ts` | Shared `streamChat()`; BYOK `Authorization` header, router cap, turn limit |
| `web/src/lib/assistant/assistant.test.ts` | Prompt scope, catalog cap/truncation, block extraction, history trim |
| `web/tests/e2e/assistant.spec.ts` | Mocked BYOK turn: catalog-grounded SQL, key absent from the request body, load into editor |

To reproduce: open **Inference**, set the **SQL Assistant** slot to the default
router or a BYOK endpoint and save; expand **SQL Assistant**; ask a question
about the active catalog; then click **Load into SQL Editor** on a returned
block and inspect the SQL before running anything.
