<script lang="ts">
	import { Button, DataTable, RowActionsMenu } from '$lib/components/ui';
	import RuntimeFilterBar from './RuntimeFilterBar.svelte';
	import { dataStore } from '$lib/stores/data.svelte';
	import type { RuntimeRowActions } from './runtime-actions.svelte';
	import { filterAndSortImages, type SortDir } from './runtime-helpers';
	import type { Image } from '$lib/types';

	interface Props {
		rows: Image[];
		loading?: boolean;
		actions: RuntimeRowActions;
	}

	let { rows, loading = false, actions }: Props = $props();

	let search = $state('');
	let filterValue = $state('all');
	let sortValue = $state('name');
	let sortDir = $state<SortDir>('asc');

	let filteredRows = $derived(filterAndSortImages(rows, search, filterValue, sortValue, sortDir));

	function resetFilters() {
		search = '';
		filterValue = 'all';
	}
</script>

<RuntimeFilterBar
	bind:search
	searchPlaceholder="Search repository, tag, ID..."
	bind:filterValue
	filterOptions={[
		{ label: 'All images', value: 'all' },
		{ label: 'In use', value: 'in_use' },
		{ label: 'Unused', value: 'unused' },
		{ label: 'Dangling', value: 'dangling' }
	]}
	bind:sortValue
	sortOptions={[
		{ label: 'Sort: Name', value: 'name' },
		{ label: 'Sort: Size', value: 'size' },
		{ label: 'Sort: Created', value: 'created' }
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
			No images match the current search or filter.
		</p>
		<Button variant="secondary" size="sm" onclick={resetFilters}>Clear filters</Button>
	</div>
{:else}
	<DataTable
		columns={[
			{ key: 'name', label: 'Repository', mono: true },
			{ key: 'tag', label: 'Tag', mono: true },
			{ key: 'size', label: 'Size' },
			{ key: 'usedBy', label: 'Used by' },
			{ key: 'createdAt', label: 'Created' }
		]}
		rows={filteredRows}
		keyExtractor={(img) => img.id}
		pageSize={10}
		itemName="images"
		{loading}
		stickyActions={true}
		actions={imageActions}
	/>
{/if}

{#snippet imageActions(row: Image)}
	<RowActionsMenu
		itemName={row.name ?? row.id}
		busy={actions.isBusy('images', row.id)}
		actions={[
			{
				label: 'Delete',
				danger: true,
				onselect: () =>
					actions.requestDeleteConfirm({
						kind: 'image',
						name: row.id,
						managed: false,
						tab: 'images',
						rowKey: row.id,
						op: () => dataStore.removeImage(row.id)
					})
			}
		]}
	/>
{/snippet}
