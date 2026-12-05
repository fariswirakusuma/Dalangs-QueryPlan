<script lang="ts">
	// Presentation only: the session builds the files, this menu downloads one
	// zip, three separate files, or a single file. No cost math, no credentials.
	import { archiveFiles, downloadFiles, downloadZip, type ExportFile } from '#lib/export/bundle';

	let {
		onExport,
		onExportSchema,
		schemaAvailable = true,
		disabled = false
	}: {
		onExport: () => ExportFile[] | null;
		onExportSchema?: () => ExportFile | null;
		schemaAvailable?: boolean;
		disabled?: boolean;
	} = $props();

	let open = $state(false);
	let root = $state<HTMLDivElement>();
	let trigger = $state<HTMLButtonElement>();
	let menu = $state<HTMLDivElement>();

	const FILE_NAMES = ['migration_up.sql', 'migration_down.sql', 'audit_receipt.json'];

	function close(): void {
		open = false;
		trigger?.focus();
	}

	function bundle(): void {
		open = false;
		const files = onExport();
		if (files) downloadZip(archiveFiles(files, onExportSchema?.() ?? null));
	}

	function separate(): void {
		open = false;
		const files = onExport();
		if (files) downloadFiles(files);
	}

	function single(name: string): void {
		open = false;
		const file = onExport()?.find((entry) => entry.name === name);
		if (file) downloadFiles([file]);
	}

	function schema(): void {
		open = false;
		const file = onExportSchema?.() ?? null;
		if (file) downloadFiles([file]);
	}

	$effect(() => {
		if (!open) return;
		menu?.focus();
		const onPointer = (event: PointerEvent) => {
			if (root && !root.contains(event.target as Node)) open = false;
		};
		const onKey = (event: KeyboardEvent) => {
			if (event.key === 'Escape') close();
		};
		document.addEventListener('pointerdown', onPointer);
		document.addEventListener('keydown', onKey);
		return () => {
			document.removeEventListener('pointerdown', onPointer);
			document.removeEventListener('keydown', onKey);
		};
	});
</script>

<div class="export-menu" bind:this={root}>
	<button
		bind:this={trigger}
		type="button"
		class="export"
		aria-haspopup="menu"
		aria-expanded={open}
		onclick={() => (open = !open)}
		{disabled}
		title={disabled ? 'Compute a plan first; the bundle is built from it.' : 'Bundle, separate files, or a single migration/audit file'}
	>
		<span class="glyph" aria-hidden="true">⤓</span>
		Export SQL &amp; Audit Bundle
		<span class="chevron" aria-hidden="true">▾</span>
	</button>

	{#if open}
		<div class="menu" role="menu" aria-label="Export options" tabindex="-1" bind:this={menu}>
			<button type="button" role="menuitem" class="item default" onclick={bundle}>
				<strong>Bundle (.zip)</strong>
				<span>one download · recommended</span>
			</button>
			<button type="button" role="menuitem" class="item" onclick={separate}>
				<strong>Separate files</strong>
				<span>three downloads, browser may block</span>
			</button>
			<div class="sep" role="separator"></div>
			{#each FILE_NAMES as name (name)}
				<button type="button" role="menuitem" class="item" onclick={() => single(name)}>
					<strong>{name}</strong>
				</button>
			{/each}
			<div class="sep" role="separator"></div>
			<button
				type="button"
				role="menuitem"
				class="item"
				onclick={schema}
				disabled={!onExportSchema || !schemaAvailable}
			>
				<strong>schema.sql</strong>
				<span>DDL of the active catalog</span>
			</button>
		</div>
	{/if}
</div>

<style>
	.export-menu {
		position: relative;
		display: inline-flex;
	}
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
	.chevron {
		font-size: 10px;
		line-height: 1;
	}
	.menu {
		position: absolute;
		top: calc(100% + 4px);
		right: 0;
		z-index: 30;
		display: grid;
		min-width: 230px;
		border: 1px solid var(--border-strong);
		border-radius: 8px;
		background: var(--bg-surface);
		padding: 0.3rem;
		box-shadow: 0 12px 32px rgba(17, 24, 39, 0.14);
		outline: none;
	}
	.item {
		display: grid;
		gap: 0.1rem;
		border: 0;
		border-radius: 6px;
		background: transparent;
		box-shadow: none;
		padding: 0.4rem 0.5rem;
		color: var(--text-primary);
		font: inherit;
		font-size: 12.5px;
		text-align: left;
		cursor: pointer;
	}
	.item strong {
		font-weight: 600;
	}
	.item span {
		color: var(--text-muted);
		font-size: 11px;
	}
	.item:hover:not(:disabled),
	.item:focus-visible {
		background: var(--bg-subtle);
	}
	.item.default strong {
		color: #0f766e;
	}
	.item:disabled {
		opacity: 0.5;
		cursor: not-allowed;
	}
	.sep {
		height: 1px;
		margin: 0.25rem 0.3rem;
		background: var(--border-crisp);
	}
</style>
