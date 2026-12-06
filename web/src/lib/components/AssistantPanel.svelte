<script lang="ts">
	// SQL Assistant: a collapsible, domain-restricted chat. It is a UI
	// capability over the existing inference slot, not a published agent.
	import {
		extractSqlBlocks,
		type AssistantMessage
	} from '#lib/assistant/assistant';

	let {
		messages,
		busy,
		error,
		model,
		onAsk,
		onStop,
		onLoadSql
	}: {
		messages: AssistantMessage[];
		busy: boolean;
		error: string;
		/** The slot + model the chat will use, from the session. */
		model: string;
		onAsk: (text: string) => void;
		onStop: () => void;
		onLoadSql: (sql: string) => void;
	} = $props();

	let draft = $state('');

	function submit(event: SubmitEvent): void {
		event.preventDefault();
		const text = draft.trim();
		if (!text || busy) return;
		draft = '';
		onAsk(text);
	}
</script>

<details class="assistant">
	<summary>
		<span class="chev" aria-hidden="true">▸</span>
		<span class="title">SQL Assistant</span>
		<span class="note">UI helper · not a network agent</span>
		<span class="model">{model}</span>
	</summary>
	<div class="assistant-body">
		<p class="domain">
			Ask for SQL, a complex test, or a multi-query demo against this catalog. It reasons over
			the engine's PlanSummary, never calculates costs, and never executes SQL; suggestions load
			into the editor for explicit review. Off-topic chat is declined.
		</p>

		{#if messages.length > 0}
			<div class="thread">
				{#each messages as message}
					<article class="msg {message.role}">
						<span class="who">{message.role === 'user' ? 'you' : 'assistant'}</span>
						<pre class="body">{message.content || (busy && message.role === 'assistant' ? '…' : '')}</pre>
						{#if message.role === 'assistant'}
							{#each extractSqlBlocks(message.content) as sql, index (index)}
								<button
									class="load"
									type="button"
									onclick={() => onLoadSql(sql)}
								>
									Load into SQL Editor
								</button>
							{/each}
						{/if}
					</article>
				{/each}
			</div>
		{/if}

		{#if error}<p class="error" role="alert">{error}</p>{/if}

		<form onsubmit={submit}>
			<textarea
				bind:value={draft}
				rows="2"
				spellcheck="false"
				aria-label="Ask the SQL assistant"
				placeholder="Ask about indexes, joins, this catalog…"
			></textarea>
			<div class="actions">
				{#if busy}
					<button class="stop" type="button" onclick={onStop}>Stop</button>
				{:else}
					<button class="send" type="submit" disabled={!draft.trim()}>Send</button>
				{/if}
			</div>
		</form>
	</div>
</details>

<style>
	.assistant {
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-surface);
	}

	summary {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.45rem;
		padding: 0.6rem 0.75rem;
		list-style: none;
		cursor: pointer;
	}

	summary::-webkit-details-marker {
		display: none;
	}

	summary:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: -2px;
		border-radius: 6px;
	}

	.chev {
		color: var(--text-muted);
		font-size: 10px;
		transition: transform 120ms ease;
	}

	.assistant[open] .chev {
		transform: rotate(90deg);
	}

	.title {
		color: var(--text-muted);
		font-size: 11px;
		font-weight: 700;
		letter-spacing: 0.08em;
		text-transform: uppercase;
	}

	.note {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 10.5px;
	}

	.model {
		margin-left: auto;
		border: 1px solid var(--border-crisp);
		border-radius: 999px;
		background: var(--bg-subtle);
		padding: 0.1rem 0.45rem;
		color: #0f766e;
		font-family: var(--mono);
		font-size: 10px;
		white-space: nowrap;
	}

	.assistant-body {
		display: grid;
		gap: 0.5rem;
		border-top: 1px solid var(--bg-subtle);
		padding: 0.65rem 0.75rem 0.75rem;
	}

	.domain {
		margin: 0;
		color: var(--text-muted);
		font-size: 11px;
		line-height: 1.4;
	}

	.thread {
		display: grid;
		gap: 0.45rem;
		max-height: 18rem;
		overflow: auto;
	}

	.msg {
		display: grid;
		gap: 0.25rem;
		border-left: 2px solid var(--border-crisp);
		padding: 0.15rem 0.5rem;
	}

	.msg.user {
		border-left-color: #0d9488;
	}

	.who {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 9.5px;
		text-transform: uppercase;
		letter-spacing: 0.06em;
	}

	.body {
		margin: 0;
		color: var(--text-primary);
		font-family: var(--mono);
		font-size: 11.5px;
		line-height: 1.45;
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}

	.load {
		justify-self: start;
		border: 1px solid var(--border-crisp);
		border-radius: 5px;
		background: #ffffff;
		padding: 0.2rem 0.5rem;
		color: #0f766e;
		font-size: 10.5px;
		font-weight: 600;
		cursor: pointer;
	}

	.load:hover {
		background: rgba(13, 148, 136, 0.08);
		border-color: #0d9488;
	}

	.load:focus-visible,
	.send:focus-visible,
	.stop:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}

	form {
		display: grid;
		gap: 0.4rem;
	}

	textarea {
		min-height: 3.2rem;
		resize: vertical;
		font-family: var(--mono);
		font-size: 12px;
	}

	.actions {
		display: flex;
		justify-content: flex-end;
	}

	.send,
	.stop {
		border-radius: 6px;
		padding: 0.35rem 0.8rem;
		font-size: 12px;
		font-weight: 600;
		cursor: pointer;
	}

	.send {
		border: 1px solid #0f766e;
		background: #0d9488;
		color: #ffffff;
	}

	.send:disabled {
		opacity: 0.55;
		cursor: not-allowed;
	}

	.stop {
		border: 1px solid #cbd5e1;
		background: #ffffff;
		color: #1e293b;
	}

	.error {
		margin: 0;
		color: var(--danger);
		font-family: var(--mono);
		font-size: 11.5px;
	}
</style>
