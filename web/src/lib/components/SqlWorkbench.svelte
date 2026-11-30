<script lang="ts">
	import type { PeerResult } from '#lib/agent/runtime';

	let {
		value = $bindable(''),
		running,
		canAsk,
		error,
		peer,
		mcpNote,
		onRun,
		onCancel,
		onAsk
	}: {
		value?: string;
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

<label for="sql">SQL is compiled to a plan spec in the Web Worker</label>
<textarea id="sql" bind:value spellcheck="false" rows="7"></textarea>

<div class="actions">
	<button class="primary" onclick={onRun} disabled={running}>Run plan</button>
	{#if running}
		<button class="ghost" onclick={onCancel}>Cancel</button>
	{/if}
	<button class="ghost" onclick={onAsk} disabled={running || !canAsk}>Ask the peer</button>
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

	.primary {
		background: var(--accent);
		border-color: var(--accent);
		color: var(--bg);
		font-weight: 650;
	}

	.primary:hover:not(:disabled) {
		background: #d7ff85;
		color: var(--bg);
	}

	.ghost {
		background: transparent;
	}

	.error {
		color: var(--bad);
		font-family: var(--mono);
		font-size: 12px;
		white-space: pre-wrap;
	}

	.peer {
		display: grid;
		gap: 0.4rem;
		margin-top: 0.8rem;
		padding-top: 0.8rem;
		border-top: 1px dashed var(--line);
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
		gap: 0.35rem;
		border: 1px solid var(--line-strong);
		border-radius: 999px;
		padding: 0.15rem 0.45rem;
		color: var(--muted);
		font-family: var(--mono);
		font-size: 11px;
		white-space: nowrap;
	}

	.tag.ok {
		border-color: rgba(200, 245, 106, 0.45);
		background: var(--accent-dim);
		color: var(--accent);
	}

	.tag.bad {
		border-color: rgba(255, 107, 107, 0.45);
		color: var(--bad);
	}

	.tag.warn {
		border-color: rgba(255, 180, 84, 0.45);
		color: var(--warn);
	}

	.source {
		color: var(--muted);
		font-size: 12px;
	}

	.detail {
		margin: 0;
		font-size: 12px;
	}

	.peer pre {
		margin: 0;
		border: 1px solid var(--line);
		border-radius: 6px;
		background: var(--bg);
		padding: 0.7rem;
		overflow-x: auto;
		font-size: 12px;
	}

	.note {
		margin: 0.6rem 0 0;
		color: var(--muted);
		font-size: 12px;
	}
</style>
