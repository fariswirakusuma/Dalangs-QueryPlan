<script lang="ts">
	import type { PeerResult } from '#lib/agent/runtime';
	import type { RunError } from '#lib/agent/errors';

	let {
		value,
		oninput,
		running,
		canAsk,
		error,
		peer,
		mcpNote,
		onCompute,
		onRun,
		onCancel,
		onAsk,
		onOpenSettings
	}: {
		value: string;
		oninput: (value: string) => void;
		running: boolean;
		canAsk: boolean;
		error: RunError | null;
		peer: PeerResult | null;
		mcpNote: string;
		onCompute: () => void;
		onRun: () => void;
		onCancel: () => void;
		onAsk: () => void;
		onOpenSettings: () => void;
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
	<button class="primary" onclick={onCompute} disabled={running}>Compute Wasm Plan</button>
	<button class="agentic" onclick={onRun} disabled={running}>Run Agentic Optimizer</button>
	{#if running}
		<button class="stop" onclick={onCancel}>Stop</button>
	{/if}
	<button class="secondary" onclick={onAsk} disabled={running || !canAsk}>Ask peer</button>
</div>

{#if error}
	<div class="error" role="alert" data-kind={error.kind}>
		<p class="error-title">{error.title}</p>
		<p class="error-detail">{error.detail}</p>
		{#if error.hint}
			<p class="error-hint">{error.hint}</p>
		{/if}
		{#if error.canComputeLocally}
			<div class="error-actions">
				<button class="secondary" onclick={onOpenSettings}>Open Inference settings</button>
				<button class="secondary" onclick={onCompute} disabled={running}>Compute Wasm Plan</button>
			</div>
		{/if}
	</div>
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

	/* Two distinct paths: the local one works offline, the agentic one needs a
	   provider. The primary colour marks the one that always answers. */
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

	.agentic {
		border-color: var(--border-strong);
		background: var(--bg-surface);
		font-weight: 600;
	}

	.agentic:hover:not(:disabled) {
		border-color: var(--accent);
		color: var(--accent-hover);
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
		margin-top: 0.75rem;
		border: 1px solid rgba(220, 38, 38, 0.45);
		border-left: 3px solid var(--danger);
		border-radius: 6px;
		background: rgba(220, 38, 38, 0.05);
		padding: 0.7rem 0.8rem;
	}

	.error[data-kind='cancelled'] {
		border-color: var(--border-crisp);
		border-left-color: var(--border-strong);
		background: var(--bg-subtle);
	}

	.error-title {
		margin: 0;
		color: var(--danger);
		font-size: 13px;
		font-weight: 650;
	}

	.error[data-kind='cancelled'] .error-title {
		color: var(--text-muted);
	}

	.error-detail {
		margin: 0.25rem 0 0;
		font-family: var(--mono);
		font-size: 12px;
		white-space: pre-wrap;
	}

	.error-hint {
		margin: 0.35rem 0 0;
		color: var(--text-muted);
		font-size: 12px;
	}

	.error-actions {
		display: flex;
		gap: 0.5rem;
		flex-wrap: wrap;
		margin-top: 0.6rem;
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
