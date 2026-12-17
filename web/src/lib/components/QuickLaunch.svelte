<script lang="ts">
	// Quick launch: one pill per published preset. A federated preset shows its
	// real database/schema/table counts from the batch-shape metadata.
	import type { Preset } from '#lib/types/catalog';
	import { presetFacts, type FederatedPreset } from '#lib/catalog/presets';
	import Panel from './Panel.svelte';

	let { presets, onLaunchPreset }: { presets: Preset[]; onLaunchPreset: (name: string) => void } = $props();

	const presetCopy: Record<string, string> = {
		ecommerce: '5M orders · multi-table JOIN & filter latency',
		pg_enrollment_oltp: '480M enrollments · selective join & index projection',
		pg_point_lookup: '500M orders · primary-key point lookup',
		mysql_inventory_innodb: '750M order lines · InnoDB secondary lookup',
		duckdb_event_warehouse: '1.9B fact rows · star-schema aggregate & zone maps',
		sqlite_sensor_log: '900M readings · write-heavy telemetry',
		tsql_orders_year: '1.8B orders · non-SARGable date filter',
		pg_antipattern_rewrites: '10-table schema · 4 antipattern queries · rewrite verdicts',
		pg_enterprise_multi_query: '10-table schema · 12-query batch · top-K PlanSummary',
		duckdb_20db_800tables: '20 DBs · 800 tables · 12-query cross-DB batch',
		warehouse: '3-DB federation · Postgres OLTP + DuckDB warehouse + Parquet lake'
	};

	// What the Wasm classifier is expected to report for each preset's query.
	const presetOutcome: Record<string, string> = {
		ecommerce: 'MISSING INDEX',
		pg_enrollment_oltp: 'MISSING INDEX',
		pg_point_lookup: 'NONE',
		mysql_inventory_innodb: 'MISSING INDEX',
		duckdb_event_warehouse: 'FULL SCAN OK',
		sqlite_sensor_log: 'WRITE AMPLIFICATION',
		tsql_orders_year: 'NON-SARGABLE',
		pg_antipattern_rewrites: 'CORRELATED SUBQUERY · REDUNDANT JOIN · REPEATED SCAN · UNGUARDED UPSERT',
		pg_enterprise_multi_query: 'MIXED · JOIN / POINT / SCAN',
		duckdb_20db_800tables: 'REDUNDANT · MISSING INDEX · NON-SARGABLE',
		warehouse: 'MISSING INDEX'
	};

	// Badge override for presets whose shape is not a database count.
	const presetBadge: Record<string, string> = {
		pg_antipattern_rewrites: 'REWRITE · POSTGRES'
	};
</script>

<Panel as="article" title="Quick launch" tag="load catalog preset -> workbench">
	<div class="preset-buttons">
		{#each presets as preset (preset.name)}
			{@const facts = presetFacts(preset as FederatedPreset)}
			<button class="preset" onclick={() => onLaunchPreset(preset.name)}>
				<span class="preset-top">
					<span class="preset-name">{preset.display_name ?? preset.name}</span>
					<span class="badge">[{presetBadge[preset.name] ?? facts.badge}]</span>
				</span>
				<span class="preset-outcome" title="Expected outcome for this preset's example query">
					EXPECTED · {presetOutcome[preset.name] ?? 'MIXED'}
				</span>
				<span class="preset-blurb">
					{presetCopy[preset.name] ?? `${facts.tableCount} tables · ${facts.databaseNames.join(', ')}`}
				</span>
				<span class="preset-facts">{facts.summary}</span>
				<span class="preset-cta">load catalog preset -&gt; workbench</span>
			</button>
		{/each}
	</div>
</Panel>

<style>
	.preset-buttons {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(16rem, 1fr));
		gap: 0.5rem;
	}
	.preset {
		display: grid;
		gap: 0.2rem;
		align-content: start;
		text-align: left;
		padding: 0.6rem 0.8rem;
		transition:
			border-color 120ms ease,
			box-shadow 120ms ease;
	}
	.preset:hover {
		border-color: #0d9488;
		box-shadow: var(--shadow-panel);
	}
	.preset-top {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		align-items: start;
		gap: 0.5rem;
	}
	.preset-name {
		min-width: 0;
		overflow-wrap: anywhere;
		font-weight: 600;
		font-size: 13px;
	}
	.badge {
		justify-self: end;
		color: #0f766e;
		font-family: var(--mono);
		font-size: 9.5px;
		letter-spacing: 0.03em;
		white-space: nowrap;
	}
	.preset-blurb {
		color: var(--text-muted);
		font-size: 11.5px;
		line-height: 1.3;
	}
	.preset-outcome {
		color: #475569;
		font-family: var(--mono);
		font-size: 9.5px;
		letter-spacing: 0.04em;
	}
	.preset-facts {
		color: var(--text-primary);
		font-family: var(--mono);
		font-size: 10.5px;
		overflow-wrap: anywhere;
	}
	.preset-cta {
		color: var(--text-muted);
		font-family: var(--mono);
		font-size: 10px;
	}
	@media (max-width: 768px) {
		.preset {
			min-height: 44px;
		}
	}
</style>
