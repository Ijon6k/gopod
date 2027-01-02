<script lang="ts">
	import { Button, StatusBadge, DataTable, MountPath, RowActionsMenu } from '$lib/components/ui';
	import ManagedBadge from './ManagedBadge.svelte';
	import RuntimeFilterBar from './RuntimeFilterBar.svelte';
	import { dataStore } from '$lib/stores/data.svelte';
	import type { RuntimeRowActions } from './runtime-actions.svelte';
	import { filterAndSortVolumes, isGopodManaged, type SortDir } from './runtime-helpers';
	import type { Volume } from '$lib/types';

	interface Props {
		rows: Volume[];
		loading?: boolean;
		actions: RuntimeRowActions;
	}

	let { rows, loading = false, actions }: Props = $props();

	let search = $state('');
	let filterValue = $state('all');
	let sortValue = $state('name');
	let sortDir = $state<SortDir>('asc');

	let filteredRows = $derived(filterAndSortVolumes(rows, search, filterValue, sortValue, sortDir));

	function resetFilters() {
		search = '';
		filterValue = 'all';
	}
</script>

<RuntimeFilterBar
	bind:search
	searchPlaceholder="Search name, driver, mountpoint..."
	bind:filterValue
	filterOptions={[
		{ label: 'All volumes', value: 'all' },
		{ label: 'Managed', value: 'managed' },
		{ label: 'External', value: 'external' },
		{ label: 'Unused', value: 'unused' }
	]}
	bind:sortValue
	sortOptions={[
		{ label: 'Sort: Name', value: 'name' },
		{ label: 'Sort: Created', value: 'created' },
		{ label: 'Sort: Size', value: 'size' }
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
			No volumes match the current search or filter.
		</p>
		<Button variant="secondary" size="sm" onclick={resetFilters}>Clear filters</Button>
	</div>
{:else}
	<DataTable
		columns={[
			{ key: 'name', label: 'Name', render: volumeName },
			{ key: 'projectName', label: 'Project' },
			{ key: 'serviceName', label: 'Service' },
			{ key: 'mount', label: 'Mount', render: volumeMount },
			{ key: 'size', label: 'Size' },
			{ key: 'status', label: 'Status', render: volumeStatus }
		]}
		rows={filteredRows}
		keyExtractor={(v) => v.id}
		pageSize={10}
		itemName="volumes"
		{loading}
		stickyActions={true}
		actions={volumeActions}
	/>
{/if}

{#snippet volumeName(row: Volume)}
	<div class="flex items-center gap-1.5">
		<span>{row.name}</span>
		{#if isGopodManaged(row.labels)}
			<ManagedBadge />
		{/if}
	</div>
{/snippet}

{#snippet volumeMount(row: Volume)}
	<MountPath value={row.mount} />
{/snippet}

{#snippet volumeStatus(row: Volume)}
	<StatusBadge status={row.status} size="md" />
{/snippet}

{#snippet volumeActions(row: Volume)}
	<RowActionsMenu
		itemName={row.name}
		busy={actions.isBusy('volumes', row.name)}
		actions={[
			{
				label: 'Delete',
				danger: true,
				onselect: () =>
					actions.requestDeleteConfirm({
						kind: 'volume',
						name: row.name,
						managed: isGopodManaged(row.labels),
						tab: 'volumes',
						rowKey: row.name,
						op: () => dataStore.removeVolume(row.name)
					})
			}
		]}
	/>
{/snippet}
