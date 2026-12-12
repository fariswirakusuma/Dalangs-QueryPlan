<script lang="ts">
	// Telemetry & audit: the contract-declared Wasm metrics, the sly_data field
	// policy, and every consent decision this tab has taken.
	import { BYOK_LABEL, ROUTER_LABEL } from '#lib/agents/inference';
	import { formatDuration } from '#lib/format';
	import { checkSummary, interopChecks } from '#lib/telemetry/interopChecks';
	import type { PlaygroundSession } from '#lib/agents/session.svelte';
	import Panel from './Panel.svelte';
	import TelemetryPanel from './TelemetryPanel.svelte';

	let { session }: { session: PlaygroundSession } = $props();

	const routerLabel = $derived(
		session.inferenceTarget === 'byok'
			? BYOK_LABEL
			: session.inferenceTarget === 'router'
				? session.inference.routerIsDefault
					? ROUTER_LABEL
					: 'Custom router endpoint'
				: 'No credential · deterministic'
	);

	// Status comes from values this session emitted: an unobserved check stays
	// 'unknown' instead of being promoted to a pass.
	const checks = $derived(
		interopChecks({
			contractProblems: session.contractChecks,
			networkLoaded: session.network !== null,
			wasmExecMs: session.metric('wasm_exec_duration_ms'),
			consentDecisions: session.consentLog.map(({ kind, decision }) => ({ kind, decision })),
			peerOutcome: session.peerResult?.outcome,
			slyDataFilteredCount: session.metric('sly_data_filtered_fields_count'),
			operationOutcome: session.metric('operation_outcome_status'),
			resolvedModel: session.resolvedModel,
			inferenceTarget: session.inferenceTarget,
			agentInvocations: session.metric('total_agent_invocations'),
			delegationDepth: session.metric('delegation_depth')
		})
	);

	// The 7 checks do not include MCP, so the fact is shown beside them instead
	// of promoting an unrelated check to pass. Unknown until a decision exists.
	const mcpConsent = $derived(session.consentLog.find((entry) => entry.kind.startsWith('mcp_')));

	// The metric is milliseconds; the audit line reads like every other duration.
	const consentWait = $derived.by(() => {
		const value = session.metric('user_consent_wait_ms');
		return typeof value === 'number' ? formatDuration(value) : (value ?? '—');
	});

	function localTime(iso: string): string {
		const date = new Date(iso);
		return Number.isNaN(date.getTime()) ? '—' : date.toLocaleTimeString('en-GB', { hour12: false });
	}
</script>

<Panel
	as="article"
	title="Active inference & agent models"
	info="The router the browser called, the concrete model the proxy resolved, and the model each agent actually used."
>
	<dl class="inference">
		<div><dt>Router endpoint</dt><dd><code>{routerLabel}</code></dd></div>
		<div><dt>Mode</dt><dd>{session.inferenceTarget}</dd></div>
		<div><dt>Resolved model</dt><dd><code>{session.resolvedModel || '—'}</code></dd></div>
	</dl>
	<table class="models stack">
		<thead>
			<tr><th>Agent</th><th>Model &amp; mode</th></tr>
		</thead>
		<tbody>
			{#each session.agentNames as agent (agent)}
				<tr>
					<td class="mono" data-label="Agent">{agent}</td>
					<td data-label="Model & mode">{session.agentModels[agent] ?? '—'}</td>
				</tr>
			{/each}
		</tbody>
	</table>
</Panel>

<Panel
	title="Wasm &amp; Batch telemetry"
	tag="declared by telemetry.json · values as emitted"
	info="Metrics emitted by the Go Wasm worker and the browser runtime for this run. LLM Inference includes a turn that ended in a timeout. n/a means the contract declares it but this run did not measure it."
>
	<p class="panel-sub">
		<b>Local (WebAssembly):</b> SQL parse, plan cost, index projection — milliseconds, no network.
		<b>Network (SSE):</b> LLM tokens.
	</p>
	<TelemetryPanel rows={session.rows} unknown={session.unknownMetrics} />
</Panel>

<Panel
	title="MVP interoperability checks"
	tag={checkSummary(checks)}
	info="Each check passes only when this session observed it. Unknown means the session has not exercised that path yet, not that it is broken."
>
	<table class="checks stack">
		<thead>
			<tr><th>check</th><th>status</th><th>observed evidence</th></tr>
		</thead>
		<tbody>
			{#each checks as check (check.id)}
				<tr>
					<td class="check-label" data-label="Check">{check.label}</td>
					<td data-label="Status"><span class="badge {check.status}">{check.status}</span></td>
					<td class="evidence" data-label="Observed evidence">{check.evidence}</td>
				</tr>
			{/each}
		</tbody>
	</table>
	{#if mcpConsent}
		<p class="facts-line">
			MCP consent <code>{mcpConsent.kind}</code> · <code>{mcpConsent.decision}</code> for
			<span class="target">{mcpConsent.target}</span>
		</p>
	{/if}
</Panel>

<div class="audit">
	<Panel
		as="article"
		title="sly_data"
		info="Private context policy: which fields may cross to a peer or upstream. Deny-by-default; local_only never leaves this tab."
	>
		<p class="facts-line">policy <code>{session.network?.sly_data.policy}</code></p>
		<table class="stack">
			<thead>
				<tr><th>field</th><th>scope</th></tr>
			</thead>
			<tbody>
				{#each session.network?.sly_data.fields ?? [] as field (field.name)}
					<tr><td class="mono" data-label="Field">{field.name}</td><td data-label="Scope">{field.scope}</td></tr>
				{/each}
			</tbody>
		</table>
		<p class="facts-line">
			filtered fields this run
			<code>{session.metric('sly_data_filtered_fields_count') ?? '—'}</code>
		</p>
	</Panel>

	<Panel
		as="article"
		title="Consent audit"
		tag={`${session.consentLog.length} decision(s)`}
		info="Every explicit consent decision taken in this tab, newest first, with the target and wait time recorded in telemetry."
	>
		{#if session.consentLog.length === 0}
			<p class="muted small">No consent decision has been taken in this tab.</p>
		{:else}
			<table class="stack">
				<thead>
					<tr><th>at</th><th>kind</th><th>target</th><th>decision</th></tr>
				</thead>
				<tbody>
					{#each session.consentLog as entry, index (index)}
						<tr>
							<td class="mono" data-label="At">{localTime(entry.at)}</td>
							<td class="mono" data-label="Kind">{entry.kind}</td>
							<td class="target" data-label="Target">{entry.target}</td>
							<td class:denied={entry.decision === 'denied'} data-label="Decision">{entry.decision}</td>
						</tr>
					{/each}
				</tbody>
			</table>
		{/if}
		<p class="facts-line">
			last consent decision <code>{session.metric('consent_decision') ?? '—'}</code> · wait
			<code>{consentWait}</code>
		</p>
		<p class="facts-line">
			last outcome <code>{session.metric('operation_outcome_status') ?? '—'}</code>
		</p>
		<p class="facts-line"><b>Contacted origins</b></p>
		{#if session.contactedOrigins.length === 0}
			<p class="muted small">No external origin has been contacted in this tab.</p>
		{:else}
			<table class="stack">
				<thead>
					<tr><th>origin</th><th>contacted for</th><th>count</th></tr>
				</thead>
				<tbody>
					{#each session.contactedOrigins as entry (entry.origin + entry.purpose)}
						<tr>
							<td class="target" data-label="Origin">{entry.origin}</td>
							<td data-label="Contacted for">{entry.purpose}</td>
							<td class="mono" data-label="Count">{entry.count}</td>
						</tr>
					{/each}
				</tbody>
			</table>
		{/if}
	</Panel>
</div>

<style>
	.inference {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
		gap: 0.5rem;
		margin: 0 0 0.75rem;
	}
	.inference div {
		min-width: 0;
		border: 1px solid var(--border-crisp);
		border-radius: 6px;
		background: var(--bg-subtle);
		padding: 0.5rem 0.65rem;
	}
	.inference dt {
		color: #334155;
		font-size: 10.5px;
		font-weight: 700;
		letter-spacing: 0.06em;
		text-transform: uppercase;
	}
	.inference dd {
		margin: 0.2rem 0 0;
		color: #1e293b;
		font-size: 12.5px;
		overflow-wrap: anywhere;
	}
	.models {
		width: 100%;
		border-collapse: collapse;
		font-size: 12.5px;
		color: #1e293b;
	}
	.models th,
	.models td {
		border-bottom: 1px solid var(--border-crisp);
		padding: 0.35rem 0.45rem;
		text-align: left;
	}
	.models th {
		color: #334155;
		font-size: 10.5px;
		letter-spacing: 0.06em;
		text-transform: uppercase;
	}
	.panel-sub {
		margin: 0 0 0.7rem;
		color: #334155;
		font-size: 12.5px;
		line-height: 1.55;
	}
	.audit {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(320px, 1fr));
		gap: 1rem;
		margin-top: 1rem;
		align-items: start;
	}
	table {
		width: 100%;
		border-collapse: collapse;
		font-size: 12px;
	}
	th,
	td {
		border-bottom: 1px solid var(--border-crisp);
		padding: 0.3rem 0.4rem;
		text-align: left;
	}
	th {
		color: var(--text-muted);
		font-size: 10.5px;
		font-weight: 700;
		letter-spacing: 0.07em;
		text-transform: uppercase;
	}
	.mono {
		font-family: var(--mono);
	}
	.target {
		font-family: var(--mono);
		font-size: 11px;
		overflow-wrap: anywhere;
	}
	td.denied {
		color: var(--danger);
	}
	.facts-line {
		margin: 0.6rem 0 0;
		color: var(--text-muted);
		font-size: 12px;
	}
	.facts-line code {
		color: var(--text-primary);
	}
	.muted {
		color: var(--text-muted);
	}
	.small {
		font-size: 12px;
	}
	.checks {
		width: 100%;
		border-collapse: collapse;
		font-size: 12px;
	}
	.check-label {
		white-space: nowrap;
		font-weight: 600;
	}
	.evidence {
		color: var(--text-muted);
		font-size: 11.5px;
		overflow-wrap: anywhere;
	}
	.badge {
		display: inline-block;
		border-radius: 999px;
		padding: 0.1rem 0.45rem;
		font-size: 10.5px;
		font-weight: 700;
		letter-spacing: 0.04em;
		text-transform: uppercase;
	}
	.badge.pass {
		color: #0f766e;
		background: #f0fdfa;
		border: 1px solid #99f6e4;
	}
	.badge.unknown {
		color: #475569;
		background: #f8fafc;
		border: 1px solid var(--border-crisp);
	}
	.badge.fail {
		color: var(--danger);
		background: #fef2f2;
		border: 1px solid #fecaca;
	}

	/* Phones: every table becomes one card per row, so evidence and targets wrap. */
	@media (max-width: 700px) {
		.audit {
			grid-template-columns: minmax(0, 1fr);
		}
		.stack {
			display: block;
		}
		.stack thead {
			display: none;
		}
		.stack tbody {
			display: block;
		}
		.stack tr {
			display: block;
			margin-bottom: 0.6rem;
			border: 1px solid var(--border-crisp);
			border-radius: 6px;
			background: var(--bg-subtle);
			padding: 0.6rem;
		}
		.stack td {
			display: block;
			min-width: 0;
			border: 0;
			padding: 0;
			line-height: 1.45;
		}
		.stack td + td {
			margin-top: 0.4rem;
		}
		.stack td::before {
			content: attr(data-label);
			display: block;
			margin-bottom: 0.15rem;
			color: var(--text-muted);
			font-size: 9.5px;
			font-weight: 700;
			letter-spacing: 0.07em;
			text-transform: uppercase;
		}
		.stack.checks tr {
			display: grid;
			grid-template-columns: minmax(0, 1fr) auto;
			gap: 0.35rem 0.6rem;
		}
		.stack.checks td {
			margin-top: 0;
		}
		.stack.checks td.evidence {
			grid-column: 1 / -1;
		}
		.stack.checks .check-label {
			white-space: normal;
		}
	}
</style>
