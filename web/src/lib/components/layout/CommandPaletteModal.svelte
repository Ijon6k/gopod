<script lang="ts">
	import { dataStore } from '$lib/stores/data.svelte';
	import { CommandPalette } from 'kumo-svelte';
	import { Kbd } from '$lib/components/ui';
	import { MagnifyingGlass, ArrowRight } from 'phosphor-svelte';
	import {
		type PaletteItem,
		actionItems,
		navigationItems,
		buildDynamicSearchItems,
		filterSearchItems
	} from './searchItems';

	interface Props {
		open: boolean;
	}

	let { open = $bindable(false) }: Props = $props();

	let searchQuery = $state('');
	let inputEl = $state<HTMLInputElement | null>(null);
	let focusTimer: ReturnType<typeof setTimeout> | undefined;

	$effect(() => {
		if (open) {
			focusTimer = setTimeout(() => inputEl?.focus(), 50);
			return () => clearTimeout(focusTimer);
		}
	});

	let allItems = $derived<PaletteItem[]>([
		...actionItems,
		...navigationItems,
		...buildDynamicSearchItems(dataStore)
	]);

	let filteredGroups = $derived.by(() => {
		const q = searchQuery.toLowerCase().trim();
		const items = !q ? allItems : filterSearchItems(allItems, q);

		const groupsMap = new Map<string, PaletteItem[]>();
		for (const item of items) {
			const list = groupsMap.get(item.category) || [];
			list.push(item);
			groupsMap.set(item.category, list);
		}

		return Array.from(groupsMap.entries()).map(([label, groupItems]) => ({
			label,
			items: groupItems
		}));
	});

	function handleSelect(item: PaletteItem) {
		open = false;
		searchQuery = '';
		item.action();
	}
</script>

<CommandPalette.Root
	bind:open
	shouldFilter={false}
	class="bg-kumo-elevated text-kumo-default shadow-2xl ring-1 ring-kumo-line"
>
	<!-- Integrated Search Input -->
	<div class="relative flex items-center border-b border-kumo-hairline bg-kumo-base px-4 py-3">
		<MagnifyingGlass size={16} class="mr-3 shrink-0 text-kumo-subtle" />
		<input
			bind:this={inputEl}
			type="text"
			bind:value={searchQuery}
			placeholder="Search projects, services, runtime, navigation, or commands…"
			class="h-7 w-full border-none bg-transparent text-sm text-kumo-default placeholder:text-kumo-subtle focus:outline-none"
		/>
		{#if searchQuery}
			<button
				type="button"
				onclick={() => (searchQuery = '')}
				class="cursor-pointer border-0 bg-transparent px-1.5 py-0.5 text-xs text-kumo-subtle hover:text-kumo-default"
			>
				Clear
			</button>
		{/if}
	</div>

	<!-- Results List -->
	<CommandPalette.List class="max-h-[60vh] overflow-y-auto bg-kumo-base p-2">
		<CommandPalette.Results>
			{#each filteredGroups as group (group.label)}
				<CommandPalette.Group value={group.label} class="mb-2">
					<CommandPalette.GroupLabel class="px-2.5 py-1 text-[11px] font-medium text-kumo-subtle">
						{group.label}
					</CommandPalette.GroupLabel>
					<CommandPalette.Items>
						{#each group.items as item (item.id)}
							{@const IconComp = item.icon}
							<CommandPalette.Item
								value={item.id}
								onSelect={() => handleSelect(item)}
								onclick={() => handleSelect(item)}
								class="group flex w-full cursor-pointer items-center justify-between gap-3 rounded-md px-2.5 py-2 text-left transition-colors hover:bg-kumo-fill data-[selected]:bg-kumo-fill"
							>
								<div class="flex min-w-0 items-center gap-2.5">
									<div
										class="flex size-7 shrink-0 items-center justify-center rounded bg-kumo-elevated text-kumo-subtle ring-1 ring-kumo-hairline group-hover:text-kumo-default group-hover:ring-kumo-line"
									>
										<IconComp size={15} />
									</div>
									<div class="flex min-w-0 flex-col">
										<span
											class="truncate text-xs font-medium text-kumo-default group-hover:text-[var(--accent-text)]"
										>
											{item.title}
										</span>
										{#if item.description}
											<span class="truncate text-[11px] text-kumo-subtle">
												{item.description}
											</span>
										{/if}
									</div>
								</div>
								<ArrowRight
									size={13}
									class="shrink-0 text-kumo-muted opacity-0 transition-opacity group-hover:opacity-100 group-data-[selected]:opacity-100"
								/>
							</CommandPalette.Item>
						{/each}
					</CommandPalette.Items>
				</CommandPalette.Group>
			{/each}
		</CommandPalette.Results>

		<CommandPalette.Empty class="py-12 text-center text-xs text-kumo-subtle">
			No matching results for "{searchQuery}".
		</CommandPalette.Empty>
	</CommandPalette.List>

	<!-- Footer with keyboard hints -->
	<CommandPalette.Footer
		class="flex items-center justify-between border-t border-kumo-hairline bg-kumo-elevated px-4 py-2.5 text-[11px] text-kumo-subtle"
	>
		<div class="flex items-center gap-3">
			<span class="inline-flex items-center gap-1">
				<Kbd class="text-[9px]">↑</Kbd>
				<Kbd class="text-[9px]">↓</Kbd>
				<span>Navigate</span>
			</span>
			<span class="inline-flex items-center gap-1">
				<Kbd class="text-[9px]">↵</Kbd>
				<span>Select</span>
			</span>
			<span class="inline-flex items-center gap-1">
				<Kbd class="text-[9px]">Esc</Kbd>
				<span>Close</span>
			</span>
		</div>
		<span class="text-kumo-muted">GOPOD Global Command Palette</span>
	</CommandPalette.Footer>
</CommandPalette.Root>
