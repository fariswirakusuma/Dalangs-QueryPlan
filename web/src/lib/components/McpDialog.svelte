<script lang="ts">
	import { validateMcpUrl } from '#lib/agents/peerUrl';

	let {
		declaredServers,
		note,
		busy = false,
		onAllow,
		onDeny,
		onClose
	}: {
		declaredServers: string[];
		note: string;
		busy?: boolean;
		onAllow: (url: string) => void | Promise<void>;
		onDeny: (url: string) => void;
		onClose: () => void;
	} = $props();

	let url = $state('');
	let localError = $state('');

	function submit(event: SubmitEvent) {
		event.preventDefault();
		localError = '';
		const raw = url.trim();
		try {
			validateMcpUrl(raw);
		} catch (error) {
			localError = error instanceof Error ? error.message : String(error);
			return;
		}
		void onAllow(raw);
	}

	function deny() {
		localError = '';
		onDeny(url.trim());
	}
</script>

<div class="backdrop">
	<div class="modal" role="dialog" aria-modal="true" aria-labelledby="mcp-title">
		<p class="kind">mcp discovery</p>
		<h2 id="mcp-title">Discover MCP service</h2>
		<p class="detail">
			Third-party MCP discovery and calls require explicit consent before any network contact. Invalid
			endpoints and denied requests fail closed; credentials and private context never leave this tab.
		</p>
		<p class="scope">
			Scope in this build: MCP discovery and consent (JSON-RPC <code>initialize</code>). Grounded tool execution
			is the registered local site action <code>run_cost_model</code>; MCP <code>tools/call</code> is not invoked.
		</p>

		<div class="declared">
			<p class="label">Declared by network</p>
			{#if declaredServers.length === 0}
				<p class="empty">No MCP servers are declared by this network.</p>
			{:else}
				<ul>
					{#each declaredServers as server (server)}
						<li><code>{server}</code></li>
					{/each}
				</ul>
			{/if}
		</div>

		<form onsubmit={submit}>
			<label class="label" for="mcp-url">MCP endpoint URL</label>
			<input
				id="mcp-url"
				type="url"
				bind:value={url}
				placeholder="https://tools.example/mcp"
				autocomplete="off"
				spellcheck="false"
			/>
			<p class="hint">HTTPS required; localhost HTTP allowed for development. No embedded credentials.</p>

			{#if localError}
				<p class="status error" role="alert">Fail-closed: {localError}</p>
			{/if}
			{#if note}
				<p class="status" class:error={note.startsWith('Fail-closed')} role="status">{note}</p>
			{/if}

			<div class="actions">
				<button type="button" class="ghost" onclick={onClose}>Close</button>
				<button type="button" class="deny" onclick={deny} disabled={busy}>Deny</button>
				<button type="submit" class="allow" disabled={busy}>
					{busy ? 'Discovering…' : 'Allow & discover'}
				</button>
			</div>
		</form>
	</div>
</div>

<style>
	.backdrop {
		position: fixed;
		inset: 0;
		z-index: 50;
		display: grid;
		place-items: center;
		padding: 1rem;
		background: rgba(17, 24, 39, 0.45);
		backdrop-filter: blur(2px);
	}
	.modal {
		width: min(560px, 100%);
		border: 1px solid var(--border-strong);
		border-radius: 8px;
		background: var(--bg-surface);
		padding: 1.25rem;
		box-shadow: 0 18px 48px rgba(17, 24, 39, 0.18);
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
	h2 { margin-bottom: 0.5rem; font-size: 18px; }
	.detail { margin: 0 0 0.75rem; color: var(--text-muted); font-size: 13px; }
	.scope {
		margin: 0 0 0.75rem;
		border: 1px solid #CBD5E1;
		border-left: 3px solid #0F766E;
		border-radius: 6px;
		background: #F8FAFC;
		padding: 0.5rem 0.6rem;
		color: #334155;
		font-size: 12px;
		line-height: 1.5;
	}
	.declared { margin-bottom: 0.75rem; padding: 0.6rem 0.75rem; border: 1px solid var(--border-crisp); border-radius: 6px; background: var(--bg-subtle); }
	.label { margin: 0 0 0.35rem; color: var(--text-muted); font-size: 11px; font-weight: 700; letter-spacing: 0.04em; text-transform: uppercase; }
	.empty { margin: 0; font-size: 13px; color: var(--text-muted); }
	ul { margin: 0; padding-left: 1rem; }
	li { font-size: 13px; }
	code { font-family: var(--mono); font-size: 12px; }
	form { display: grid; gap: 0.35rem; }
	input {
		width: 100%;
		box-sizing: border-box;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-surface);
		padding: 0.55rem 0.7rem;
		font: inherit;
		font-size: 13px;
	}
	.hint { margin: 0; color: var(--text-muted); font-size: 12px; }
	.status { margin: 0.25rem 0 0; font-size: 13px; color: var(--text-muted); }
	.status.error { color: var(--danger); font-family: var(--mono); font-size: 12px; }
	.actions { display: flex; justify-content: flex-end; gap: 0.5rem; margin-top: 0.75rem; }
	.ghost, .deny, .allow { padding: 0.45rem 0.8rem; border-radius: 6px; font: inherit; font-size: 13px; cursor: pointer; }
	.ghost { border: 1px solid var(--border-crisp); background: var(--bg-surface); color: var(--text); }
	.deny { border: 1px solid var(--danger); border-bottom: 2px solid var(--danger-hover); background: var(--bg-surface); color: var(--danger); font-weight: 600; }
	.allow { border: 1px solid var(--accent); border-bottom: 2px solid var(--accent-edge); background: var(--accent); color: var(--accent-on); font-weight: 600; }
	.allow:disabled, .deny:disabled { opacity: 0.5; cursor: not-allowed; }
</style>
