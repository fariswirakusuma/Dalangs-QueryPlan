<script lang="ts">
	import type { McpServer } from '#lib/mcp/client';
	import { validateMcpUrl } from '#lib/agents/peerUrl';

	let {
		declaredServers,
		servers,
		note,
		result,
		busy = false,
		canApply = false,
		onAllow,
		onOauth,
		onDeny,
		onCall,
		onApply,
		onClose
	}: {
		declaredServers: string[];
		servers: McpServer[];
		note: string;
		result: {
			server: string;
			tool: string;
			outcome: string;
			text?: string;
			isError?: boolean;
			detail?: string;
			requestId?: number;
		} | null;
		busy?: boolean;
		canApply?: boolean;
		onAllow: (url: string, token?: string) => void | Promise<void>;
		onOauth: (url: string) => void | Promise<void>;
		onDeny: (url: string) => void;
		onCall: (server: string, tool: string, args: unknown) => void | Promise<void>;
		onApply?: () => void;
		onClose: () => void;
	} = $props();

	let url = $state('');
	let token = $state('');
	let localError = $state('');
	let selectedServer = $state('');
	let selectedTool = $state('');
	let argsText = $state('{}');

	/** Only the metadata bridge tools this MVP declares are shown. */
	const ALLOWED_TOOLS = ['introspect_catalog', 'explain_plan'];
	const activeServer = $derived(servers.find((server) => server.url === selectedServer) ?? servers[0]);
	const activeTools = $derived((activeServer?.tools ?? []).filter((tool) => ALLOWED_TOOLS.includes(tool.name)));
	const activeTool = $derived(activeTools.find((tool) => tool.name === selectedTool) ?? activeTools[0]);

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
		void onAllow(raw, token.trim() || undefined);
	}

	function oauth() {
		localError = '';
		const raw = url.trim();
		try {
			validateMcpUrl(raw);
		} catch (error) {
			localError = error instanceof Error ? error.message : String(error);
			return;
		}
		void onOauth(raw);
	}

	function deny() {
		localError = '';
		onDeny(url.trim());
	}

	function call() {
		localError = '';
		if (!activeServer || !activeTool) return;
		let args: unknown;
		try {
			args = argsText.trim() === '' ? {} : JSON.parse(argsText);
		} catch (error) {
			localError = `Arguments must be valid JSON: ${error instanceof Error ? error.message : String(error)}`;
			return;
		}
		if (typeof args !== 'object' || args === null || Array.isArray(args)) {
			localError = 'Arguments must be a JSON object.';
			return;
		}
		void onCall(activeServer.url, activeTool.name, args);
	}
</script>

<div class="backdrop">
	<div class="modal" role="dialog" aria-modal="true" aria-labelledby="mcp-title">
		<p class="kind">mcp tools</p>
		<h2 id="mcp-title">Discover MCP service</h2>
		<p class="detail">
			Third-party MCP discovery and calls require explicit consent before any network contact. Invalid
			endpoints and denied requests fail closed; an authorization token is scoped to the exact endpoint and
			never reaches the LLM router, a peer site, telemetry, or a log. Interactive sign-in uses OAuth 2.1
			authorization code + PKCE; tokens are kept in this tab’s memory, endpoint-scoped, and never sent to
			the router, a peer, telemetry, or a log.
		</p>
		<p class="scope">
			Metadata-only bridge: the closed tool allowlist is <code>introspect_catalog</code> and
			<code>explain_plan</code>. Discovery uses JSON-RPC <code>initialize</code> + <code>tools/list</code>;
			no raw row data is requested. An authorization token is stored against the exact endpoint only.
		</p>

		<div class="declared">
			<p class="label">Declared by network</p>
			{#if declaredServers.length === 0}
				<p class="empty">No MCP servers are declared by this network.</p>
			{:else}
				<ul>
					{#each declaredServers as server (server)}
						<li>
							<code>{server}</code>
							<button type="button" class="connect" onclick={() => void onAllow(server)} disabled={busy}>
								Connect
							</button>
						</li>
					{/each}
				</ul>
				<p class="hint">Connecting still opens the explicit consent dialog naming the origin and allowed tools.</p>
			{/if}
		</div>

		<form onsubmit={submit}>
			<label class="label" for="mcp-url">MCP endpoint URL</label>
			<input
				id="mcp-url"
				type="url"
				bind:value={url}
				placeholder="https://mcp.deepwiki.com/mcp"
				autocomplete="off"
				spellcheck="false"
			/>
			<p class="hint">HTTPS required; localhost HTTP allowed for development. No embedded credentials.</p>

			<label class="label" for="mcp-token">Authorization token (optional)</label>
			<input
				id="mcp-token"
				type="password"
				bind:value={token}
				placeholder="stored only for this exact MCP endpoint"
				autocomplete="off"
				spellcheck="false"
			/>
			<p class="hint">Kept in destination-scoped memory; never sent to the LLM router, a peer, telemetry, or a log.</p>

			{#if localError}
				<p class="status error" role="alert">Fail-closed: {localError}</p>
			{/if}
			{#if note}
				<p class="status" class:error={note.startsWith('Fail-closed')} role="status">{note}</p>
			{/if}

			<div class="actions">
				<button type="button" class="ghost" onclick={onClose}>Close</button>
				<button type="button" class="deny" onclick={deny} disabled={busy}>Deny</button>
				<button type="button" class="ghost" onclick={oauth} disabled={busy}>
					Sign in with OAuth
				</button>
				<button type="submit" class="allow" disabled={busy}>
					{busy ? 'Working…' : 'Allow & discover'}
				</button>
			</div>
		</form>

		<section class="servers">
			<p class="label">Discovered servers</p>
			{#if servers.length === 0}
				<p class="empty">No server discovered in this tab yet.</p>
			{:else}
				<ul class="server-list">
					{#each servers as server (server.url)}
						<li>
							<div>
								<strong>{server.name ?? 'MCP server'}</strong>
								<code>{server.url}</code>
							</div>
							<span class="count">{server.tools.length} tool{server.tools.length === 1 ? '' : 's'}</span>
						</li>
					{/each}
				</ul>

				{#if activeServer}
					<div class="call">
						<div class="row">
							<div class="field">
								<label for="mcp-server">Server</label>
								<select
									id="mcp-server"
									value={activeServer.url}
									onchange={(event) => {
										selectedServer = event.currentTarget.value;
										selectedTool = '';
									}}
								>
									{#each servers as server (server.url)}
										<option value={server.url}>{server.name ?? server.url}</option>
									{/each}
								</select>
							</div>
							<div class="field">
								<label for="mcp-tool">Tool</label>
								<select
									id="mcp-tool"
									value={activeTool?.name ?? ''}
									onchange={(event) => (selectedTool = event.currentTarget.value)}
									disabled={activeTools.length === 0}
								>
									{#each activeTools as tool (tool.name)}
										<option value={tool.name}>{tool.name}</option>
									{/each}
								</select>
							</div>
						</div>

						{#if activeTool}
							{#if activeTool.description}
								<p class="hint">{activeTool.description}</p>
							{/if}
							<div class="field">
								<label for="mcp-args">Arguments (JSON)</label>
								<textarea id="mcp-args" rows="4" bind:value={argsText} spellcheck="false"></textarea>
							</div>
							<details class="schema">
								<summary>Input schema</summary>
								<pre>{JSON.stringify(activeTool.inputSchema, null, 2)}</pre>
							</details>
							<button type="button" class="allow" onclick={call} disabled={busy}>
								{busy ? 'Working…' : `Call ${activeTool.name}`}
							</button>
						{:else}
							<p class="empty">This server exposes no tools.</p>
						{/if}
					</div>

					<button type="button" class="apply" onclick={onApply} disabled={!canApply || busy}>
						Apply via MCP (Requires Confirmation)
					</button>
				{/if}
			{/if}

			{#if result}
				<div class="result">
					<p class="label">
						Last result: {result.tool} · {result.outcome}{result.isError ? ' · tool error' : ''}{result.requestId !== undefined ? ` · JSON-RPC ${result.requestId}` : ''}
					</p>
					{#if result.text}<pre>{result.text}</pre>{/if}
					{#if result.detail}<p class="status error">{result.detail}</p>{/if}
				</div>
			{/if}
		</section>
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
		overflow-y: auto;
	}
	.modal {
		width: min(640px, 100%);
		min-width: 0;
		max-height: 90dvh;
		overflow-y: auto;
		border: 1px solid var(--border-strong);
		border-radius: 8px;
		background: var(--bg-surface);
		padding: 1.25rem;
		box-shadow: 0 18px 48px rgba(17, 24, 39, 0.18);
		animation: mcp-enter 180ms var(--ease-out-soft);
	}
	@keyframes mcp-enter {
		from {
			opacity: 0.6;
			transform: translateY(4px) scale(0.99);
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
	.declared,
	.servers { margin-bottom: 0.75rem; padding: 0.6rem 0.75rem; border: 1px solid var(--border-crisp); border-radius: 6px; background: var(--bg-subtle); }
	.label { margin: 0 0 0.35rem; color: var(--text-muted); font-size: 11px; font-weight: 700; letter-spacing: 0.04em; text-transform: uppercase; }
	.empty { margin: 0; font-size: 13px; color: var(--text-muted); }
	ul { margin: 0; padding-left: 1rem; }
	li { font-size: 13px; }
	.declared li {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		margin: 0.15rem 0;
	}
	.connect {
		flex: 0 0 auto;
		border: 1px solid #0d9488;
		border-radius: 6px;
		background: #ecfdf5;
		padding: 0.2rem 0.55rem;
		color: #0f766e;
		font: inherit;
		font-size: 11px;
		font-weight: 600;
		cursor: pointer;
	}
	.connect:hover:not(:disabled) { background: #ccfbf1; }
	.connect:disabled { opacity: 0.5; cursor: not-allowed; }
	code { font-family: var(--mono); font-size: 12px; overflow-wrap: anywhere; }
	form { display: grid; gap: 0.35rem; }
	input,
	select,
	textarea {
		width: 100%;
		min-width: 0;
		box-sizing: border-box;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-surface);
		padding: 0.55rem 0.7rem;
		font: inherit;
		font-size: 13px;
	}
	textarea { resize: vertical; font-family: var(--mono); font-size: 12px; }
	.hint { margin: 0; color: var(--text-muted); font-size: 12px; }
	.status { margin: 0.25rem 0 0; font-size: 13px; color: var(--text-muted); }
	.status.error { color: var(--danger); font-family: var(--mono); font-size: 12px; }
	.actions { display: flex; justify-content: flex-end; gap: 0.5rem; margin-top: 0.75rem; }
	.ghost, .deny, .allow { padding: 0.45rem 0.8rem; border-radius: 6px; font: inherit; font-size: 13px; cursor: pointer; }
	.ghost { border: 1px solid var(--border-crisp); background: var(--bg-surface); color: var(--text); }
	.deny { border: 1px solid var(--danger); border-bottom: 2px solid var(--danger-hover); background: var(--bg-surface); color: var(--danger); font-weight: 600; }
	.allow { border: 1px solid var(--accent); border-bottom: 2px solid var(--accent-edge); background: var(--accent); color: var(--accent-on); font-weight: 600; }
	.allow:disabled, .deny:disabled { opacity: 0.5; cursor: not-allowed; }
	.server-list { list-style: none; margin: 0; padding: 0; display: grid; gap: 0.35rem; }
	.server-list li { display: flex; align-items: center; justify-content: space-between; gap: 0.5rem; border-bottom: 1px solid var(--border-crisp); padding-bottom: 0.35rem; }
	.server-list div { display: grid; min-width: 0; gap: 0.1rem; }
	.count { flex: 0 0 auto; color: var(--text-muted); font-size: 11px; }
	.call { display: grid; gap: 0.35rem; margin-top: 0.6rem; }
	.apply {
		width: 100%;
		margin-top: 0.4rem;
		border: 1px solid var(--danger);
		border-bottom: 2px solid var(--danger-hover);
		border-radius: 6px;
		background: var(--bg-surface);
		padding: 0.45rem 0.8rem;
		color: var(--danger);
		font: inherit;
		font-size: 12.5px;
		font-weight: 700;
		cursor: pointer;
	}
	.apply:hover:not(:disabled) { background: rgba(220, 38, 38, 0.06); }
	.apply:disabled { opacity: 0.45; cursor: not-allowed; }
	.row { display: grid; grid-template-columns: 1fr 1fr; gap: 0.5rem; }
	.field { display: grid; gap: 0.2rem; min-width: 0; }
	.field label { margin: 0; }
	.schema summary { cursor: pointer; color: var(--text-muted); font-size: 12px; }
	.schema pre,
	.result pre {
		max-height: 220px;
		overflow: auto;
		margin: 0.35rem 0 0;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-surface);
		padding: 0.55rem;
		font-family: var(--mono);
		font-size: 11.5px;
		white-space: pre-wrap;
	}
	.result { margin-top: 0.6rem; }
	@media (max-width: 560px) {
		.backdrop { place-items: start center; padding: 0.5rem; }
		.modal { max-height: calc(100dvh - 1rem); padding: 1rem 0.85rem; }
		.row { grid-template-columns: 1fr; }
	}
	@media (prefers-reduced-motion: reduce) {
		.modal { animation: none; }
	}
</style>
