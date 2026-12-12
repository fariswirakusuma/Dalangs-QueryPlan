<script lang="ts">
	// Explicit write/destructive confirmation for the MCP bridge.
	//
	// Presentation only: the session classifies the statement, decides what may
	// execute, and records the blocked count. This dialog exists so the target,
	// the exact DDL, and the destination origin are on screen before any call,
	// with DRY-RUN EXPLAIN as the default.
	import type { ApplyRequest } from '#lib/mcp/apply';

	let {
		request,
		busy = false,
		onConfirm,
		onCancel
	}: {
		request: ApplyRequest | null;
		busy?: boolean;
		onConfirm: (mode: 'dry-run' | 'write') => void | Promise<void>;
		onCancel: () => void;
	} = $props();

	let mode = $state<'dry-run' | 'write'>('dry-run');
</script>

{#if request}
	<div class="backdrop">
		<div class="modal" role="alertdialog" aria-modal="true" aria-labelledby="apply-title">
			<p class="kind">explicit write / destructive confirmation</p>
			<h2 id="apply-title">Apply via MCP?</h2>
			<p class="detail">
				This is the only path that can change a remote object. The default is a
				<code>DRY-RUN EXPLAIN</code>: it returns plan metadata and executes nothing.
			</p>

			<dl class="facts">
				<dt>Proposal id</dt>
				<dd><code>{request.requestId}</code></dd>
				<dt>Destination origin</dt>
				<dd><code>{request.origin}</code></dd>
				<dt>Target</dt>
				<dd><code>{request.server}</code></dd>
				<dt>Classification</dt>
				<dd><span class="class" class:destructive={request.classification === 'destructive'}>{request.classification}</span></dd>
			</dl>

			<p class="label">Exact DDL / arguments</p>
			<pre>{request.ddl}</pre>

			<fieldset>
				<legend>Action</legend>
				<label class="choice">
					<input type="radio" name="apply-mode" value="dry-run" bind:group={mode} />
					<span><strong>DRY-RUN EXPLAIN</strong> — plan metadata only, no write</span>
				</label>
				<label class="choice">
					<input type="radio" name="apply-mode" value="write" bind:group={mode} />
					<span>
						<strong>Execute write</strong>
						— the metadata-only bridge refuses <code>{request.classification}</code> execution and
						counts it as blocked
					</span>
				</label>
			</fieldset>

			<div class="actions">
				<button type="button" class="ghost" onclick={onCancel} disabled={busy}>Cancel</button>
				<button type="button" class="confirm" onclick={() => onConfirm(mode)} disabled={busy}>
					{busy ? 'Working…' : mode === 'dry-run' ? 'Run DRY-RUN EXPLAIN' : `Confirm ${request.classification}`}
				</button>
			</div>
		</div>
	</div>
{/if}

<style>
	.backdrop {
		position: fixed;
		inset: 0;
		z-index: 65;
		display: grid;
		place-items: center;
		padding: 1rem;
		background: rgba(17, 24, 39, 0.5);
		backdrop-filter: blur(2px);
		overflow-y: auto;
	}
	.modal {
		width: min(620px, 100%);
		max-height: 90dvh;
		overflow-y: auto;
		border: 1px solid var(--border-strong);
		border-radius: 6px;
		background: var(--bg-surface);
		padding: 1.25rem;
		box-shadow: 0 18px 48px rgba(17, 24, 39, 0.2);
	}
	.kind {
		display: inline-flex;
		margin: 0 0 0.5rem;
		border: 1px solid rgba(180, 83, 9, 0.4);
		border-radius: 999px;
		background: rgba(180, 83, 9, 0.07);
		padding: 0.15rem 0.5rem;
		color: var(--warn);
		font-family: var(--mono);
		font-size: 11px;
	}
	h2 {
		margin-bottom: 0.5rem;
		font-size: 18px;
	}
	.detail {
		margin: 0 0 0.75rem;
		color: var(--text-muted);
		font-size: 13px;
	}
	.facts {
		display: grid;
		grid-template-columns: max-content minmax(0, 1fr);
		gap: 0.25rem 0.75rem;
		margin: 0 0 0.75rem;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-subtle);
		padding: 0.6rem 0.7rem;
		font-size: 12px;
	}
	dt {
		color: var(--text-muted);
		font-size: 10.5px;
		font-weight: 700;
		letter-spacing: 0.05em;
		text-transform: uppercase;
	}
	dd {
		margin: 0;
		overflow-wrap: anywhere;
	}
	code,
	pre {
		font-family: var(--mono);
	}
	.class {
		border-radius: 999px;
		background: rgba(13, 148, 136, 0.12);
		padding: 0.05rem 0.45rem;
		color: #0f766e;
		font-weight: 700;
	}
	.class.destructive {
		background: rgba(220, 38, 38, 0.1);
		color: var(--danger);
	}
	.label {
		margin: 0 0 0.25rem;
		color: var(--text-muted);
		font-size: 11px;
		font-weight: 700;
		letter-spacing: 0.04em;
		text-transform: uppercase;
	}
	pre {
		max-height: 220px;
		overflow: auto;
		margin: 0 0 0.75rem;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-subtle);
		padding: 0.6rem;
		font-size: 11.5px;
		white-space: pre-wrap;
		word-break: break-word;
	}
	fieldset {
		display: grid;
		gap: 0.4rem;
		margin: 0 0 0.75rem;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		padding: 0.6rem 0.7rem;
	}
	legend {
		padding: 0 0.3rem;
		color: var(--text-muted);
		font-size: 10.5px;
		font-weight: 700;
		letter-spacing: 0.05em;
		text-transform: uppercase;
	}
	.choice {
		display: flex;
		align-items: flex-start;
		gap: 0.45rem;
		font-size: 12px;
		line-height: 1.45;
		cursor: pointer;
	}
	.choice input {
		margin-top: 0.15rem;
	}
	.actions {
		display: flex;
		justify-content: flex-end;
		gap: 0.5rem;
	}
	.ghost,
	.confirm {
		padding: 0.45rem 0.8rem;
		border-radius: 6px;
		font: inherit;
		font-size: 13px;
		cursor: pointer;
	}
	.ghost {
		border: 1px solid var(--border-crisp);
		background: var(--bg-surface);
		color: var(--text);
	}
	.confirm {
		border: 1px solid var(--danger);
		background: var(--danger);
		color: #fff;
		font-weight: 600;
	}
	button:disabled {
		opacity: 0.5;
		cursor: not-allowed;
	}
	@media (max-width: 560px) {
		.backdrop {
			place-items: start center;
			padding: 0.5rem;
		}
		.modal {
			padding: 1rem 0.85rem;
		}
		.facts {
			grid-template-columns: 1fr;
		}
	}
</style>
