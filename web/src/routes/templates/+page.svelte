<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { api } from '$lib/api';
	import type { TemplateItem } from '$lib/api/templates/api';
	import TemplateCard from '$lib/components/features/templates/TemplateCard.svelte';
	import TemplateDeployModal from '$lib/components/features/templates/TemplateDeployModal.svelte';
	import TemplateIcon from '$lib/components/features/templates/TemplateIcon.svelte';
	import TemplateImportModal from '$lib/components/features/templates/TemplateImportModal.svelte';
	import TemplateSourcesModal from '$lib/components/features/templates/TemplateSourcesModal.svelte';
	import {
		Badge,
		Banner,
		Button,
		Modal,
		PageHeader,
		SearchInput,
		Select,
		TablePagination
	} from '$lib/components/ui';
	import { authStore } from '$lib/stores/auth.svelte';
	import { List, Plus, SquaresFour, Stack, Trash } from 'phosphor-svelte';

	let templates = $state<TemplateItem[]>([]);
	let categories = $state<string[]>(['All']);
	let origins = $state<string[]>([]);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let search = $state('');
	let category = $state('All');
	let sourceFilter = $state('all');
	let view = $state<'grid' | 'list'>('grid');
	const PAGE_SIZE_OPTIONS = [12, 24, 48];

	let pageNum = $state(1);
	let pageSize = $state(24);

	let selected = $state<TemplateItem | null>(null);
	let editorOpen = $state(false);
	let sourcesOpen = $state(false);
	let deleteTarget = $state<TemplateItem | null>(null);
	let deleting = $state(false);

	let isAdmin = $derived(authStore.isAdmin);
	let canCreate = $derived(authStore.can('canCreateServices'));
	let canDelete = $derived(authStore.can('canDeleteServices'));
	let initialProject = $derived(page.url.searchParams.get('project') || '');

	let sourceOptions = $derived([
		{ label: 'All sources', value: 'all' },
		{ label: 'Built-in only', value: 'builtin' },
		{ label: 'Custom & imported', value: 'custom' },
		...origins.map((origin) => ({ label: `Origin: ${origin}`, value: `origin:${origin}` }))
	]);

	let categoryOptions = $derived(categories.map((c) => ({ label: c, value: c })));

	let filtered = $derived(
		templates.filter((t) => {
			if (category !== 'All' && t.category !== category) return false;
			if (sourceFilter === 'builtin' && t.source !== 'builtin') return false;
			if (sourceFilter === 'custom' && t.source !== 'custom') return false;
			if (sourceFilter.startsWith('origin:')) {
				const want = sourceFilter.slice('origin:'.length);
				if ((t.origin || '') !== want) return false;
			}
			if (search.trim()) {
				const q = search.trim().toLowerCase();
				const hay = [t.name, t.description, t.origin ?? '', t.category, ...(t.tags ?? [])]
					.join(' ')
					.toLowerCase();
				if (!hay.includes(q)) return false;
			}
			return true;
		})
	);

	let pageCount = $derived(Math.max(1, Math.ceil(filtered.length / pageSize)));
	let currentPage = $derived(Math.min(pageNum, pageCount));
	let paged = $derived(filtered.slice((currentPage - 1) * pageSize, currentPage * pageSize));

	function resetPage() {
		pageNum = 1;
	}

	async function load() {
		loading = true;
		loadError = null;
		try {
			const res = await api.templates.list();
			templates = res.templates ?? [];
			categories = res.categories ?? ['All'];
			origins = res.origins ?? [];
		} catch (err: unknown) {
			loadError = (err as { message?: string })?.message || 'Failed to load templates';
		} finally {
			loading = false;
		}
	}

	onMount(() => {
		view = (localStorage.getItem('gopod.templateView') as 'grid' | 'list') || 'grid';
		void load();
	});

	function setView(next: 'grid' | 'list') {
		view = next;
		localStorage.setItem('gopod.templateView', next);
	}

	function canDeleteTemplate(t: TemplateItem): boolean {
		if (t.source === 'builtin') return isAdmin;
		return canDelete;
	}

	async function confirmDeleteTemplate() {
		if (!deleteTarget) return;
		deleting = true;
		try {
			await api.templates.remove(deleteTarget.id);
			deleteTarget = null;
			await load();
		} catch (err: unknown) {
			loadError = (err as { message?: string })?.message || 'Failed to delete template';
		} finally {
			deleting = false;
		}
	}
</script>

<svelte:head>
	<title>Templates — GOPOD</title>
</svelte:head>

<div class="flex w-full flex-col gap-4">
	<PageHeader
		title="Templates"
		subtitle="Curated Compose blueprints and imported collections normalized for rootless Podman."
	>
		{#snippet actions()}
			{#if canCreate || canDelete || isAdmin}
				<Button variant="secondary" size="sm" onclick={() => (sourcesOpen = true)}>
					<Stack size={14} /> Manage sources
				</Button>
			{/if}
			{#if canCreate}
				<Button variant="primary" size="sm" onclick={() => (editorOpen = true)}>
					<Plus size={14} /> Add / Import
				</Button>
			{/if}
		{/snippet}
	</PageHeader>

	{#if loadError}
		<Banner variant="error" size="sm"><div class="text-[13px]">{loadError}</div></Banner>
	{/if}

	<div class="flex flex-wrap items-center gap-2">
		<div class="min-w-[220px] flex-1 sm:max-w-xs">
			<SearchInput bind:value={search} oninput={resetPage} placeholder="Search templates..." />
		</div>
		<div class="w-[155px]">
			<Select
				label=""
				bind:value={category}
				options={categoryOptions}
				onValueChange={resetPage}
				size="sm"
			/>
		</div>
		<div class="w-[190px]">
			<Select
				label=""
				bind:value={sourceFilter}
				options={sourceOptions}
				onValueChange={resetPage}
				size="sm"
			/>
		</div>

		<div class="ml-auto flex items-center gap-2">
			<span class="hidden text-[13px] text-[var(--text-tertiary)] tabular-nums sm:inline">
				{filtered.length} template{filtered.length === 1 ? '' : 's'}
			</span>
			<div
				class="flex rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-surface)] p-0.5"
			>
				<button
					type="button"
					title="Grid view"
					aria-label="Grid view"
					aria-pressed={view === 'grid'}
					class="flex h-7 w-7 cursor-pointer items-center justify-center rounded {view === 'grid'
						? 'bg-[var(--accent-muted)] text-[var(--text-primary)]'
						: 'text-[var(--text-tertiary)] hover:text-[var(--text-primary)]'}"
					onclick={() => setView('grid')}
				>
					<SquaresFour size={15} />
				</button>
				<button
					type="button"
					title="List view"
					aria-label="List view"
					aria-pressed={view === 'list'}
					class="flex h-7 w-7 cursor-pointer items-center justify-center rounded {view === 'list'
						? 'bg-[var(--accent-muted)] text-[var(--text-primary)]'
						: 'text-[var(--text-tertiary)] hover:text-[var(--text-primary)]'}"
					onclick={() => setView('list')}
				>
					<List size={15} />
				</button>
			</div>
		</div>
	</div>

	{#if loading}
		<div
			class="rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)] p-8 text-center text-[13px] text-[var(--text-tertiary)]"
		>
			Loading templates…
		</div>
	{:else if filtered.length === 0}
		<div
			class="flex flex-col items-center gap-3 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)] p-10 text-center"
		>
			<div class="text-[14px] font-medium text-[var(--text-primary)]">
				{templates.length === 0 ? 'No templates installed' : 'No templates match these filters'}
			</div>
			<p class="m-0 max-w-md text-[13px] text-[var(--text-tertiary)]">
				{templates.length === 0
					? 'Import a JSON collection or restore the optional built-in GOPOD catalog.'
					: 'Try clearing your search term or switching category and source filters.'}
			</p>
			{#if templates.length === 0 && canCreate}
				<div class="flex items-center gap-2">
					<Button variant="secondary" size="sm" onclick={() => (sourcesOpen = true)}>
						Manage sources
					</Button>
					<Button variant="primary" size="sm" onclick={() => (editorOpen = true)}>
						<Plus size={14} /> Add / Import
					</Button>
				</div>
			{:else if templates.length > 0}
				<Button
					variant="secondary"
					size="sm"
					onclick={() => {
						search = '';
						category = 'All';
						sourceFilter = 'all';
						resetPage();
					}}
				>
					Reset filters
				</Button>
			{/if}
		</div>
	{:else if view === 'grid'}
		<div
			class="flex flex-col overflow-hidden rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-surface)]"
		>
			<div class="grid grid-cols-1 gap-3 p-4 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
				{#each paged as t (t.id)}
					<TemplateCard
						template={t}
						canDelete={canDeleteTemplate(t)}
						onSelect={(item) => (selected = item)}
						onDelete={(item) => (deleteTarget = item)}
					/>
				{/each}
			</div>
			<TablePagination
				page={currentPage}
				onPageChange={(p) => (pageNum = p)}
				bind:pageSize
				totalCount={filtered.length}
				pageSizeOptions={PAGE_SIZE_OPTIONS}
				itemName="templates"
			/>
		</div>
	{:else}
		<div
			class="overflow-x-auto rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)] md:overflow-x-visible"
		>
			<table class="w-full border-collapse text-[13px]">
				<thead class="sticky top-0 z-20 bg-[var(--bg-table-header)]">
					<tr
						class="border-b border-[var(--border)] text-left text-xs font-medium text-[var(--text-secondary)]"
					>
						<th class="px-4 py-2.5">Name</th>
						<th class="px-4 py-2.5">Origin</th>
						<th class="px-4 py-2.5">Category</th>
						<th class="hidden px-4 py-2.5 md:table-cell">Description</th>
						<th class="w-12 px-3 py-2.5"></th>
					</tr>
				</thead>
				<tbody class="divide-y divide-[var(--border)]">
					{#each paged as t, idx (t.id)}
						<tr
							class="cursor-pointer transition-colors {idx % 2 === 1
								? 'bg-[var(--bg-table-row-alt)]'
								: 'bg-[var(--bg-table-row)]'} hover:bg-[var(--bg-hover)]"
							onclick={() => (selected = t)}
						>
							<td class="px-4 py-3">
								<div class="flex items-center gap-3">
									<TemplateIcon iconUrl={t.iconUrl} size={32} />
									<span class="truncate text-[14px] font-medium text-[var(--text-primary)]">
										{t.name}
									</span>
								</div>
							</td>
							<td class="px-4 py-3">
								<Badge variant={t.source === 'builtin' ? 'info' : 'neutral'} class="text-[11px]">
									{t.origin || (t.source === 'builtin' ? 'GOPOD Catalog' : 'Custom')}
								</Badge>
							</td>
							<td class="px-4 py-3 text-[13px] text-[var(--text-secondary)]">{t.category}</td>
							<td
								class="hidden max-w-md truncate px-4 py-3 text-[13px] text-[var(--text-secondary)] md:table-cell"
							>
								{t.description}
							</td>
							<td class="px-3 py-3 text-right">
								{#if canDeleteTemplate(t)}
									<button
										type="button"
										title="Delete template"
										aria-label={`Delete ${t.name}`}
										class="inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded text-[var(--text-tertiary)] hover:bg-[var(--bg-surface)] hover:text-[var(--status-red)]"
										onclick={(e) => {
											e.stopPropagation();
											deleteTarget = t;
										}}
									>
										<Trash size={14} />
									</button>
								{/if}
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
			<TablePagination
				page={currentPage}
				onPageChange={(p) => (pageNum = p)}
				bind:pageSize
				totalCount={filtered.length}
				pageSizeOptions={PAGE_SIZE_OPTIONS}
				itemName="templates"
			/>
		</div>
	{/if}
</div>

<TemplateDeployModal template={selected} {initialProject} onClose={() => (selected = null)} />

<TemplateImportModal
	open={editorOpen}
	{categories}
	onClose={() => (editorOpen = false)}
	onSaved={load}
/>

<TemplateSourcesModal
	open={sourcesOpen}
	{templates}
	{isAdmin}
	{canDelete}
	onClose={() => (sourcesOpen = false)}
	onChanged={load}
/>

{#if deleteTarget}
	<Modal
		open={true}
		onclose={() => (deleteTarget = null)}
		title="Delete template"
		subtitle={deleteTarget.source === 'builtin'
			? 'You can restore built-in templates anytime from Manage sources.'
			: 'Remove this custom template from the catalog.'}
		size="sm"
	>
		<p class="m-0 text-[13px] text-[var(--text-secondary)]">
			Delete <span class="font-medium text-[var(--text-primary)]">{deleteTarget.name}</span>
			({deleteTarget.origin || deleteTarget.source})?
		</p>
		{#snippet footer()}
			<Button variant="ghost" size="sm" onclick={() => (deleteTarget = null)}>Cancel</Button>
			<Button variant="destructive" size="sm" disabled={deleting} onclick={confirmDeleteTemplate}>
				{deleting ? 'Deleting…' : 'Delete template'}
			</Button>
		{/snippet}
	</Modal>
{/if}
