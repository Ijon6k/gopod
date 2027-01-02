<script lang="ts">
	import { Button, DataTable, RowActionsMenu } from '$lib/components/ui';
	import RuntimeFilterBar from './RuntimeFilterBar.svelte';
	import { dataStore } from '$lib/stores/data.svelte';
	import type { RuntimeRowActions } from './runtime-actions.svelte';
	import { filterAndSortNetworks, type SortDir } from './runtime-helpers';
	import type { Network } from '$lib/types';

	interface Props {
		rows: Network[];
		loading?: boolean;
		actions: RuntimeRowActions;
	}

	let { rows, loading = false, actions }: Props = $props();

	let search = $state('');
	let filterValue = $state('all');
	let sortValue = $state('name');
	let sortDir = $state<SortDir>('asc');

	let filteredRows = $derived(filterAndSortNetworks(rows, search, filterValue, sortValue, sortDir));

	function resetFilters() {
		search = '';
		filterValue = 'all';
	}
</script>

<RuntimeFilterBar
	bind:search
	searchPlaceholder="Search name, subnet, driver..."
	bind:filterValue
	filterOptions={[
		{ label: 'All networks', value: 'all' },
		{ label: 'Managed', value: 'managed' },
		{ label: 'Built-in', value: 'builtin' }
	]}
	bind:sortValue
	sortOptions={[
		{ label: 'Sort: Name', value: 'name' },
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
			No networks match the current search or filter.
		</p>
		<Button variant="secondary" size="sm" onclick={resetFilters}>Clear filters</Button>
	</div>
{:else}
	<DataTable
		columns={[
			{ key: 'name', label: 'Name' },
			{ key: 'driver', label: 'Driver' },
			{ key: 'containers', label: 'Containers' },
			{ key: 'subnet', label: 'Subnet', mono: true },
			{ key: 'gateway', label: 'Gateway', mono: true }
		]}
		rows={filteredRows}
		keyExtractor={(n) => n.id}
		pageSize={10}
		itemName="networks"
		{loading}
		stickyActions={true}
		actions={networkActions}
	/>
{/if}

{#snippet networkActions(row: Network)}
	<RowActionsMenu
		itemName={row.name}
		busy={actions.isBusy('networks', row.name)}
		actions={[
			{
				label: 'Delete',
				danger: true,
				onselect: () =>
					actions.requestDeleteConfirm({
						kind: 'network',
						name: row.name,
						managed: false,
						tab: 'networks',
						rowKey: row.name,
						op: () => dataStore.removeNetwork(row.name)
					})
			}
		]}
	/>
{/snippet}
