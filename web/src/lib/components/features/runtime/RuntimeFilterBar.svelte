<script lang="ts">
	import { Badge, Button, SearchInput, Select } from '$lib/components/ui';
	import { ArrowDown, ArrowUp, X } from 'phosphor-svelte';
	import type { SortDir } from './runtime-helpers';

	interface Option {
		label: string;
		value: string;
	}

	interface Props {
		search?: string;
		searchPlaceholder?: string;
		filterValue?: string;
		filterOptions: Option[];
		sortValue?: string;
		sortOptions: Option[];
		sortDir?: SortDir;
		totalCount: number;
		filteredCount: number;
		onReset: () => void;
	}

	let {
		search = $bindable(''),
		searchPlaceholder = 'Search...',
		filterValue = $bindable('all'),
		filterOptions,
		sortValue = $bindable('name'),
		sortOptions,
		sortDir = $bindable<SortDir>('asc'),
		totalCount,
		filteredCount,
		onReset
	}: Props = $props();

	let isActive = $derived(search.trim() !== '' || filterValue !== 'all');
</script>

<div class="mb-3 flex flex-wrap items-center gap-2">
	<div class="min-w-[200px] flex-1 sm:max-w-xs">
		<SearchInput bind:value={search} placeholder={searchPlaceholder} />
	</div>

	<div class="w-[145px]">
		<Select
			label=""
			value={filterValue}
			options={filterOptions}
			onValueChange={(v) => typeof v === 'string' && (filterValue = v)}
			size="sm"
		/>
	</div>

	<div class="flex items-center gap-1">
		<div class="w-[155px]">
			<Select
				label=""
				value={sortValue}
				options={sortOptions}
				onValueChange={(v) => typeof v === 'string' && (sortValue = v)}
				size="sm"
			/>
		</div>
		<button
			type="button"
			class="flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-surface)] text-[var(--text-secondary)] transition-colors hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]"
			aria-label={sortDir === 'asc' ? 'Sort descending' : 'Sort ascending'}
			title={sortDir === 'asc' ? 'Ascending' : 'Descending'}
			onclick={() => (sortDir = sortDir === 'asc' ? 'desc' : 'asc')}
		>
			{#if sortDir === 'asc'}
				<ArrowUp size={14} />
			{:else}
				<ArrowDown size={14} />
			{/if}
		</button>
	</div>

	<div class="ml-auto flex items-center gap-2">
		<Badge variant="neutral" class="text-[12px] tabular-nums">
			{isActive ? `${filteredCount} of ${totalCount}` : `${totalCount}`}
		</Badge>
		{#if isActive}
			<Button variant="ghost" size="sm" onclick={onReset}>
				<X size={13} /> Reset
			</Button>
		{/if}
	</div>
</div>
