<script lang="ts">
	import { onMount } from 'svelte';
	import type { Service, Container } from '$lib/types';
	import {
		Button,
		ConfirmDialog,
		DataTable,
		RowActionsMenu,
		StatusBadge,
		useKumoToastManager
	} from '$lib/components/ui';
	import { dataStore } from '$lib/stores/data.svelte';
	import { RuntimeRowActions } from '$lib/components/features/runtime/runtime-actions.svelte';
	import { isGopodManaged, parsePorts } from '$lib/components/features/runtime/runtime-helpers';
	import ManagedBadge from '$lib/components/features/runtime/ManagedBadge.svelte';
	import ContainerLogsModal from '$lib/components/features/runtime/ContainerLogsModal.svelte';
	import ContainerTerminalModal from '$lib/components/features/runtime/ContainerTerminalModal.svelte';
	import { api } from '$lib/api';
	import { formatTimeAgo } from '$lib/utils/format';
	import { errorToastOptions } from '$lib/utils/toast';
	import { ArrowsClockwise, Broom, Cube } from 'phosphor-svelte';

	interface Props {
		service: Service;
	}

	let { service }: Props = $props();

	const toast = useKumoToastManager();
	const actions = new RuntimeRowActions(toast);

	let isRefreshing = $state(false);
	let isPruningStopped = $state(false);
	let logsContainer = $state<Container | null>(null);
	let terminalContainer = $state<Container | null>(null);

	function belongsToService(c: Container, svc: Service): boolean {
		const id = svc.id;
		if (!id) return false;
		if (c.serviceId === id) return true;
		const labels = c.labels ?? {};
		if (labels['io.gopod.service'] === id || labels['gopod.service'] === id) return true;
		if (labels['com.docker.compose.project'] === id) return true;
		if (labels['com.docker.compose.project'] === svc.name && svc.projectId === c.projectId) {
			return true;
		}
		if (c.name === id || c.name === `systemd-${id}`) return true;
		if (c.name.startsWith(`${id}_`) || c.name.startsWith(`${id}-`)) return true;
		if (svc.type === 'pod' && svc.podId && c.podId === svc.podId) {
			return true;
		}
		return false;
	}

	onMount(() => {
		void dataStore.fetchLiveStats();
	});

	let serviceContainers = $derived.by(() => {
		const seen = new Set<string>();
		const out: Container[] = [];
		for (const c of dataStore.containers) {
			if (seen.has(c.id)) continue;
			if (belongsToService(c, service)) {
				seen.add(c.id);
				out.push(c);
			}
		}
		return out.sort((a, b) => {
			const aRun = a.status === 'running' ? 0 : 1;
			const bRun = b.status === 'running' ? 0 : 1;
			if (aRun !== bRun) return aRun - bRun;
			return a.name.localeCompare(b.name);
		});
	});

	let runningCount = $derived(serviceContainers.filter((c) => c.status === 'running').length);
	let stoppedContainers = $derived(serviceContainers.filter((c) => c.status !== 'running'));

	async function handlePruneStopped() {
		if (stoppedContainers.length === 0 || isPruningStopped) return;
		isPruningStopped = true;
		let removed = 0;
		try {
			for (const c of stoppedContainers) {
				await api.runtime.containers.delete(c.id);
				removed++;
			}
			await dataStore.fetchRuntimeData();
			toast.add({
				title: 'Stopped containers removed',
				description: `Removed ${removed} stopped ${removed === 1 ? 'container' : 'containers'} for this service.`,
				variant: 'default'
			});
		} catch (err) {
			console.error('Failed to prune stopped service containers:', err);
			toast.add(
				errorToastOptions(
					'Prune failed',
					'Some stopped containers could not be removed — try refreshing.'
				)
			);
		} finally {
			isPruningStopped = false;
		}
	}

	async function handleRefresh() {
		isRefreshing = true;
		try {
			await dataStore.fetchRuntimeData();
		} catch {
			// ignore refresh errors; store keeps last known state
		} finally {
			isRefreshing = false;
		}
	}
</script>

<div class="flex flex-col gap-4">
	<!-- Summary Bar -->
	<div class="flex flex-wrap items-center justify-between gap-3">
		<div class="flex items-center gap-2 text-xs text-[var(--text-secondary)]">
			<Cube size={15} class="text-[var(--accent)]" />
			<span class="font-medium text-[var(--text-primary)]">
				{runningCount} running
			</span>
			<span class="text-[var(--text-muted)]">·</span>
			<span>
				{serviceContainers.length}
				{serviceContainers.length === 1 ? 'container' : 'containers'} in this service
			</span>
		</div>

		<div class="flex items-center gap-2">
			{#if stoppedContainers.length > 0}
				<Button
					variant="secondary"
					size="sm"
					onclick={handlePruneStopped}
					disabled={isPruningStopped}
				>
					<Broom size={13} class={isPruningStopped ? 'animate-spin' : ''} />
					<span>
						{isPruningStopped ? 'Pruning...' : `Prune stopped (${stoppedContainers.length})`}
					</span>
				</Button>
			{/if}

			<Button variant="secondary" size="sm" onclick={handleRefresh} disabled={isRefreshing}>
				<ArrowsClockwise size={13} class={isRefreshing ? 'animate-spin' : ''} />
				<span>Refresh</span>
			</Button>
		</div>
	</div>

	{#if serviceContainers.length === 0}
		<div
			class="flex flex-col items-center justify-center gap-2 rounded-[var(--radius-card)] border border-dashed border-[var(--border)] bg-[var(--bg-surface)] px-6 py-14 text-center"
		>
			<Cube size={28} class="text-[var(--text-muted)]" />
			<p class="m-0 text-sm font-medium text-[var(--text-primary)]">No containers found</p>
			<p class="m-0 max-w-md text-xs text-[var(--text-tertiary)]">
				Deploy this service to spin up its containers. Multi-container stacks and pods list every
				member container here.
			</p>
		</div>
	{:else}
		<DataTable
			columns={[
				{ key: 'name', label: 'Name', render: containerName },
				{ key: 'image', label: 'Image', mono: true },
				{ key: 'status', label: 'Status', render: containerStatus },
				{ key: 'ports', label: 'Ports', render: containerPorts },
				{ key: 'startedAt', label: 'Started', render: startedCell }
			]}
			rows={serviceContainers}
			keyExtractor={(c) => c.id}
			pageSize={20}
			itemName="containers"
			stickyActions={true}
			actions={containerActions}
		/>
	{/if}
</div>

{#snippet containerName(row: Container)}
	<div class="flex items-center gap-1.5">
		<span class="text-[13px] font-medium text-[var(--text-primary)]">{row.name}</span>
		{#if isGopodManaged(row.labels)}
			<ManagedBadge />
		{/if}
	</div>
{/snippet}

{#snippet containerStatus(row: Container)}
	<StatusBadge status={row.status} size="md" />
{/snippet}

{#snippet containerPorts(row: Container)}
	{@const portList = parsePorts(row.ports)}
	{#if portList.length > 0}
		<div class="flex flex-col gap-0.5 py-0.5">
			{#each portList as port (port)}
				<span
					class="text-[13px] leading-tight font-[var(--font-mono)] whitespace-nowrap text-[var(--text-primary)]"
				>
					{port}
				</span>
			{/each}
		</div>
	{:else}
		<span class="text-[13px] text-[var(--text-tertiary)]">—</span>
	{/if}
{/snippet}

{#snippet startedCell(row: Container)}
	{#if row.startedAt}
		<span
			class="text-[13px] font-[var(--font-mono)] whitespace-nowrap text-[var(--text-secondary)]"
			title={row.startedAt}
		>
			{formatTimeAgo(row.startedAt)}
		</span>
	{:else}
		<span class="text-[13px] text-[var(--text-tertiary)]">—</span>
	{/if}
{/snippet}

{#snippet containerActions(row: Container)}
	<RowActionsMenu
		itemName={row.name}
		busy={actions.isBusy('containers', row.id)}
		actions={[
			{
				label: 'Logs',
				onselect: () => (logsContainer = row)
			},
			{
				label: 'Terminal',
				disabled: row.status !== 'running',
				onselect: () => (terminalContainer = row)
			},
			{
				label: 'Start',
				disabled: row.status === 'running',
				onselect: () =>
					actions.run(
						'containers',
						row.id,
						'Container started',
						`${row.name} is now running.`,
						() => dataStore.startContainer(row.id)
					)
			},
			{
				label: 'Stop',
				disabled: row.status === 'stopped',
				onselect: () =>
					actions.run(
						'containers',
						row.id,
						'Container stopped',
						`${row.name} is now stopped.`,
						() => dataStore.stopContainer(row.id)
					)
			},
			{
				label: 'Restart',
				onselect: () =>
					actions.run('containers', row.id, 'Container restarted', `${row.name} restarted.`, () =>
						dataStore.restartContainer(row.id)
					)
			},
			{
				label: 'Delete',
				danger: true,
				onselect: () =>
					actions.requestDeleteConfirm({
						kind: 'container',
						name: row.name,
						managed: isGopodManaged(row.labels),
						project: row.projectName,
						service: row.serviceName,
						running: row.status === 'running',
						tab: 'containers',
						rowKey: row.id,
						op: () => dataStore.deleteContainer(row.id, row.status === 'running')
					})
			}
		]}
	/>
{/snippet}

{#if logsContainer}
	<ContainerLogsModal container={logsContainer} onclose={() => (logsContainer = null)} />
{/if}

{#if terminalContainer}
	<ContainerTerminalModal
		container={terminalContainer}
		onclose={() => (terminalContainer = null)}
	/>
{/if}

<ConfirmDialog
	open={actions.requestedConfirm !== null}
	title={actions.requestedConfirm?.title ?? ''}
	description={actions.requestedConfirm?.description}
	matchValue={actions.requestedConfirm?.matchValue}
	matchLabel={actions.requestedConfirm?.matchLabel}
	confirmText="Delete"
	variant="danger"
	oncancel={() => actions.cancelConfirm()}
	onconfirm={async () => {
		const req = actions.requestedConfirm;
		if (!req) return;
		actions.cancelConfirm();
		await req.run();
	}}
/>
