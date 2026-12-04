<script lang="ts">
	// Presentation only: the session builds the bundle, this control downloads
	// the three files. No cost math and no credential access happen here.
	import { downloadFiles, type ExportFile } from '#lib/export/bundle';

	let {
		onExport,
		disabled = false
	}: {
		onExport: () => ExportFile[] | null;
		disabled?: boolean;
	} = $props();

	function download() {
		const files = onExport();
		if (files) downloadFiles(files);
	}
</script>

<button
	type="button"
	class="export"
	onclick={download}
	disabled={disabled}
	title={disabled ? 'Compute a plan first; the bundle is built from it.' : 'Download migration_up.sql, migration_down.sql, and audit_receipt.json'}
>
	<span class="glyph" aria-hidden="true">⤓</span>
	Export SQL &amp; Audit Bundle
</button>

<style>
	.export {
		display: inline-flex;
		align-items: center;
		gap: 0.4rem;
		border: 1px solid #0d9488;
		border-radius: 6px;
		background: #ecfdf5;
		padding: 0.4rem 0.7rem;
		color: #0f766e;
		font: inherit;
		font-size: 12px;
		font-weight: 600;
		cursor: pointer;
		white-space: nowrap;
	}
	.export:hover:not(:disabled) {
		background: #ccfbf1;
	}
	.export:disabled {
		border-color: var(--border-crisp);
		background: var(--bg-subtle);
		color: var(--text-muted);
		cursor: not-allowed;
	}
	.glyph {
		font-size: 14px;
		line-height: 1;
	}
</style>
