<script lang="ts">
	import { dataStore } from '$lib/stores/data.svelte';
	import { MagnifyingGlass, X } from 'phosphor-svelte';
	import {
		actionItems,
		navigationItems,
		buildDynamicSearchItems,
		filterSearchItems,
		type PaletteItem
	} from './searchItems';

	let query = $state('');
	let inputEl = $state<HTMLInputElement | null>(null);

	let allItems = $derived<PaletteItem[]>([
		...actionItems,
		...navigationItems,
		...buildDynamicSearchItems(dataStore)
	]);

	let results = $derived.by(() => {
		const q = query.trim();
		if (!q) return [];
		return filterSearchItems(allItems, q).slice(0, 12);
	});

	function select(item: PaletteItem) {
		query = '';
		inputEl?.blur();
		item.action();
	}

	function handleKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape') {
			query = '';
			inputEl?.blur();
		}
	}
</script>

<div class="relative min-w-0 flex-1 md:hidden">
	<div class="relative flex items-center">
		<MagnifyingGlass
			size={15}
			class="pointer-events-none absolute left-3 text-[var(--text-tertiary)]"
		/>
		<input
			id="mobile-global-search"
			bind:this={inputEl}
			type="search"
			bind:value={query}
			onkeydown={handleKeydown}
			placeholder="Search GOPOD…"
			aria-label="Search GOPOD"
			class="h-8 w-full rounded-full border border-[var(--border)] bg-[var(--bg-surface)] pr-9 pl-8 text-[12px] text-[var(--text-primary)] placeholder:text-[var(--text-tertiary)] focus:border-[var(--accent)] focus:outline-none"
		/>
		{#if query}
			<button
				type="button"
				onclick={() => (query = '')}
				aria-label="Clear search"
				class="absolute right-1.5 flex h-7 w-7 cursor-pointer items-center justify-center rounded-full text-[var(--text-tertiary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]"
			>
				<X size={13} />
			</button>
		{/if}
	</div>

	{#if query.trim()}
		<div
			class="fixed top-[52px] right-3 left-3 z-50 max-h-[60vh] overflow-y-auto rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)] p-1 shadow-lg md:hidden"
		>
			{#if results.length === 0}
				<div class="px-3 py-5 text-center text-xs text-[var(--text-tertiary)]">
					No results for "{query.trim()}".
				</div>
			{:else}
				{#each results as item (item.id)}
					{@const IconComp = item.icon}
					<button
						type="button"
						onclick={() => select(item)}
						class="flex min-h-[44px] w-full cursor-pointer items-center gap-3 rounded-md px-2.5 py-2 text-left transition-colors hover:bg-[var(--bg-hover)] active:bg-[var(--bg-hover)]"
					>
						<span
							class="flex size-8 shrink-0 items-center justify-center rounded-md bg-[var(--bg-surface)] text-[var(--text-secondary)]"
						>
							<IconComp size={16} />
						</span>
						<span class="flex min-w-0 flex-1 flex-col">
							<span class="truncate text-[13px] font-medium text-[var(--text-primary)]">
								{item.title}
							</span>
							{#if item.description}
								<span class="truncate text-[11px] text-[var(--text-tertiary)]">
									{item.description}
								</span>
							{/if}
						</span>
						<span class="shrink-0 text-[10px] tracking-wide text-[var(--text-muted)] uppercase">
							{item.category}
						</span>
					</button>
				{/each}
			{/if}
		</div>
	{/if}
</div>
