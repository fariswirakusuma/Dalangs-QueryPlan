<script lang="ts">
	import type { InferenceSettings } from '#lib/agent/inference';

	let {
		initial,
		onSave,
		onClose
	}: { initial: InferenceSettings; onSave: (settings: InferenceSettings) => void; onClose: () => void } = $props();

	// The dialog is mounted only while open, so seeding from `initial` once is
	// deliberate: later prop changes must not overwrite what the visitor types.
	// svelte-ignore state_referenced_locally
	let form = $state<InferenceSettings>({ ...initial });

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
				<legend>Mode</legend>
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
				<p class="hint">
					The model is chosen by the proxy (<code>UPSTREAM_MODEL</code>) so a visitor cannot point the server key at
					an arbitrary model. Save probes <code>/healthz</code>; if the proxy holds no key it reports
					<code>upstream: unset</code> and the app stays in deterministic mode.
				</p>
			{:else}
				<div class="field">
					<label for="byok-endpoint">OpenAI-compatible endpoint</label>
					<input id="byok-endpoint" bind:value={form.byokEndpoint} />
				</div>
				<div class="field">
					<label for="byok-model">Model</label>
					<input id="byok-model" bind:value={form.byokModel} />
				</div>
				<div class="field">
					<label for="byok-key">API key (memory only)</label>
					<input id="byok-key" type="password" autocomplete="off" spellcheck="false" bind:value={form.byokKey} />
				</div>
			{/if}

			<div class="actions">
				<button type="button" class="ghost" onclick={() => onSave({ ...form, byokKey: '' })}>Wipe key</button>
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

	form {
		display: grid;
		gap: 0.75rem;
	}

	h2 {
		font-size: 18px;
	}

	.detail {
		margin: 0;
		color: var(--muted);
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
		color: var(--muted);
		font-size: 12px;
		letter-spacing: 0.06em;
		text-transform: uppercase;
	}

	.modes label {
		display: flex;
		align-items: center;
		gap: 0.35rem;
		margin: 0;
		font-size: 14px;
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
		color: var(--muted);
		font-size: 12px;
	}

	code {
		font-family: var(--mono);
	}

	.actions {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 0.5rem;
		margin-top: 0.5rem;
	}

	.right {
		display: flex;
		gap: 0.5rem;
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
