<script lang="ts">
	// The guided launchpad: value proposition first, then the three steps.
	import DalangsLogo from './DalangsLogo.svelte';

	let { onOpenWorkbench, onRunDemo }: { onOpenWorkbench: () => void; onRunDemo: () => void } = $props();
</script>

<article class="banner">
	<div class="banner-body">
		<div class="brandline">
			<span class="brand-mark"><DalangsLogo size={58} /></span>
			<div>
				<span class="eyebrow">Dalangs QueryPlan</span>
				<h2>Simulate SQL plan costs and find the best index — in the browser.</h2>
			</div>
		</div>
		<p>
			Dalangs runs the query planner locally as Go WebAssembly. No SQL, no row data, and no credentials
			leave this tab. Pick a schema, write or load a query, and see the cost before and after every index
			the engine recommends.
		</p>
		<div class="banner-actions">
			<button class="btn-primary" onclick={onOpenWorkbench}>Launch Query Workbench</button>
			<button class="btn-secondary" onclick={onRunDemo}>Run Interactive Demo</button>
		</div>
	</div>
</article>

<div class="steps">
	<article class="step">
		<span class="step-no">01</span>
		<h3>Schema</h3>
		<p>Pick a preset or add tables and index candidates.</p>
	</article>
	<article class="step">
		<span class="step-no">02</span>
		<h3>Analyze &amp; Project</h3>
		<p>Run the Wasm planner, spot the bottleneck, see the cheaper plan.</p>
	</article>
	<article class="step">
		<span class="step-no">03</span>
		<h3>Export DDL</h3>
		<p>Copy the recommended index DDL straight into your database.</p>
	</article>
</div>

<style>
	.banner {
		border: 1px solid rgba(203, 213, 225, 0.8);
		border-left: 4px solid #0d9488;
		border-radius: 6px;
		background: #ffffff;
		padding: 1rem 1.15rem;
		margin-bottom: 1rem;
		box-shadow: var(--shadow-panel);
	}
	.brandline {
		display: flex;
		align-items: center;
		gap: 0.9rem;
		margin-bottom: 0.65rem;
	}
	.brandline > div {
		min-width: 0;
	}
	.brand-mark {
		display: inline-flex;
		flex: 0 0 auto;
		align-items: center;
		justify-content: center;
		width: 74px;
		height: 74px;
		border: 1px solid #cbd5e1;
		border-radius: 6px;
		background: linear-gradient(145deg, #ffffff, #f0fdfa);
		box-shadow: 0 10px 24px -18px rgba(15, 23, 42, 0.55);
	}
	.eyebrow {
		display: block;
		margin-bottom: 0.15rem;
		color: #0f766e;
		font-family: var(--mono);
		font-size: 10.5px;
		font-weight: 700;
		letter-spacing: 0.1em;
		text-transform: uppercase;
	}
	.banner-body h2 {
		margin: 0 0 0.35rem;
		color: var(--text-primary);
		font-size: 17px;
		font-weight: 600;
		letter-spacing: -0.01em;
	}
	.banner-body p {
		margin: 0 0 0.75rem;
		color: var(--text-muted);
		font-size: 13px;
		line-height: 1.5;
		max-width: 72ch;
	}
	.banner-actions {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
	}
	.btn-primary {
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
		border: 1px solid #0f766e;
		border-radius: 6px;
		background: #0d9488;
		color: #ffffff;
		font-size: 13px;
		font-weight: 600;
		padding: 0.55rem 0.9rem;
		cursor: pointer;
		transition:
			background-color 160ms ease,
			box-shadow 160ms ease,
			transform 160ms var(--ease-out-soft);
	}
	.btn-primary:hover {
		background: #0f766e;
		box-shadow: 0 10px 20px -10px rgba(15, 118, 110, 0.7);
		transform: translateY(-1px);
	}
	.btn-secondary {
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
		border: 1px solid #cbd5e1;
		border-radius: 6px;
		background: #ffffff;
		color: #1e293b;
		font-size: 13px;
		font-weight: 600;
		padding: 0.55rem 0.9rem;
		cursor: pointer;
		transition: background-color 120ms ease;
	}
	.btn-secondary:hover {
		background: #f1f5f9;
	}
	.steps {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(min(100%, 220px), 1fr));
		gap: 0.75rem;
		margin-bottom: 1rem;
	}
	.step {
		border: 1px solid rgba(203, 213, 225, 0.8);
		border-radius: 6px;
		background: var(--bg-surface);
		padding: 0.75rem 0.85rem;
	}
	.step-no {
		display: inline-block;
		margin-bottom: 0.25rem;
		color: #0d9488;
		font-family: var(--mono);
		font-size: 11px;
		font-weight: 700;
		letter-spacing: 0.08em;
	}
	.step h3 {
		margin: 0 0 0.2rem;
		font-size: 13px;
		font-weight: 600;
	}
	.step p {
		margin: 0;
		color: var(--text-muted);
		font-size: 12px;
		line-height: 1.4;
	}
	@media (max-width: 768px) {
		.banner-actions {
			flex-direction: column;
		}
		.btn-primary,
		.btn-secondary {
			width: 100%;
			justify-content: center;
			min-height: 44px;
		}
	}
</style>
