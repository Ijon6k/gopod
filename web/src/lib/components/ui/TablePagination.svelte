<script lang="ts">
	import { Pagination } from 'kumo-svelte';

	interface Props {
		page?: number;
		pageSize?: number;
		totalCount: number;
		pageSizeOptions?: number[];
		itemName?: string;
		showRowsPerPage?: boolean;
		onPageChange?: (page: number) => void;
		onPageSizeChange?: (pageSize: number) => void;
		class?: string;
	}

	let {
		page = $bindable(1),
		pageSize = $bindable(10),
		totalCount,
		pageSizeOptions = [10, 25, 50, 100],
		itemName = 'items',
		showRowsPerPage = true,
		onPageChange,
		onPageSizeChange,
		class: className = ''
	}: Props = $props();

	let resolvedOptions = $derived(
		Array.from(new Set([pageSize, ...pageSizeOptions]))
			.filter((s) => typeof s === 'number' && s > 0)
			.sort((a, b) => a - b)
	);

	function handlePageChange(nextPage: number) {
		if (nextPage !== page) {
			page = nextPage;
			onPageChange?.(nextPage);
		}
	}

	function handleSizeChange(nextSize: number) {
		pageSize = nextSize;
		page = 1;
		onPageSizeChange?.(nextSize);
		onPageChange?.(1);
	}
</script>

<div
	class="border-t border-[var(--border)] bg-[var(--bg-table-header)] px-4 py-2.5 text-[13px] text-[var(--text-secondary)] {className}"
>
	{#if totalCount === 0}
		<div class="text-[13px] text-[var(--text-tertiary)]">No {itemName} to display</div>
	{:else}
		<Pagination
			{page}
			setPage={handlePageChange}
			perPage={pageSize}
			{totalCount}
			class="flex-wrap items-center justify-between gap-2 sm:flex-nowrap"
		>
			<div class="flex flex-wrap items-center gap-2">
				<Pagination.Info
					text={({ pageShowingRange, totalCount: total }) =>
						`Showing ${pageShowingRange} of ${total ?? 0} ${itemName}`}
					class="text-[13px] text-[var(--text-secondary)] tabular-nums"
				/>
				{#if showRowsPerPage}
					<Pagination.Separator class="hidden h-5 border-l border-[var(--border)] sm:block" />
					<Pagination.PageSize
						value={pageSize}
						options={resolvedOptions}
						label="Per page:"
						onChange={handleSizeChange}
					/>
				{/if}
			</div>
			<Pagination.Controls controls="full" class="grow-0" />
		</Pagination>
	{/if}
</div>
