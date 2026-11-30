<script lang="ts">
	import type { ConsentDecision, ConsentRequest } from '#lib/agent/consent';

	let {
		request,
		onDecide
	}: { request: ConsentRequest | null; onDecide: (decision: ConsentDecision) => void } = $props();
</script>

{#if request}
	<div class="backdrop">
		<div class="modal" role="alertdialog" aria-modal="true" aria-labelledby="consent-title" aria-describedby="consent-detail">
			<p class="kind">{request.kind.replaceAll('_', ' ')}</p>
			<h2 id="consent-title">{request.title}</h2>
			<p id="consent-detail" class="detail">{request.detail}</p>
			<p class="target">Target <code>{request.target}</code></p>
			{#if request.arguments !== undefined}
				<p class="args">Arguments that will be sent:</p>
				<pre>{JSON.stringify(request.arguments, null, 2)}</pre>
			{/if}
			<div class="actions">
				<button class="ghost" onclick={() => onDecide('denied')}>Deny</button>
				<button class="primary" onclick={() => onDecide('granted')}>Allow once</button>
			</div>
		</div>
	</div>
{/if}

<style>
	.backdrop {
		position: fixed;
		inset: 0;
		z-index: 50;
		display: grid;
		place-items: center;
		padding: 1rem;
		background: rgba(4, 5, 7, 0.72);
		backdrop-filter: blur(3px);
	}

	.modal {
		width: min(560px, 100%);
		border: 1px solid var(--line-strong);
		border-radius: 12px;
		background: var(--panel);
		padding: 1.25rem;
		box-shadow: 0 30px 80px rgba(0, 0, 0, 0.55);
	}

	.kind {
		display: inline-flex;
		margin: 0 0 0.5rem;
		border: 1px solid rgba(255, 180, 84, 0.45);
		border-radius: 999px;
		padding: 0.15rem 0.45rem;
		color: var(--warn);
		font-family: var(--mono);
		font-size: 11px;
	}

	h2 {
		margin-bottom: 0.5rem;
		font-size: 18px;
	}

	.detail {
		margin: 0 0 0.5rem;
		color: var(--muted);
	}

	.target {
		margin: 0.5rem 0;
		font-size: 12px;
	}

	code {
		font-family: var(--mono);
	}

	.args {
		margin: 0.5rem 0 0.25rem;
		color: var(--muted);
		font-size: 12px;
	}

	pre {
		margin: 0;
		border: 1px solid var(--line);
		border-radius: 6px;
		background: var(--bg);
		padding: 0.7rem;
		overflow-x: auto;
		font-size: 12px;
	}

	.actions {
		display: flex;
		justify-content: flex-end;
		gap: 0.5rem;
		margin-top: 1rem;
	}

	.ghost {
		background: transparent;
	}

	.primary {
		border-color: var(--accent);
		background: var(--accent);
		color: var(--bg);
		font-weight: 650;
	}

	.primary:hover:not(:disabled) {
		background: #d7ff85;
		color: var(--bg);
	}
</style>
