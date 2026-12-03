<script lang="ts">
	import { onMount } from 'svelte';
	import type { InferenceSettings } from '#lib/agents/inference';
	import { fetchFreeModels, FREE_FALLBACK, formatContext, type FreeModelOption } from '#lib/agents/freeModels';

	let {
		initial,
		agents,
		unavailable = {},
		onClearUnavailable,
		onSave,
		onClose
	}: {
		initial: InferenceSettings;
		agents: string[];
		unavailable?: Record<string, string>;
		onClearUnavailable?: () => void;
		onSave: (settings: InferenceSettings) => void;
		onClose: () => void;
	} = $props();

	// The dialog is mounted only while open, so seeding from `initial` once is
	// deliberate: later prop changes must not overwrite what the visitor types.
	// Deep-clone per-agent slots so cancelling never mutates session state.
	// svelte-ignore state_referenced_locally
	let form = $state<InferenceSettings>({
		...initial,
		agents: Object.fromEntries(Object.entries(initial.agents).map(([k, v]) => [k, { ...v }]))
	});

	// The catalog lives in this component's memory for as long as the dialog is
	// open. Nothing is written to storage.
	let models = $state<FreeModelOption[]>([]);
	let catalogNote = $state('loading the free catalog…');
	let loading = $state(false);

	async function loadModels() {
		loading = true;
		try {
			const list = await fetchFreeModels();
			models = list.length > 0 ? list : FREE_FALLBACK;
			catalogNote =
				list.length > 0 ? `${list.length} free models from the catalog` : 'catalog listed no free models';
		} catch (error) {
			models = FREE_FALLBACK;
			catalogNote = `${error instanceof Error ? error.message : String(error)} — built-in list`;
		} finally {
			loading = false;
		}
	}

	onMount(loadModels);

	/** Refresh retries every model that failed earlier in this tab. */
	function refreshModels() {
		onClearUnavailable?.();
		void loadModels();
	}

	// A saved id that is not in the fetched list must stay selectable, never
	// silently reset to the first option.
	const options = $derived(
		form.routerModel === '' || models.some((model) => model.id === form.routerModel)
			? models
			: [{ id: form.routerModel, name: form.routerModel, contextLength: 0 }, ...models]
	);

	/** A slot's saved model stays selectable even when the catalog lacks it. */
	function slotOptions(current: string): FreeModelOption[] {
		return current === '' || options.some((model) => model.id === current)
			? options
			: [{ id: current, name: current, contextLength: 0 }, ...options];
	}

	/** Which model an "inherit" row will actually use, in one line. */
	function inheritedModel(agent: string): string {
		if (form.agents[agent].mode !== 'inherit') return '';
		if (form.mode === 'byok') return form.byokModel.trim() || 'BYOK default';
		return modelLabel(form.routerModel);
	}

	function modelLabel(id: string): string {
		if (id.trim() === '') return 'proxy default';
		return options.find((model) => model.id === id)?.name ?? id;
	}

	// Every agent gets a slot row; "inherit" keeps the default endpoint.
	// svelte-ignore state_referenced_locally
	for (const agent of agents) {
		form.agents[agent] ??= { mode: 'inherit', endpoint: '', model: '', key: '' };
	}

	function wipeAllKeys() {
		const clearedAgents = Object.fromEntries(
			Object.entries(form.agents).map(([name, slot]) => [name, { ...slot, key: '' }])
		);
		onSave({ ...form, byokKey: '', agents: clearedAgents });
	}

	function resetProfile() {
		const resetAgents = Object.fromEntries(
			agents.map((name) => [name, { mode: 'inherit' as const, endpoint: '', model: '', key: '' }])
		);
		onSave({
			...form,
			mode: 'router',
			routerModel: '',
			byokEndpoint: 'https://api.openai.com/v1/chat/completions',
			byokModel: 'gpt-4o-mini',
			byokKey: '',
			agents: resetAgents
		});
	}

	function save(event: SubmitEvent) {
		event.preventDefault();
		onSave(form);
	}
</script>

<div class="backdrop">
	<div class="modal" role="dialog" aria-modal="true" aria-labelledby="settings-title">
		<form onsubmit={save}>
			<h2 id="settings-title">Inference</h2>
			<p class="detail">
				The default router holds the server key. BYOK keeps the visitor's key in this tab's memory only: it is
				never written to storage, sly_data, or telemetry, and it is wiped on unload.
			</p>

			<fieldset class="modes">
				<legend>Default slot</legend>
				<label>
					<input type="radio" name="mode" value="router" bind:group={form.mode} /> default router
				</label>
				<label>
					<input type="radio" name="mode" value="byok" bind:group={form.mode} /> BYOK
				</label>
			</fieldset>

			{#if form.mode === 'router'}
				<div class="field">
					<label for="router-endpoint">Router endpoint</label>
					<input id="router-endpoint" bind:value={form.routerEndpoint} />
				</div>

				<div class="field">
					<label for="router-model">
						Model
						<span class="free-badge">Free tier enforced</span>
					</label>
					<div class="model-row">
						<select id="router-model" bind:value={form.routerModel} disabled={loading && options.length === 0}>
							<option value="">proxy default</option>
							{#each options as model (model.id)}
								<option value={model.id} disabled={Boolean(unavailable[model.id])}>
									{model.name} — {formatContext(model.contextLength)}{unavailable[model.id]
										? ' · unavailable'
										: ''}
								</option>
							{/each}
						</select>
						<button type="button" class="refresh" onclick={refreshModels} disabled={loading}>
							{loading ? 'Loading…' : 'Refresh'}
						</button>
					</div>
					{#if form.routerModel && unavailable[form.routerModel]}
						<p class="hint warn">
							Unavailable this session: {unavailable[form.routerModel].slice(0, 140)}. Pick another model,
							use proxy default, or Refresh to retry.
						</p>
					{/if}
					<p class="hint">
						<span class="mono">{catalogNote}</span>. Only <code>:free</code> ids are listed and the proxy
						refuses anything else with <code>400 free_tier_only</code>, so a paid model cannot be spent.
						The list lives in this tab's memory only.
					</p>
				</div>
			{:else}
				<div class="field">
					<label for="byok-endpoint">OpenAI-compatible endpoint</label>
					<input id="byok-endpoint" bind:value={form.byokEndpoint} />
				</div>
				<div class="field">
					<label for="byok-model">Model</label>
					<input id="byok-model" bind:value={form.byokModel} />
				</div>
				<p class="hint">
					BYOK spends your own key over HTTPS directly from this tab, so any model id your provider accepts
					is allowed here — the proxy's free-tier gate does not apply.
				</p>
				<div class="field">
					<label for="byok-key">API key (memory only)</label>
					<input id="byok-key" type="password" autocomplete="off" spellcheck="false" bind:value={form.byokKey} />
				</div>
			{/if}

			<section class="slots">
				<h3>Per-agent endpoints</h3>
				<p class="hint">
					Each row inherits the default until you switch it to <b>router</b> (pick any free model) or
					<b>BYOK</b> (any provider; your key never leaves this tab). Mix them freely.
				</p>

				{#each agents as agent (agent)}
					<div class="slot">
						<div class="slot-head">
							<span class="slot-name">{agent}</span>
							{#if inheritedModel(agent)}
								<span class="slot-effective">inherits · {inheritedModel(agent)}</span>
							{/if}
							<select aria-label={`mode for ${agent}`} bind:value={form.agents[agent].mode}>
								<option value="inherit">inherit</option>
								<option value="router">router</option>
								<option value="byok">BYOK</option>
							</select>
						</div>

						{#if form.agents[agent].mode !== 'inherit'}
							<div class="slot-fields">
								<div class="field">
									<label for={`slot-endpoint-${agent}`}>Endpoint</label>
									<input
										id={`slot-endpoint-${agent}`}
										placeholder={form.agents[agent].mode === 'byok' ? form.byokEndpoint : form.routerEndpoint}
										bind:value={form.agents[agent].endpoint}
									/>
								</div>
								<div class="field">
									<label for={`slot-model-${agent}`}>Model</label>
									{#if form.agents[agent].mode === 'router'}
										<select id={`slot-model-${agent}`} bind:value={form.agents[agent].model}>
											<option value="">default model</option>
											{#each slotOptions(form.agents[agent].model) as model (model.id)}
												<option value={model.id} disabled={Boolean(unavailable[model.id])}>
													{model.name} — {formatContext(model.contextLength)}{unavailable[model.id]
														? ' · unavailable'
														: ''}
												</option>
											{/each}
										</select>
										<p class="hint">Free id only; empty inherits the default model above.</p>
									{:else}
										<input id={`slot-model-${agent}`} bind:value={form.agents[agent].model} />
									{/if}
								</div>
								{#if form.agents[agent].mode === 'byok'}
									<div class="field">
										<label for={`slot-key-${agent}`}>API key (memory only)</label>
										<input
											id={`slot-key-${agent}`}
											type="password"
											autocomplete="off"
											spellcheck="false"
											bind:value={form.agents[agent].key}
										/>
									</div>
								{/if}
							</div>
						{/if}
					</div>
				{/each}
			</section>

			<div class="actions">
				<span class="left">
					<button type="button" class="ghost" onclick={wipeAllKeys}>Clear keys</button>
					<button
						type="button"
						class="ghost"
						onclick={resetProfile}
						title="Wipe memory-only keys and return to the proxy default"
					>
						Clear key &amp; profile
					</button>
				</span>
				<span class="right">
					<button type="button" class="ghost" onclick={onClose}>Cancel</button>
					<button type="submit" class="primary">Save</button>
				</span>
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
		overflow-y: auto;
	}

	.modal {
		width: min(620px, 100%);
		max-height: 90dvh;
		overflow-y: auto;
		border: 1px solid var(--border-strong);
		border-radius: 8px;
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

	form {
		display: grid;
		gap: 0.75rem;
	}

	h2 {
		font-size: 18px;
	}

	h3 {
		margin-bottom: 0.2rem;
		color: var(--text-muted);
		font-size: 11px;
		font-weight: 700;
		letter-spacing: 0.07em;
		text-transform: uppercase;
	}

	.detail {
		margin: 0;
		color: var(--text-muted);
		font-size: 12px;
	}

	.modes {
		display: flex;
		align-items: center;
		gap: 1rem;
		margin: 0;
		border: 0;
		padding: 0;
	}

	.modes legend {
		margin-bottom: 0.35rem;
		color: var(--text-muted);
		font-size: 11px;
		font-weight: 600;
		letter-spacing: 0.06em;
		text-transform: uppercase;
	}

	.modes label {
		display: flex;
		align-items: center;
		gap: 0.35rem;
		margin: 0;
		font-size: 14px;
		font-weight: 400;
		letter-spacing: 0;
		text-transform: none;
	}

	.modes input {
		width: auto;
	}

	.field {
		display: grid;
		gap: 0;
	}

	.hint {
		margin: 0;
		color: var(--text-muted);
		font-size: 12px;
	}
	.hint.warn {
		color: var(--warn);
		font-family: var(--mono);
		font-size: 11.5px;
	}

	/* The security claim the visitor needs to see, not read. */
	.free-badge {
		display: inline-flex;
		align-items: center;
		margin-left: 0.4rem;
		border: 1px solid rgba(56, 189, 248, 0.4);
		border-radius: 999px;
		background: rgba(56, 189, 248, 0.14);
		padding: 0.05rem 0.45rem;
		color: #38BDF8;
		font-family: var(--mono);
		font-size: 10px;
		font-weight: 700;
		letter-spacing: 0.05em;
		text-transform: uppercase;
		vertical-align: middle;
	}

	.model-row {
		display: flex;
		gap: 0.4rem;
		min-width: 0;
	}

	.model-row select {
		flex: 1 1 auto;
		min-width: 0;
		font-family: var(--mono);
		font-variant-numeric: tabular-nums;
		font-size: 12.5px;
	}

	.refresh {
		flex: 0 0 auto;
		border: 1px solid #334155;
		border-radius: 6px;
		background: #1E293B;
		padding: 0 0.6rem;
		color: #E2E8F0;
		font-size: 12px;
		cursor: pointer;
	}

	.refresh:hover:not(:disabled) {
		background: #334155;
	}

	.refresh:disabled {
		opacity: 0.55;
		cursor: not-allowed;
	}

	.mono {
		font-family: var(--mono);
	}

	code {
		font-family: var(--mono);
	}

	.slots {
		border-top: 1px solid var(--border-crisp);
		padding-top: 0.75rem;
	}

	.slot {
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		padding: 0.6rem 0.7rem;
		margin-top: 0.5rem;
	}

	.slot-head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem;
		flex-wrap: wrap;
	}

	.slot-name {
		font-family: var(--mono);
		font-size: 12px;
		font-weight: 600;
	}
	.slot-effective {
		min-width: 0;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 11px;
	}

	.slot-head select {
		width: auto;
		min-width: 8rem;
	}

	.slot-fields {
		display: grid;
		gap: 0.5rem;
		margin-top: 0.6rem;
	}

	.actions {
		display: flex;
		justify-content: space-between;
		align-items: center;
		flex-wrap: wrap;
		gap: 0.5rem;
		margin-top: 0.25rem;
	}

	.left,
	.right {
		display: flex;
		gap: 0.5rem;
		flex-wrap: wrap;
	}

	.ghost {
		background: transparent;
		border-color: var(--border-crisp);
	}

	.primary {
		border: 1px solid var(--accent);
		border-bottom: 2px solid var(--accent-edge);
		background: var(--accent);
		color: var(--accent-on);
		font-weight: 600;
	}

	.primary:hover:not(:disabled) {
		border-color: var(--accent-hover);
		background: var(--accent-hover);
		color: var(--accent-on);
	}

	.primary:active:not(:disabled) {
		border-bottom-width: 1px;
		transform: translateY(1px);
	}

	@media (prefers-reduced-motion: reduce) {
		.modal {
			animation: none;
		}
	}
</style>
