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

<div class="dialog-backdrop">
	<div class="dialog" role="dialog" aria-modal="true" aria-labelledby="settings-title">
		<form class="stack" onsubmit={save}>
			<h2 id="settings-title">Inference</h2>
			<p class="muted small">
				The default router holds the server key. BYOK keeps the visitor's key in this tab's memory only: it is
				never written to storage, sly_data, or telemetry, and it is wiped on unload.
			</p>

			<fieldset class="row" style="border: 0; padding: 0; gap: 1rem">
				<legend class="small muted">Mode</legend>
				<label class="row" style="text-transform: none; letter-spacing: 0; font-size: 14px">
					<input type="radio" name="mode" value="router" bind:group={form.mode} style="width: auto" /> default router
				</label>
				<label class="row" style="text-transform: none; letter-spacing: 0; font-size: 14px">
					<input type="radio" name="mode" value="byok" bind:group={form.mode} style="width: auto" /> BYOK
				</label>
			</fieldset>

			{#if form.mode === 'router'}
				<div>
					<label for="router-endpoint">Router endpoint</label>
					<input id="router-endpoint" bind:value={form.routerEndpoint} />
				</div>
				<p class="small muted" style="margin: 0">
					The model is chosen by the proxy (<code>UPSTREAM_MODEL</code>) so a visitor cannot point the server key at an
					arbitrary model. Save probes <code>/healthz</code>; if the proxy holds no key it reports
					<code>upstream: unset</code> and the app stays in deterministic mode.
				</p>
			{:else}
				<div>
					<label for="byok-endpoint">OpenAI-compatible endpoint</label>
					<input id="byok-endpoint" bind:value={form.byokEndpoint} />
				</div>
				<div>
					<label for="byok-model">Model</label>
					<input id="byok-model" bind:value={form.byokModel} />
				</div>
				<div>
					<label for="byok-key">API key (memory only)</label>
					<input id="byok-key" type="password" autocomplete="off" spellcheck="false" bind:value={form.byokKey} />
				</div>
			{/if}

			<div class="row" style="justify-content: space-between; margin-top: 0.5rem">
				<button type="button" class="ghost" onclick={() => onSave({ ...form, byokKey: '' })}>Wipe key</button>
				<span class="row">
					<button type="button" class="ghost" onclick={onClose}>Cancel</button>
					<button type="submit" class="primary">Save</button>
				</span>
			</div>
		</form>
	</div>
</div>
