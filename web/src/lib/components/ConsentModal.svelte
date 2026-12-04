<script lang="ts">
	import type { ConsentDecision, ConsentRequest } from '#lib/agents/consentGuard';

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
				<button class="deny" onclick={() => onDecide('denied')}>Deny</button>
				<button class="allow" onclick={() => onDecide('granted')}>Allow once</button>
			</div>
		</div>
	</div>
{/if}

<style>
	.backdrop {
		position: fixed;
		inset: 0;
		/* Above the MCP/Settings dialogs: a tool call is initiated from inside
		   the MCP dialog, so its consent prompt must win the stacking order. */
		z-index: 60;
		display: grid;
		place-items: center;
		padding: 1rem;
		background: rgba(17, 24, 39, 0.45);
		backdrop-filter: blur(2px);
	}

	/* The decision is security-critical: arrive fast, do not bounce. */
	.modal {
		width: min(560px, 100%);
		border: 1px solid var(--border-strong);
		border-radius: 6px;
		background: var(--bg-surface);
		padding: 1.25rem;
		box-shadow: 0 18px 48px rgba(17, 24, 39, 0.18);
		animation: enter 140ms ease-out;
	}

	@keyframes enter {
		from {
			transform: scale(0.98);
			opacity: 0.6;
		}
		to {
			transform: scale(1);
			opacity: 1;
		}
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
		margin: 0 0 0.5rem;
		color: var(--text-muted);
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
		color: var(--text-muted);
		font-size: 11px;
		letter-spacing: 0.04em;
		text-transform: uppercase;
	}

	pre {
		margin: 0;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-subtle);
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

	.deny {
		border-color: var(--danger);
		border-bottom: 2px solid var(--danger-hover);
		background: var(--bg-surface);
		color: var(--danger);
		font-weight: 600;
	}

	.deny:hover:not(:disabled) {
		border-color: var(--danger-hover);
		background: rgba(220, 38, 38, 0.06);
		color: var(--danger-hover);
	}

	.allow {
		border: 1px solid var(--accent);
		border-bottom: 2px solid var(--accent-edge);
		background: var(--accent);
		color: var(--accent-on);
		font-weight: 600;
	}

	.allow:hover:not(:disabled) {
		border-color: var(--accent-hover);
		background: var(--accent-hover);
		color: var(--accent-on);
	}

	.allow:active:not(:disabled) {
		border-bottom-width: 1px;
		transform: translateY(1px);
	}

	@media (prefers-reduced-motion: reduce) {
		.modal {
			animation: none;
		}
	}
</style>
