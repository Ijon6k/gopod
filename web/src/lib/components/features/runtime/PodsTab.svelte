<script lang="ts">
	import { Button, StatusBadge, DataTable, RowActionsMenu } from '$lib/components/ui';
	import ManagedBadge from './ManagedBadge.svelte';
	import RuntimeFilterBar from './RuntimeFilterBar.svelte';
	import { dataStore } from '$lib/stores/data.svelte';
	import type { RuntimeRowActions } from './runtime-actions.svelte';
	import { filterAndSortPods, isGopodManaged, type SortDir } from './runtime-helpers';
	import type { Pod } from '$lib/types';

	interface Props {
		rows: Pod[];
		loading?: boolean;
		actions: RuntimeRowActions;
	}

	let { rows, loading = false, actions }: Props = $props();

	let search = $state('');
	let filterValue = $state('all');
	let sortValue = $state('name');
	let sortDir = $state<SortDir>('asc');

	let filteredRows = $derived(filterAndSortPods(rows, search, filterValue, sortValue, sortDir));

	function resetFilters() {
		search = '';
		filterValue = 'all';
	}
</script>

<RuntimeFilterBar
	bind:search
	searchPlaceholder="Search pod name or ID..."
	bind:filterValue
	filterOptions={[
		{ label: 'All statuses', value: 'all' },
		{ label: 'Running', value: 'running' },
		{ label: 'Degraded', value: 'degraded' },
		{ label: 'Stopped', value: 'stopped' },
		{ label: 'Managed', value: 'managed' }
	]}
	bind:sortValue
	sortOptions={[
		{ label: 'Sort: Name', value: 'name' },
		{ label: 'Sort: Status', value: 'status' },
		{ label: 'Sort: Containers', value: 'containers' }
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
			No pods match the current search or filter.
		</p>
		<Button variant="secondary" size="sm" onclick={resetFilters}>Clear filters</Button>
	</div>
{:else}
	<DataTable
		columns={[
			{ key: 'name', label: 'Name', render: podName },
			{ key: 'projectName', label: 'Project' },
			{ key: 'status', label: 'Status', render: podStatus },
			{ key: 'containers', label: 'Containers', render: podContainers },
			{ key: 'network', label: 'Network' }
		]}
		rows={filteredRows}
		keyExtractor={(p) => p.id}
		pageSize={10}
		itemName="pods"
		{loading}
		stickyActions={true}
		actions={podActions}
	/>
{/if}

{#snippet podName(row: Pod)}
	<div class="flex items-center gap-1.5">
		<span>{row.name}</span>
		{#if isGopodManaged(row.labels)}
			<ManagedBadge />
		{/if}
	</div>
{/snippet}

{#snippet podStatus(row: Pod)}
	<StatusBadge status={row.status} size="md" />
{/snippet}

{#snippet podContainers(row: Pod)}
	<span>{row.containers.length}</span>
{/snippet}

{#snippet podActions(row: Pod)}
	<RowActionsMenu
		itemName={row.name}
		busy={actions.isBusy('pods', row.id)}
		actions={[
			{
				label: 'Start',
				disabled: row.status === 'running',
				onselect: () =>
					actions.run('pods', row.id, 'Pod started', `${row.name} is now running.`, () =>
						dataStore.startPod(row.id)
					)
			},
			{
				label: 'Stop',
				disabled: row.status === 'stopped',
				onselect: () =>
					actions.run('pods', row.id, 'Pod stopped', `${row.name} is now stopped.`, () =>
						dataStore.stopPod(row.id)
					)
			},
			{
				label: 'Delete',
				danger: true,
				onselect: () =>
					actions.requestDeleteConfirm({
						kind: 'pod',
						name: row.name,
						managed: isGopodManaged(row.labels),
						project: row.projectName,
						running: row.status === 'running',
						tab: 'pods',
						rowKey: row.id,
						op: () => dataStore.deletePod(row.id, row.status === 'running')
					})
			}
		]}
	/>
{/snippet}
