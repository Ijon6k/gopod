<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api } from '$lib/api';
	import type { TemplateItem, TemplatePreview } from '$lib/api/templates/api';
	import { dataStore, projects } from '$lib/data';
	import { Button, Input, Modal, Banner, Select } from '$lib/components/ui';
	import { MagnifyingGlass, UploadSimple, Trash, ArrowRight, Plus } from 'phosphor-svelte';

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
	let editError = $state<string | null>(null);
	let saving = $state(false);

	let filtered = $derived(
		templates.filter((t) => {
			if (category !== 'All' && t.category !== category) return false;
			if (source === 'builtin' && t.source !== 'builtin') return false;
			if (source === 'custom' && t.source !== 'custom') return false;
			if (search.trim()) {
				const q = search.trim().toLowerCase();
				const hay = [t.name, t.description, ...(t.tags ?? [])].join(' ').toLowerCase();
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
		if (filename.endsWith('.json') || text.trimStart().startsWith('{')) {
			try {
				const parsed = JSON.parse(text);
				editName = parsed.name || editName;
				editDescription = parsed.description || editDescription;
				editCategory = parsed.category || editCategory;
				editCompose = parsed.compose || parsed.composeYaml || editCompose;
				editEnvJSON = JSON.stringify(parsed.env || [], null, 2);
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
				tags: [],
				version: '1.0.0'
			});
			editorOpen = false;
			editName = '';
			editDescription = '';
			editCompose = '';
			editEnvJSON = '[]';
			await load();
		} catch (err: any) {
			editError = err?.response?.data || err?.message || 'Failed to save template';
		} finally {
			saving = false;
		}
	}

	async function deleteCustom(t: TemplateItem) {
		if (t.source !== 'custom' || !confirm(`Delete template "${t.name}"?`)) return;
		try {
			await api.templates.remove(t.id);
			await load();
		} catch (err: any) {
			loadError = err?.message || 'Failed to delete template';
		}
	}
</script>

<svelte:head>
	<title>Templates — GOPOD</title>
</svelte:head>

<div class="flex flex-col gap-4">
	<div class="flex flex-wrap items-start justify-between gap-3">
		<div>
			<h1 class="m-0 text-lg font-medium text-[var(--text-primary)]">Templates</h1>
			<p class="m-0 mt-1 text-xs text-[var(--text-tertiary)]">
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

	<div class="flex flex-wrap items-center gap-2">
		<div class="relative min-w-[200px] flex-1">
			<MagnifyingGlass
				size={14}
				class="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-[var(--text-tertiary)]"
			/>
			<Input bind:value={search} placeholder="Search templates..." class="pl-8 text-xs" />
		</div>
		<Select
			label=""
			value={category}
			options={categories.map((c) => ({ label: c, value: c }))}
			onValueChange={(v) => typeof v === 'string' && (category = v)}
			size="sm"
		/>
		<Select
			label=""
			value={source}
			options={[
				{ label: 'All sources', value: 'all' },
				{ label: 'Built-in', value: 'builtin' },
				{ label: 'Custom', value: 'custom' }
			]}
			onValueChange={(v) => typeof v === 'string' && (source = v)}
			size="sm"
		/>
		<div class="flex rounded-[var(--radius-sm)] border border-[var(--border)] p-0.5">
			<button
				type="button"
				class="min-h-[28px] rounded px-2 text-xs {view === 'grid'
					? 'bg-[var(--accent-muted)] text-[var(--text-primary)]'
					: 'text-[var(--text-tertiary)]'}"
				onclick={() => setView('grid')}
			>
				Grid
			</button>
			<button
				type="button"
				class="min-h-[28px] rounded px-2 text-xs {view === 'list'
					? 'bg-[var(--accent-muted)] text-[var(--text-primary)]'
					: 'text-[var(--text-tertiary)]'}"
				onclick={() => setView('list')}
			>
				List
			</button>
		</div>
	</div>

	{#if loading}
		<div class="py-10 text-xs text-[var(--text-tertiary)]">Loading templates…</div>
	{:else if filtered.length === 0}
		<div
			class="rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)] p-8 text-center text-xs text-[var(--text-tertiary)]"
		>
			No templates match these filters.
		</div>
	{:else if view === 'grid'}
		<div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
			{#each paged as t (t.id)}
				<div
					role="button"
					tabindex="0"
					onclick={() => openTemplate(t)}
					onkeydown={(e: KeyboardEvent) => {
						if (e.key === 'Enter' || e.key === ' ') openTemplate(t);
					}}
					class="flex cursor-pointer flex-col gap-2 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)] p-4 text-left transition-colors hover:border-[var(--border-hover)] hover:bg-[var(--bg-hover)]"
				>
					<div class="flex items-start justify-between gap-2">
						<span class="text-sm font-semibold text-[var(--text-primary)]">{t.name}</span>
						<span
							class="rounded px-1.5 py-0.5 text-[10px] font-medium {t.source === 'builtin'
								? 'bg-[var(--accent-muted)] text-[var(--status-blue)]'
								: 'bg-[var(--bg-table-row)] text-[var(--text-secondary)]'}"
						>
							{t.source === 'builtin' ? 'Built-in' : 'Custom'}
						</span>
					</div>
					<p class="m-0 line-clamp-2 text-xs leading-relaxed text-[var(--text-tertiary)]">
						{t.description}
					</p>
					<div class="mt-auto flex items-center justify-between gap-2 pt-1">
						<span class="text-[11px] text-[var(--text-tertiary)]">{t.category}</span>
						<div class="flex items-center gap-1">
							{#if t.source === 'custom'}
								<button
									type="button"
									class="flex h-7 w-7 items-center justify-center rounded text-[var(--text-tertiary)] hover:bg-[var(--bg-hover)] hover:text-[var(--status-red)]"
									title="Delete custom template"
									onclick={(e) => {
										e.stopPropagation();
										void deleteCustom(t);
									}}
								>
									<Trash size={13} />
								</button>
							{/if}
							<ArrowRight size={13} class="text-[var(--text-tertiary)]" />
						</div>
					</div>
				</div>
			{/each}
		</div>
	{:else}
		<div
			class="overflow-x-auto rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)]"
		>
			<table class="w-full border-collapse text-[13px]">
				<thead class="bg-[var(--bg-table-header)]">
					<tr class="border-b border-[var(--border)] text-left text-xs text-[var(--text-tertiary)]">
						<th class="px-3 py-2 font-medium">Name</th>
						<th class="px-3 py-2 font-medium">Category</th>
						<th class="px-3 py-2 font-medium">Source</th>
						<th class="px-3 py-2 font-medium">Description</th>
					</tr>
				</thead>
				<tbody>
					{#each paged as t (t.id)}
						<tr
							class="cursor-pointer border-b border-[var(--border)] bg-[var(--bg-table-row)] hover:bg-[var(--bg-hover)]"
							onclick={() => openTemplate(t)}
						>
							<td class="px-3 py-2 font-medium text-[var(--text-primary)]">{t.name}</td>
							<td class="px-3 py-2 text-[var(--text-secondary)]">{t.category}</td>
							<td class="px-3 py-2 text-[var(--text-secondary)]">{t.source}</td>
							<td class="px-3 py-2 text-[var(--text-tertiary)]">{t.description}</td>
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
					<div>
						<Button variant="secondary" size="sm" onclick={runPreview} disabled={previewing}>
							{previewing ? 'Normalizing…' : 'Preview normalized compose'}
						</Button>
					</div>
				</div>
			{/if}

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
		subtitle="Paste a template JSON or compose YAML, or import a file."
		size="lg"
	>
		<div class="flex flex-col gap-3">
			{#if editError}
				<Banner variant="error" size="sm"><div class="text-xs">{editError}</div></Banner>
			{/if}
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
			<div class="flex items-center gap-2">
				<label
					class="inline-flex min-h-[28px] cursor-pointer items-center gap-1.5 rounded border border-[var(--border)] px-2.5 text-xs text-[var(--text-secondary)] hover:bg-[var(--bg-hover)]"
				>
					<UploadSimple size={13} /> Import .json / .yaml
					<input
						type="file"
						accept=".json,.yaml,.yml,application/json,text/yaml"
						class="hidden"
						onchange={handleFile}
					/>
				</label>
				<span class="text-[11px] text-[var(--text-tertiary)]">
					Max 512 KB, never executed automatically.
				</span>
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
