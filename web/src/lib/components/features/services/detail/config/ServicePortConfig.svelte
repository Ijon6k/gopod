<script lang="ts">
	import type { Service } from '$lib/types';
	import { Field, Input, Select } from '$lib/components/ui';
	import { LayerCard } from 'kumo-svelte';
	import { Info } from 'phosphor-svelte';

	interface Props {
		service: Service;
		containerPort: string;
		hostPort: string;
		hostIp: string;
	}

	let {
		service,
		containerPort = $bindable(),
		hostPort = $bindable(),
		hostIp = $bindable()
	}: Props = $props();

	const bindAddressOptions = [
		{ value: '0.0.0.0', label: '0.0.0.0 (all interfaces)' },
		{ value: '127.0.0.1', label: '127.0.0.1 (localhost only)' }
	];
</script>

<LayerCard class="w-full overflow-hidden p-0">
	<LayerCard.Secondary
		class="flex flex-wrap items-center justify-between gap-2 border-b border-kumo-hairline px-5 py-3.5"
	>
		<div class="flex flex-col gap-0.5">
			<h3 class="m-0 text-sm font-semibold text-kumo-default">Ports &amp; networking</h3>
			<p class="m-0 text-xs text-kumo-subtle">
				Internal listening port and optional host port forwarding.
			</p>
		</div>
	</LayerCard.Secondary>

	<LayerCard.Primary class="flex flex-col gap-4 p-5">
		<div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
			<Field label="Container port">
				<Input
					id="internal-port"
					bind:value={containerPort}
					placeholder="3000"
					class="w-full text-[13px] tabular-nums"
				/>
			</Field>

			<Field label="Published host port">
				<Input
					id="host-port"
					bind:value={hostPort}
					placeholder="8080"
					class="w-full text-[13px] tabular-nums"
				/>
			</Field>

			<Select
				label="Bind address"
				required={true}
				value={hostIp}
				onValueChange={(v: unknown) => {
					if (v === '0.0.0.0' || v === '127.0.0.1') hostIp = v;
				}}
				options={bindAddressOptions}
				size="base"
			/>
		</div>

		<div class="flex items-center gap-2 text-xs text-kumo-subtle">
			<Info size={14} class="shrink-0 text-[var(--accent)]" />
			<span>
				Internal traffic on <strong>gopod-net</strong> reaches this service at
				<code class="text-kumo-default">http://{service.name}:{containerPort || '80'}</code>
				without publishing a host port.
			</span>
		</div>
	</LayerCard.Primary>
</LayerCard>
