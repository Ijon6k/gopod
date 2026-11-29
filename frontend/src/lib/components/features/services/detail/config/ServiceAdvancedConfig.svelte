<script lang="ts">
	import { SectionCard, Select, Tabs } from '$lib/components/ui';
	import { dataStore } from '$lib/data';

	interface Props {
		showAdvanced: boolean;
		runtimeTarget: 'standalone' | 'pod' | 'quadlet';
		podName: string;
	}

	let {
		showAdvanced = $bindable(),
		runtimeTarget = $bindable(),
		podName = $bindable()
	}: Props = $props();

	const modeTabs = [
		{ id: 'standalone', label: 'Standalone container' },
		{ id: 'pod', label: 'Podman pod' },
		{ id: 'quadlet', label: 'Systemd Quadlet' }
	];
</script>

<SectionCard
	title="Runtime execution mode"
	description="Choose whether this service runs standalone, inside a Podman pod, or as a systemd Quadlet."
	collapsible={true}
	bind:open={showAdvanced}
>
	<div class="flex flex-col gap-4">
		<div class="flex flex-wrap items-center justify-between gap-3">
			<Tabs tabs={modeTabs} bind:active={runtimeTarget} variant="segmented" size="sm" />
			<span class="text-xs text-kumo-subtle">
				Resource quotas &amp; mounts live in the Advanced tab.
			</span>
		</div>

		{#if runtimeTarget === 'pod'}
			<div class="max-w-xs">
				<Select
					label="Target pod"
					required={true}
					value={podName}
					onValueChange={(v: unknown) => {
						if (typeof v === 'string') podName = v;
					}}
					options={dataStore.pods.map((p) => ({ value: p.name, label: p.name }))}
					size="base"
				/>
			</div>
		{/if}
	</div>
</SectionCard>
