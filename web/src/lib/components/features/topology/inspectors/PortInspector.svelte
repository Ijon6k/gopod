<script lang="ts">
	import { goto } from '$app/navigation';
	import { Badge } from 'kumo-svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import { CopyButton } from '$lib/components/ui';
	import type { HostPortBinding } from '../layout/host-ports';
	import { Plugs, ArrowRight } from 'phosphor-svelte';
	import type { TopologyNode } from '../types';

	interface Props {
		node: TopologyNode;
	}

	let { node }: Props = $props();

	let isPublic = $derived(node.title.startsWith('0.0.0.0') || !node.title.startsWith('127.'));
	let bindings = $derived<HostPortBinding[]>(
		Array.isArray(node.raw?.bindings) && node.raw.bindings.length > 0 ? node.raw.bindings : []
	);
</script>

<div
	class="flex flex-col gap-2.5 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)] p-3 shadow-2xs"
>
	<div class="flex items-center justify-between text-xs font-semibold text-[var(--text-primary)]">
		<span class="flex items-center gap-1.5">
			<Plugs
				size={14}
				class={isPublic ? 'text-[var(--status-amber)]' : 'text-[var(--status-blue)]'}
			/>
			<span>Host Port Mapping</span>
		</span>
		<Badge variant={isPublic ? 'warning' : 'info'} size="sm">
			{isPublic ? '0.0.0.0 WAN Exposed' : '127.0.0.1 Loopback'}
		</Badge>
	</div>

	{#if bindings.length > 0}
		<div class="flex flex-col gap-1.5">
			{#each bindings as b (`${b.hostIp}:${b.hostPort}/${b.protocol}`)}
				<div
					class="flex items-center justify-between rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-2"
				>
					<div class="flex min-w-0 items-center gap-2 font-mono text-xs">
						<span class="font-semibold text-[var(--text-primary)]">{b.hostIp}:{b.hostPort}</span>
						<span class="text-[var(--text-tertiary)]">→</span>
						<span class="text-[var(--accent)]">:{b.containerPort}/{b.protocol}</span>
					</div>
					<CopyButton text={`${b.hostIp}:${b.hostPort}`} size={13} />
				</div>
			{/each}
		</div>
	{:else}
		<div
			class="flex items-center justify-between rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-2"
		>
			<span class="font-mono text-xs font-semibold text-[var(--text-primary)]">{node.title}</span>
			<CopyButton text={node.title} size={13} />
		</div>
	{/if}

	{#if node.raw?.targetContainerName}
		<div class="text-[11px] text-[var(--text-tertiary)]">
			Target container:
			<code class="font-mono text-[var(--text-secondary)]">{node.raw.targetContainerName}</code>
		</div>
	{/if}

	<div class="text-xs leading-relaxed text-[var(--text-secondary)]">
		{#if isPublic}
			Directly published to host interface. Traffic connects straight to container, bypassing Caddy
			reverse proxy.
		{:else}
			Bound to host loopback interface only. Secure from WAN; accessible via localhost or SSH port
			forwarding.
		{/if}
	</div>
</div>

{#if node.projectId && node.serviceId}
	<div class="mt-2">
		<Button
			variant="primary"
			size="sm"
			class="w-full justify-center"
			onclick={() => goto(`/projects/${node.projectId}/services/${node.serviceId}`)}
		>
			<span>Inspect Target Service</span>
			<ArrowRight size={13} />
		</Button>
	</div>
{/if}
