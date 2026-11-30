<script lang="ts">
	import type { ConsentDecision, ConsentRequest } from '#lib/agents/consent';

	let {
		request,
		onDecide
	}: { request: ConsentRequest | null; onDecide: (decision: ConsentDecision) => void } = $props();
</script>

{#if request}
	<div class="dialog-backdrop">
		<div class="dialog" role="alertdialog" aria-modal="true" aria-labelledby="consent-title" aria-describedby="consent-detail">
			<p class="tag warn">{request.kind.replaceAll('_', ' ')}</p>
			<h2 id="consent-title">{request.title}</h2>
			<p id="consent-detail" class="muted">{request.detail}</p>
			<p class="small">
				Target <code>{request.target}</code>
			</p>
			{#if request.arguments !== undefined}
				<p class="small muted">Arguments that will be sent:</p>
				<pre class="code">{JSON.stringify(request.arguments, null, 2)}</pre>
			{/if}
			<div class="row" style="justify-content: flex-end; margin-top: 1rem">
				<button class="ghost" onclick={() => onDecide('denied')}>Deny</button>
				<button class="primary" onclick={() => onDecide('granted')}>Allow once</button>
			</div>
		</div>
	</div>
{/if}
