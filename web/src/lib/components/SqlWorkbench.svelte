<script lang="ts">
	import type { PeerResult } from '#lib/agent/runtime';

	let {
		value,
		oninput,
		running,
		canAsk,
		error,
		peer,
		mcpNote,
		onRun,
		onCancel,
		onAsk
	}: {
		value: string;
		oninput: (value: string) => void;
		running: boolean;
		canAsk: boolean;
		error: string;
		peer: PeerResult | null;
		mcpNote: string;
		onRun: () => void;
		onCancel: () => void;
		onAsk: () => void;
	} = $props();
</script>

<label for="sql">SQL → plan spec (compiled in the Web Worker)</label>
<textarea
	id="sql"
	value={value}
	oninput={(event) => oninput(event.currentTarget.value)}
	spellcheck="false"
	rows="7"
></textarea>

<div class="actions">
	<button class="primary" onclick={onRun} disabled={running}>
		{running ? 'Running Wasm & Agents…' : 'Run execution plan'}
	</button>
	{#if running}
		<button class="stop" onclick={onCancel}>Stop</button>
	{/if}
	<button class="secondary" onclick={onAsk} disabled={running || !canAsk}>Ask peer</button>
</div>

{#if error}
	<p class="error" role="alert">{error}</p>
{/if}

{#if peer}
	<div class="peer">
		<div class="peer-head">
			<span class="tag" class:ok={peer.outcome === 'answered'} class:warn={peer.outcome === 'unknown_outcome'} class:bad={peer.outcome !== 'answered' && peer.outcome !== 'unknown_outcome'}>
				peer · {peer.outcome}
			</span>
			<span class="source">source: {peer.source}</span>
		</div>
		{#if peer.detail}<p class="detail">{peer.detail}</p>{/if}
		{#if peer.body}<pre>{JSON.stringify(peer.body, null, 2)}</pre>{/if}
	</div>
{/if}

{#if mcpNote}
	<p class="note">{mcpNote}</p>
{/if}

<style>
	.actions {
		display: flex;
		gap: 0.5rem;
		flex-wrap: wrap;
		align-items: center;
		margin-top: 0.7rem;
	}

	/* Tactile primary: a physical key, not a pill. The darker bottom edge is what
	   makes the press read as movement. */
	.primary {
		border: 1px solid var(--accent);
		border-bottom: 2px solid var(--accent-edge);
		background: var(--accent);
		color: var(--accent-on);
		font-weight: 600;
	}

	.primary:hover:not(:disabled) {
		border-color: var(--accent-hover);
		border-bottom-color: var(--accent-edge);
		background: var(--accent-hover);
	}

	.primary:active:not(:disabled) {
		border-bottom-width: 1px;
		transform: translateY(1px);
	}

	.stop {
		border-color: var(--danger);
		border-bottom: 2px solid var(--danger-hover);
		background: var(--danger);
		color: #fff;
		font-weight: 600;
	}

	.stop:hover:not(:disabled) {
		border-color: var(--danger-hover);
		background: var(--danger-hover);
		color: #fff;
	}

	.secondary {
		background: var(--bg-surface);
	}

	.error {
		margin: 0.6rem 0 0;
		color: var(--danger);
		font-family: var(--mono);
		font-size: 12px;
		white-space: pre-wrap;
	}

	.peer {
		display: grid;
		gap: 0.4rem;
		margin-top: 0.8rem;
		padding-top: 0.8rem;
		border-top: 1px solid var(--border-crisp);
	}

	.peer-head {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		flex-wrap: wrap;
	}

	.tag {
		display: inline-flex;
		align-items: center;
		border: 1px solid var(--border-crisp);
		border-radius: 999px;
		background: var(--bg-surface);
		padding: 0.15rem 0.5rem;
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 11px;
		white-space: nowrap;
	}

	.tag.ok {
		border-color: rgba(21, 128, 61, 0.45);
		background: rgba(21, 128, 61, 0.07);
		color: var(--ok);
	}

	.tag.bad {
		border-color: rgba(220, 38, 38, 0.45);
		background: rgba(220, 38, 38, 0.06);
		color: var(--danger);
	}

	.tag.warn {
		border-color: rgba(180, 83, 9, 0.45);
		background: rgba(180, 83, 9, 0.07);
		color: var(--warn);
	}

	.source {
		color: var(--text-muted);
		font-size: 11px;
	}

	.detail {
		margin: 0;
		font-size: 12px;
	}

	.peer pre {
		margin: 0;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-subtle);
		padding: 0.7rem;
		overflow-x: auto;
		font-size: 12px;
	}

	.note {
		margin: 0.6rem 0 0;
		color: var(--text-muted);
		font-size: 11px;
	}
</style>
