<script lang="ts">
	// Overview tab: the workbench snapshot and launchpad, then the raw
	// contract/runtime state, then the preset quick launch.
	import type { PlaygroundSession } from '#lib/agents/session.svelte';
	import Launchpad from './Launchpad.svelte';
	import QuickLaunch from './QuickLaunch.svelte';
	import RuntimeCards from './RuntimeCards.svelte';

	let {
		session,
		onOpenWorkbench,
		onRunDemo,
		onOpenTelemetry,
		onLaunchPreset
	}: {
		session: PlaygroundSession;
		onOpenWorkbench: () => void;
		onRunDemo: () => void;
		onOpenTelemetry: () => void;
		onLaunchPreset: (name: string) => void;
	} = $props();
</script>

<Launchpad {session} {onOpenWorkbench} {onRunDemo} />
<RuntimeCards {session} {onOpenTelemetry} />
<div class="quick-launch">
	<QuickLaunch presets={session.presets} {onLaunchPreset} />
</div>

<style>
	.quick-launch {
		margin-top: 1rem;
	}
</style>
