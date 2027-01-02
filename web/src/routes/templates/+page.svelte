<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api } from '$lib/api';
	import type { TemplateItem, TemplatePreview } from '$lib/api/templates/api';
	import TemplateIcon from '$lib/components/features/templates/TemplateIcon.svelte';
	import { dataStore, projects } from '$lib/data';
	import { Button, Input, Modal, Banner, Select } from '$lib/components/ui';
	import {
		MagnifyingGlass,
		UploadSimple,
		Trash,
		ArrowRight,
		Plus,
		SquaresFour,
		List,
		LinkSimple
	} from 'phosphor-svelte';

	let templates = $state<TemplateItem[]>([]);
	let categories = $state<string[]>(['All']);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let search = $state('');
	let category = $state('All');
	let source = $state('all');
	let view = $state<'grid' | 'list'>('grid');
	let pageNum = $state(1);
	const pageSize = 12;

	let selected = $state<TemplateItem | null>(null);
	let envValues = $state<Record<string, string>>({});
	let preview = $state<TemplatePreview | null>(null);
	let previewError = $state<string | null>(null);
	let previewing = $state(false);
	let deploying = $state(false);
	let deployError = $state<string | null>(null);
	let targetProject = $state(page.url.searchParams.get('project') || '');
	let serviceName = $state('');

	let editorOpen = $state(false);
	let editName = $state('');
	let editDescription = $state('');
	let editCategory = $state('Other');
	let editCompose = $state('');
	let editEnvJSON = $state('[]');
	let editOrigin = $state('');
	let editIconUrl = $state('');
	let editURL = $state('');
	let importingURL = $state(false);
	let editError = $state<string | null>(null);
	let importNotice = $state<string | null>(null);
	let saving = $state(false);

	let filtered = $derived(
		templates.filter((t) => {
			if (category !== 'All' && t.category !== category) return false;
			if (source === 'builtin' && t.source !== 'builtin') return false;
			if (source === 'custom' && t.source !== 'custom') return false;
			if (search.trim()) {
				const q = search.trim().toLowerCase();
				const hay = [t.name, t.description, t.origin ?? '', ...(t.tags ?? [])]
					.join(' ')
					.toLowerCase();
				if (!hay.includes(q)) return false;
			}
			return true;
		})
	);
	let pageCount = $derived(Math.max(1, Math.ceil(filtered.length / pageSize)));
	let paged = $derived(filtered.slice((pageNum - 1) * pageSize, pageNum * pageSize));
	let filterKey = $derived(`${search}|${category}|${source}`);
	$effect(() => {
		if (filterKey.length >= 0) pageNum = 1;
	});
	$effect(() => {
		if (pageNum > pageCount) pageNum = pageCount;
	});
	$effect(() => {
		if (!targetProject && projects.length > 0) targetProject = projects[0].id;
	});

	async function load() {
		loading = true;
		loadError = null;
		try {
			const res = await api.templates.list();
			templates = res.templates;
			categories = res.categories;
		} catch (err: any) {
			loadError = err?.message || 'Failed to load templates';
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

	function openTemplate(t: TemplateItem) {
		selected = t;
		preview = null;
		previewError = null;
		deployError = null;
		envValues = {};
		for (const ev of t.env ?? []) envValues[ev.key] = ev.default ?? '';
		serviceName = t.name
			.toLowerCase()
			.replace(/[^a-z0-9]+/g, '-')
			.replace(/^-|-$/g, '');
		void runPreview();
	}

	async function runPreview() {
		if (!selected) return;
		previewing = true;
		previewError = null;
		try {
			preview = await api.templates.preview({ templateId: selected.id, env: envValues });
		} catch (err: any) {
			preview = null;
			previewError = err?.message || 'Preview failed';
		} finally {
			previewing = false;
		}
	}

	async function createFromTemplate() {
		if (!selected || !targetProject || !serviceName.trim() || deploying) return;
		deploying = true;
		deployError = null;
		try {
			const result =
				preview ?? (await api.templates.preview({ templateId: selected.id, env: envValues }));
			if (result.missing?.length) {
				throw new Error(`Missing required variables: ${result.missing.join(', ')}`);
			}
			const slug = serviceName
				.trim()
				.toLowerCase()
				.replace(/[^a-z0-9_-]/g, '-')
				.replace(/-+/g, '-');
			const suffix = Array.from(crypto.getRandomValues(new Uint8Array(3)))
				.map((b) => b.toString(16).padStart(2, '0'))
				.join('');
			const id = `${targetProject}-${slug}-${suffix}`;
			const envVars = (selected.env ?? []).map((ev) => ({
				key: ev.key,
				value: envValues[ev.key] ?? '',
				secret: ev.secret
			}));
			await dataStore.addService({
				id,
				projectId: targetProject,
				name: serviceName.trim(),
				type: 'compose',
				sourceType: 'compose',
				status: 'stopped',
				runtimeTarget: 'standalone',
				source: 'compose.yaml',
				port: 0,
				cpu: 0,
				memory: 0,
				restartPolicy: 'always',
				health: 'healthy',
				replicas: 1,
				description: selected.description || `Created from ${selected.name} template`,
				composeYaml: result.compose,
				composePath: 'docker-compose.yml',
				envVars,
				workloads: [],
				deployments: [],
				createdAt: new Date().toISOString()
			});
			selected = null;
			await goto(`/projects/${targetProject}/services/${id}`);
		} catch (err: any) {
			deployError = err?.message || 'Failed to create service from template';
		} finally {
			deploying = false;
		}
	}

	function parseTemplateFile(text: string, filename: string) {
		if (
			filename.endsWith('.json') ||
			text.trimStart().startsWith('{') ||
			text.trimStart().startsWith('[')
		) {
			try {
				const parsed = JSON.parse(text);
				const item = Array.isArray(parsed)
					? parsed[0]
					: Array.isArray(parsed?.templates)
						? parsed.templates[0]
						: parsed;
				if (!item) throw new Error('No template in file');
				editName = item.name || item.title || editName;
				editDescription = item.description || editDescription;
				editCategory = item.category || editCategory;
				editCompose = item.compose || item.composeYaml || item.compose_yaml || editCompose;
				editIconUrl = item.iconUrl || item.logo || editIconUrl;
				editOrigin = item.origin || editOrigin;
				editEnvJSON = JSON.stringify(item.env || [], null, 2);
			} catch {
				editError = 'Invalid template JSON file';
			}
			return;
		}
		editCompose = text;
	}

	async function handleFile(e: Event) {
		const input = e.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		if (!file) return;
		if (file.size > 512 * 1024) {
			editError = 'File is too large (max 512 KB)';
			return;
		}
		parseTemplateFile(await file.text(), file.name.toLowerCase());
		input.value = '';
	}

	async function importFromURL() {
		if (!editURL.trim() || importingURL) return;
		importingURL = true;
		editError = null;
		importNotice = null;
		try {
			const res = await api.templates.importUrl({
				url: editURL.trim(),
				origin: editOrigin.trim() || undefined
			});
			await load();
			editURL = '';
			importNotice = `Imported ${res.count} template${res.count === 1 ? '' : 's'}.`;
		} catch (err: any) {
			editError = err?.response?.data || err?.message || 'Failed to import template URL';
		} finally {
			importingURL = false;
		}
	}

	async function saveCustom() {
		if (saving) return;
		saving = true;
		editError = null;
		try {
			let env = [];
			try {
				env = JSON.parse(editEnvJSON || '[]');
			} catch {
				throw new Error('Environment schema must be valid JSON array');
			}
			await api.templates.save({
				name: editName,
				description: editDescription,
				category: editCategory,
				compose: editCompose,
				env,
				iconUrl: editIconUrl,
				origin: editOrigin || 'Custom',
				tags: [],
				version: '1.0.0'
			});
			editorOpen = false;
			editName = '';
			editDescription = '';
			editCompose = '';
			editEnvJSON = '[]';
			editOrigin = '';
			editIconUrl = '';
			await load();
		} catch (err: any) {
			editError = err?.response?.data || err?.message || 'Failed to save template';
		} finally {
			saving = false;
		}
	}

	let deleteTarget = $state<TemplateItem | null>(null);
	let deleting = $state(false);

	function deleteTemplate(t: TemplateItem) {
		deleteTarget = t;
	}

	async function confirmDeleteTemplate() {
		if (!deleteTarget) return;
		const t = deleteTarget;
		deleting = true;
		try {
			await api.templates.remove(t.id);
			deleteTarget = null;
			await load();
		} catch (err: any) {
			loadError = err?.message || 'Failed to delete template';
		} finally {
			deleting = false;
		}
	}
</script>

<svelte:head>
	<title>Templates — GOPOD</title>
</svelte:head>

<div class="flex flex-col gap-3">
	<div class="flex flex-wrap items-center justify-between gap-2">
		<div class="min-w-0">
			<h1 class="m-0 text-lg font-medium text-[var(--text-primary)]">Templates</h1>
			<p class="m-0 mt-0.5 text-xs text-[var(--text-tertiary)]">
				Curated Compose blueprints normalized for Podman before you deploy.
			</p>
		</div>
		<Button variant="secondary" size="sm" onclick={() => (editorOpen = true)}>
			<Plus size={13} /> Custom template
		</Button>
	</div>

	{#if loadError}
		<Banner variant="error" size="sm"><div class="text-xs">{loadError}</div></Banner>
	{/if}

	<div class="flex flex-wrap items-center gap-1.5">
		<div class="relative min-w-0 flex-1 sm:w-60 sm:flex-none">
			<MagnifyingGlass
				size={14}
				class="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-[var(--text-tertiary)]"
			/>
			<Input
				bind:value={search}
				placeholder="Search templates..."
				aria-label="Search templates"
				class="pl-8 text-xs"
			/>
		</div>
		<select
			bind:value={category}
			aria-label="Filter category"
			class="h-8 w-[128px] rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-surface)] px-2 text-xs text-[var(--text-primary)] outline-none focus:border-[var(--accent)]"
		>
			{#each categories as c (c)}
				<option value={c}>{c}</option>
			{/each}
		</select>
		<select
			bind:value={source}
			aria-label="Filter source"
			class="h-8 w-[120px] rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-surface)] px-2 text-xs text-[var(--text-primary)] outline-none focus:border-[var(--accent)]"
		>
			<option value="all">All sources</option>
			<option value="builtin">Built-in</option>
			<option value="custom">Custom</option>
		</select>
		<div class="ml-auto flex rounded-[var(--radius-sm)] border border-[var(--border)] p-0.5">
			<button
				type="button"
				title="Grid view"
				aria-label="Grid view"
				aria-pressed={view === 'grid'}
				class="flex h-7 w-7 items-center justify-center rounded {view === 'grid'
					? 'bg-[var(--accent-muted)] text-[var(--text-primary)]'
					: 'text-[var(--text-tertiary)] hover:text-[var(--text-primary)]'}"
				onclick={() => setView('grid')}
			>
				<SquaresFour size={14} />
			</button>
			<button
				type="button"
				title="List view"
				aria-label="List view"
				aria-pressed={view === 'list'}
				class="flex h-7 w-7 items-center justify-center rounded {view === 'list'
					? 'bg-[var(--accent-muted)] text-[var(--text-primary)]'
					: 'text-[var(--text-tertiary)] hover:text-[var(--text-primary)]'}"
				onclick={() => setView('list')}
			>
				<List size={14} />
			</button>
		</div>
	</div>

	{#if loading}
		<div class="py-8 text-xs text-[var(--text-tertiary)]">Loading templates…</div>
	{:else if filtered.length === 0}
		<div
			class="rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)] p-6 text-center text-xs text-[var(--text-tertiary)]"
		>
			No templates match these filters.
		</div>
	{:else if view === 'grid'}
		<div class="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
			{#each paged as t (t.id)}
				<div
					role="button"
					tabindex="0"
					onclick={() => openTemplate(t)}
					onkeydown={(e: KeyboardEvent) => {
						if (e.key === 'Enter' || e.key === ' ') openTemplate(t);
					}}
					class="group flex cursor-pointer flex-col gap-2 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)] p-3 text-left transition-colors hover:border-[var(--border-hover)] hover:bg-[var(--bg-hover)]"
				>
					<div class="flex items-start gap-2.5">
						<TemplateIcon iconUrl={t.iconUrl} size={32} />
						<div class="min-w-0 flex-1">
							<div class="flex items-center gap-1.5">
								<span class="truncate text-[13px] font-medium text-[var(--text-primary)]">
									{t.name}
								</span>
								<button
									type="button"
									title="Delete template"
									aria-label={`Delete ${t.name}`}
									class="ml-auto flex h-7 w-7 shrink-0 items-center justify-center rounded text-[var(--text-tertiary)] opacity-60 group-hover:opacity-100 hover:bg-[var(--bg-hover)] hover:text-[var(--status-red)]"
									onclick={(e) => {
										e.stopPropagation();
										void deleteTemplate(t);
									}}
								>
									<Trash size={12} />
								</button>
							</div>
							<div class="mt-1 flex flex-wrap items-center gap-1">
								<span
									class="max-w-[150px] truncate rounded px-1.5 py-0.5 text-[10px] font-medium {t.source ===
									'builtin'
										? 'bg-[var(--accent-muted)] text-[var(--status-blue)]'
										: 'bg-[var(--bg-table-row)] text-[var(--text-secondary)]'}"
									title={t.origin || t.source}
								>
									{t.origin || (t.source === 'builtin' ? 'Built-in' : 'Custom')}
								</span>
								<span class="text-[10px] text-[var(--text-tertiary)]">{t.category}</span>
							</div>
						</div>
					</div>
					<p class="m-0 line-clamp-2 text-[11px] leading-relaxed text-[var(--text-tertiary)]">
						{t.description}
					</p>
				</div>
			{/each}
		</div>
	{:else}
		<div
			class="overflow-x-auto rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)]"
		>
			<table class="w-full border-collapse text-[13px]">
				<thead class="sticky top-0 z-20 bg-[var(--bg-table-header)]">
					<tr class="border-b border-[var(--border)] text-left text-xs text-[var(--text-tertiary)]">
						<th class="px-3 py-2 font-medium">Name</th>
						<th class="px-3 py-2 font-medium">Category</th>
						<th class="hidden px-3 py-2 font-medium md:table-cell">Description</th>
						<th class="w-9 px-2 py-2"></th>
					</tr>
				</thead>
				<tbody>
					{#each paged as t (t.id)}
						<tr
							class="cursor-pointer border-b border-[var(--border)] bg-[var(--bg-table-row)] last:border-0 hover:bg-[var(--bg-hover)]"
							onclick={() => openTemplate(t)}
						>
							<td class="px-3 py-2">
								<div class="flex items-center gap-2">
									<TemplateIcon iconUrl={t.iconUrl} size={24} />
									<div class="min-w-0">
										<div class="truncate font-medium text-[var(--text-primary)]">{t.name}</div>
										<div
											class="truncate text-[10px] text-[var(--text-tertiary)]"
											title={t.origin || t.source}
										>
											{t.origin || (t.source === 'builtin' ? 'Built-in' : 'Custom')}
										</div>
									</div>
								</div>
							</td>
							<td class="px-3 py-2 text-xs text-[var(--text-secondary)]">{t.category}</td>
							<td class="hidden px-3 py-2 text-xs text-[var(--text-tertiary)] md:table-cell">
								{t.description}
							</td>
							<td class="px-2 py-2">
								<button
									type="button"
									title="Delete template"
									aria-label={`Delete ${t.name}`}
									class="flex h-7 w-7 items-center justify-center rounded text-[var(--text-tertiary)] hover:bg-[var(--bg-hover)] hover:text-[var(--status-red)]"
									onclick={(e) => {
										e.stopPropagation();
										void deleteTemplate(t);
									}}
								>
									<Trash size={12} />
								</button>
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}

	{#if pageCount > 1}
		<div class="flex items-center justify-end gap-2 text-xs text-[var(--text-tertiary)]">
			<Button variant="ghost" size="sm" disabled={pageNum <= 1} onclick={() => (pageNum -= 1)}>
				Previous
			</Button>
			<span>Page {pageNum} of {pageCount}</span>
			<Button
				variant="ghost"
				size="sm"
				disabled={pageNum >= pageCount}
				onclick={() => (pageNum += 1)}
			>
				Next
			</Button>
		</div>
	{/if}
</div>

{#if selected}
	<Modal
		open={true}
		onclose={() => (selected = null)}
		title={selected.name}
		subtitle={selected.description}
		size="lg"
	>
		<div class="flex flex-col gap-4">
			<div class="flex items-center gap-2">
				<TemplateIcon iconUrl={selected.iconUrl} size={36} />
				<span
					class="rounded px-1.5 py-0.5 text-[10px] font-medium {selected.source === 'builtin'
						? 'bg-[var(--accent-muted)] text-[var(--status-blue)]'
						: 'bg-[var(--bg-table-row)] text-[var(--text-secondary)]'}"
				>
					{selected.origin || (selected.source === 'builtin' ? 'Built-in' : 'Custom')}
				</span>
				<span class="text-[11px] text-[var(--text-tertiary)]">{selected.category}</span>
			</div>
			{#if selected.env?.length}
				<div class="flex flex-col gap-2">
					<span class="text-xs font-medium text-[var(--text-secondary)]">Variables</span>
					<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
						{#each selected.env as ev (ev.key)}
							<label class="flex flex-col gap-1 text-xs">
								<span class="font-medium text-[var(--text-primary)]">
									{ev.label || ev.key}
									{#if ev.required}<span class="text-[var(--status-red)]"> *</span>{/if}
								</span>
								<Input
									type={ev.secret ? 'password' : 'text'}
									bind:value={envValues[ev.key]}
									placeholder={ev.placeholder || ev.default}
									class="text-xs"
								/>
								{#if ev.description}
									<span class="text-[11px] text-[var(--text-tertiary)]">{ev.description}</span>
								{/if}
							</label>
						{/each}
					</div>
				</div>
			{/if}

			<div>
				<Button variant="secondary" size="sm" onclick={runPreview} disabled={previewing}>
					{previewing ? 'Normalizing…' : 'Preview normalized compose'}
				</Button>
			</div>

			{#if selected.notes}
				<div
					class="rounded border border-[var(--border)] bg-[var(--bg-surface)] p-3 text-xs text-[var(--text-secondary)]"
				>
					{selected.notes}
				</div>
			{/if}

			{#if previewError}
				<Banner variant="error" size="sm"><div class="text-xs">{previewError}</div></Banner>
			{/if}

			{#if preview}
				{#if preview.missing?.length}
					<Banner variant="alert" size="sm">
						<div class="text-xs">Missing variables: {preview.missing.join(', ')}</div>
					</Banner>
				{/if}
				{#if preview.warnings?.length}
					<Banner variant="alert" size="sm">
						<div class="flex flex-col gap-1 text-xs">
							{#each preview.warnings as w, i (i)}
								<span>• {w}</span>
							{/each}
						</div>
					</Banner>
				{/if}
				{#if preview.changes?.length}
					<div class="rounded border border-[var(--border)] bg-[var(--bg-surface)] p-3 text-xs">
						<div class="mb-1 font-medium text-[var(--text-secondary)]">Normalizer changes</div>
						{#each preview.changes as c, i (i)}
							<div class="text-[var(--text-tertiary)]">• {c}</div>
						{/each}
					</div>
				{/if}
				<div class="flex flex-col gap-1">
					<span class="text-xs font-medium text-[var(--text-secondary)]">Normalized compose</span>
					<pre
						class="max-h-[220px] overflow-auto rounded border border-[var(--border)] bg-[var(--bg-surface)] p-3 font-mono text-[11px] leading-relaxed text-[var(--text-primary)]">{preview.compose}</pre>
				</div>
			{/if}

			<div
				class="grid grid-cols-1 gap-3 border-t border-[var(--border-subtle)] pt-3 sm:grid-cols-2"
			>
				<label class="flex flex-col gap-1 text-xs">
					<span class="font-medium text-[var(--text-secondary)]">Target project</span>
					<Select
						label=""
						value={targetProject}
						options={projects.map((p) => ({ label: p.name, value: p.id }))}
						onValueChange={(v) => typeof v === 'string' && (targetProject = v)}
						size="sm"
					/>
				</label>
				<label class="flex flex-col gap-1 text-xs">
					<span class="font-medium text-[var(--text-secondary)]">Service name</span>
					<Input bind:value={serviceName} class="text-xs" />
				</label>
			</div>
			{#if deployError}
				<Banner variant="error" size="sm"><div class="text-xs">{deployError}</div></Banner>
			{/if}
		</div>
		{#snippet footer()}
			<Button variant="ghost" size="sm" onclick={() => (selected = null)}>Cancel</Button>
			<Button
				variant="primary"
				size="sm"
				disabled={deploying ||
					!serviceName.trim() ||
					!targetProject ||
					Boolean(preview?.missing?.length)}
				onclick={createFromTemplate}
			>
				{deploying ? 'Creating…' : 'Create & Configure'}
				<ArrowRight size={13} />
			</Button>
		{/snippet}
	</Modal>
{/if}

{#if editorOpen}
	<Modal
		open={true}
		onclose={() => (editorOpen = false)}
		title="Custom template"
		subtitle="Import from a JSON link, upload a file, or paste compose YAML."
		size="lg"
	>
		<div class="flex flex-col gap-3">
			{#if editError}
				<Banner variant="error" size="sm"><div class="text-xs">{editError}</div></Banner>
			{/if}
			{#if importNotice}
				<Banner variant="default" size="sm"><div class="text-xs">{importNotice}</div></Banner>
			{/if}
			<div
				class="flex flex-col gap-1.5 rounded border border-[var(--border)] bg-[var(--bg-surface)] p-3"
			>
				<span class="text-xs font-medium text-[var(--text-secondary)]">
					Import template JSON from URL
				</span>
				<div class="flex flex-wrap items-center gap-2">
					<div class="min-w-[200px] flex-1">
						<Input
							bind:value={editURL}
							placeholder="https://example.com/template.json"
							aria-label="Template JSON URL"
							class="text-xs"
						/>
					</div>
					<Button
						variant="secondary"
						size="sm"
						disabled={importingURL || !editURL.trim()}
						onclick={importFromURL}
					>
						<LinkSimple size={13} />
						{importingURL ? 'Importing…' : 'Import URL'}
					</Button>
				</div>
				<span class="text-[11px] text-[var(--text-tertiary)]">
					Accepts a single template, array, or {'{templates:[...]}'}; public URLs only. Imported
					templates are appended as custom entries.
				</span>
			</div>
			<div class="flex flex-wrap items-center gap-3">
				<label
					class="inline-flex min-h-[28px] cursor-pointer items-center gap-1.5 rounded border border-[var(--border)] px-2.5 text-xs text-[var(--text-secondary)] hover:bg-[var(--bg-hover)]"
				>
					<UploadSimple size={13} /> Upload .json / .yaml
					<input
						type="file"
						accept=".json,.yaml,.yml,application/json,text/yaml"
						class="hidden"
						onchange={handleFile}
					/>
				</label>
				<span class="text-[11px] text-[var(--text-tertiary)]">Max 512 KB</span>
			</div>
			<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
				<label class="flex flex-col gap-1 text-xs">
					<span class="font-medium text-[var(--text-secondary)]">Name</span>
					<Input bind:value={editName} class="text-xs" placeholder="My template" />
				</label>
				<label class="flex flex-col gap-1 text-xs">
					<span class="font-medium text-[var(--text-secondary)]">Category</span>
					<Select
						label=""
						value={editCategory}
						options={categories.filter((c) => c !== 'All').map((c) => ({ label: c, value: c }))}
						onValueChange={(v) => typeof v === 'string' && (editCategory = v)}
						size="sm"
					/>
				</label>
			</div>
			<label class="flex flex-col gap-1 text-xs">
				<span class="font-medium text-[var(--text-secondary)]">Description</span>
				<Input bind:value={editDescription} class="text-xs" />
			</label>
			<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
				<label class="flex flex-col gap-1 text-xs">
					<span class="font-medium text-[var(--text-secondary)]">Origin / collection</span>
					<Input bind:value={editOrigin} class="text-xs" placeholder="My Templates" />
				</label>
				<label class="flex flex-col gap-1 text-xs">
					<span class="font-medium text-[var(--text-secondary)]">Icon URL (optional)</span>
					<Input
						bind:value={editIconUrl}
						class="text-xs"
						placeholder="https://... or /template-icons/app.png"
					/>
				</label>
			</div>
			<label class="flex flex-col gap-1 text-xs">
				<span class="font-medium text-[var(--text-secondary)]">Compose YAML</span>
				<textarea
					bind:value={editCompose}
					rows="8"
					class="w-full rounded border border-[var(--border)] bg-[var(--bg-surface)] p-2 font-mono text-[11px] text-[var(--text-primary)]"
					placeholder="services:\n  app:\n    image: nginx:alpine"></textarea>
			</label>
			<label class="flex flex-col gap-1 text-xs">
				<span class="font-medium text-[var(--text-secondary)]">
					Environment schema (JSON array)
				</span>
				<textarea
					bind:value={editEnvJSON}
					rows="4"
					class="w-full rounded border border-[var(--border)] bg-[var(--bg-surface)] p-2 font-mono text-[11px] text-[var(--text-primary)]"
				></textarea>
			</label>
		</div>
		{#snippet footer()}
			<Button variant="ghost" size="sm" onclick={() => (editorOpen = false)}>Cancel</Button>
			<Button variant="primary" size="sm" disabled={saving} onclick={saveCustom}>
				{saving ? 'Saving…' : 'Save template'}
			</Button>
		{/snippet}
	</Modal>
{/if}

{#if deleteTarget}
	<Modal
		open={true}
		onclose={() => (deleteTarget = null)}
		title="Delete template"
		subtitle={deleteTarget.source === 'builtin'
			? 'This built-in template cannot be restored automatically.'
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
