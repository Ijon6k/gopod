<script lang="ts">
	import { Button, StatusBadge, DataTable, MountPath, RowActionsMenu } from '$lib/components/ui';
	import ManagedBadge from './ManagedBadge.svelte';
	import RuntimeFilterBar from './RuntimeFilterBar.svelte';
	import { dataStore } from '$lib/stores/data.svelte';
	import type { RuntimeRowActions } from './runtime-actions.svelte';
	import {
		filterAndSortContainers,
		isGopodManaged,
		parsePorts,
		type SortDir
	} from './runtime-helpers';
	import { formatTimeAgo } from '$lib/utils/format';
	import type { Container } from '$lib/types';

	interface Props {
		rows: Container[];
		loading?: boolean;
		actions: RuntimeRowActions;
		onViewLogs: (container: Container) => void;
		onOpenTerminal: (container: Container) => void;
	}

	let { rows, loading = false, actions, onViewLogs, onOpenTerminal }: Props = $props();

	let search = $state('');
	let filterValue = $state('all');
	let sortValue = $state('name');
	let sortDir = $state<SortDir>('asc');

	let filteredRows = $derived(
		filterAndSortContainers(rows, search, filterValue, sortValue, sortDir)
	);

	function resetFilters() {
		search = '';
		filterValue = 'all';
	}
</script>

{#snippet managedName(name: string, labels?: Record<string, string> | null)}
	<div class="flex items-center gap-1.5">
		<span>{name}</span>
		{#if isGopodManaged(labels)}
			<ManagedBadge />
		{/if}
	</div>
{/snippet}

<RuntimeFilterBar
	bind:search
	searchPlaceholder="Search name, image, ID, service..."
	bind:filterValue
	filterOptions={[
		{ label: 'All statuses', value: 'all' },
		{ label: 'Running', value: 'running' },
		{ label: 'Stopped', value: 'stopped' },
		{ label: 'Managed', value: 'managed' },
		{ label: 'External', value: 'external' }
	]}
	bind:sortValue
	sortOptions={[
		{ label: 'Sort: Name', value: 'name' },
		{ label: 'Sort: Status', value: 'status' },
		{ label: 'Sort: Created', value: 'created' },
		{ label: 'Sort: Service', value: 'service' }
	]}
	bind:sortDir
	totalCount={rows.length}
	filteredCount={filteredRows.length}
	onReset={resetFilters}
/>

{#if !loading && rows.length > 0 && filteredRows.length === 0}
	<div
		class="flex flex-col items-center gap-2 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)] p-8 text-center"
	>
		<p class="m-0 text-[13px] text-[var(--text-secondary)]">
			No containers match the current search or filter.
		</p>
		<Button variant="secondary" size="sm" onclick={resetFilters}>Clear filters</Button>
	</div>
{:else}
	<DataTable
		columns={[
			{ key: 'name', label: 'Name', render: containerName },
			{ key: 'projectName', label: 'Project' },
			{ key: 'serviceName', label: 'Service' },
			{ key: 'image', label: 'Image', mono: true },
			{ key: 'status', label: 'Status', render: containerStatus },
			{ key: 'ports', label: 'Ports', render: containerPorts },
			{ key: 'startedAt', label: 'Started', render: startedCell }
		]}
		rows={filteredRows}
		keyExtractor={(c) => c.id}
		pageSize={10}
		itemName="containers"
		{loading}
		stickyActions={true}
		actions={containerActions}
	/>
{/if}

{#snippet containerName(row: Container)}
	{@render managedName(row.name, row.labels)}
{/snippet}

{#snippet containerStatus(row: Container)}
	<StatusBadge status={row.status} size="md" />
{/snippet}

{#snippet containerPorts(row: Container)}
	{@const portList = parsePorts(row.ports)}
	{#if portList.length > 0}
		<div class="flex flex-col gap-1 py-0.5">
			{#each portList as port (port)}
				<span
					class="text-base leading-tight font-[var(--font-mono)] whitespace-nowrap text-[var(--text-primary)]"
				>
					{port}
				</span>
			{/each}
		</div>
	{:else}
		<span class="text-base text-[var(--text-tertiary)]">—</span>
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
				onselect: () => onViewLogs(row)
			},
			{
				label: 'Terminal',
				disabled: row.status !== 'running',
				onselect: () => onOpenTerminal(row)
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
