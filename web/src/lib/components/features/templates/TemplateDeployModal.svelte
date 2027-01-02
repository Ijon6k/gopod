<script lang="ts">
	import { untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { api } from '$lib/api';
	import type { TemplateItem, TemplatePreview } from '$lib/api/templates/api';
	import {
		Badge,
		Banner,
		Button,
		Field,
		Input,
		Modal,
		PasswordInput,
		Select
	} from '$lib/components/ui';
	import { dataStore, projects } from '$lib/data';
	import { ArrowRight, ArrowsClockwise, CaretDown, Info } from 'phosphor-svelte';
	import TemplateIcon from './TemplateIcon.svelte';

	interface Props {
		template: TemplateItem | null;
		initialProject?: string;
		onClose: () => void;
	}

	let { template: selected, initialProject = '', onClose }: Props = $props();

	let envValues = $state<Record<string, string>>({});
	let preview = $state<TemplatePreview | null>(null);
	let previewError = $state<string | null>(null);
	let previewing = $state(false);
	let deploying = $state(false);
	let deployError = $state<string | null>(null);
	let targetProject = $state('');
	let serviceName = $state('');
	let notesOpen = $state(false);

	let requiredCount = $derived((selected?.env ?? []).filter((ev) => ev.required).length);
	let missingRequired = $derived(
		(selected?.env ?? [])
			.filter((ev) => ev.required && !(envValues[ev.key] ?? '').trim())
			.map((ev) => ev.key)
	);

	let effectiveMissing = $derived.by(() => {
		if (!selected) return [];
		if (selected.env?.length) return missingRequired;
		return preview?.missing ?? [];
	});

	$effect(() => {
		const current = selected;
		if (!current) return;
		untrack(() => {
			preview = null;
			previewError = null;
			deployError = null;
			notesOpen = false;
			const nextEnv: Record<string, string> = {};
			for (const ev of current.env ?? []) nextEnv[ev.key] = ev.default ?? '';
			envValues = nextEnv;
			serviceName = current.name
				.toLowerCase()
				.replace(/[^a-z0-9]+/g, '-')
				.replace(/^-|-$/g, '');
			targetProject = initialProject || projects[0]?.id || '';
			void runPreview(current.id, nextEnv);
		});
	});

	async function runPreview(templateId?: string, envOverride?: Record<string, string>) {
		const id = templateId ?? selected?.id;
		if (!id) return;
		const env = envOverride ?? envValues;
		previewing = true;
		previewError = null;
		try {
			preview = await api.templates.preview({ templateId: id, env });
		} catch (err: unknown) {
			preview = null;
			previewError = (err as { message?: string })?.message || 'Preview failed';
		} finally {
			previewing = false;
		}
	}

	async function createFromTemplate() {
		if (!selected || !targetProject || !serviceName.trim() || deploying) return;
		if (effectiveMissing.length > 0) return;
		deploying = true;
		deployError = null;
		try {
			const result = await api.templates.preview({ templateId: selected.id, env: envValues });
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
			onClose();
			await goto(`/projects/${targetProject}/services/${id}`);
		} catch (err: unknown) {
			deployError =
				(err as { message?: string })?.message || 'Failed to create service from template';
		} finally {
			deploying = false;
		}
	}
</script>

{#if selected}
	<Modal
		open={true}
		onclose={onClose}
		title={selected.name}
		subtitle={selected.description}
		size="lg"
	>
		<div class="flex flex-col gap-5">
			<!-- Identity & metadata strip -->
			<div
				class="flex flex-wrap items-center justify-between gap-3 rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3.5 py-2.5"
			>
				<div class="flex flex-wrap items-center gap-2.5">
					<TemplateIcon iconUrl={selected.iconUrl} size={32} />
					<Badge variant={selected.source === 'builtin' ? 'info' : 'neutral'} class="text-[11px]">
						{selected.origin || (selected.source === 'builtin' ? 'GOPOD Catalog' : 'Custom')}
					</Badge>
					<Badge variant="outline" class="text-[11px]">{selected.category}</Badge>
				</div>
				{#if selected.env?.length}
					<span class="text-xs text-[var(--text-tertiary)] tabular-nums">
						{selected.env.length} variable{selected.env.length === 1 ? '' : 's'}
						{#if requiredCount > 0}
							· <span class="text-[var(--text-secondary)]">{requiredCount} required</span>
						{/if}
					</span>
				{/if}
			</div>

			<!-- Setup notes (collapsible so modal stays scannable) -->
			{#if selected.notes}
				<div
					class="overflow-hidden rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-surface)]"
				>
					<button
						type="button"
						onclick={() => (notesOpen = !notesOpen)}
						aria-expanded={notesOpen}
						class="flex w-full cursor-pointer items-center justify-between gap-2 border-0 bg-transparent px-3.5 py-2.5 text-left text-xs font-medium text-[var(--text-secondary)] transition-colors hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]"
					>
						<span class="inline-flex items-center gap-2">
							<Info size={14} class="text-[var(--accent)]" />
							Setup notes &amp; tips
						</span>
						<CaretDown size={14} class="transition-transform {notesOpen ? 'rotate-180' : ''}" />
					</button>
					{#if notesOpen}
						<div
							class="border-t border-[var(--border-subtle)] px-3.5 py-3 text-xs leading-relaxed text-[var(--text-secondary)]"
						>
							{selected.notes}
						</div>
					{/if}
				</div>
			{/if}

			<!-- Variables -->
			{#if selected.env?.length}
				<div class="flex flex-col gap-3">
					<div class="flex items-center justify-between gap-2">
						<span class="text-[13px] font-semibold text-[var(--text-primary)]">Variables</span>
						{#if effectiveMissing.length > 0}
							<Badge variant="warning" class="text-[11px] tabular-nums">
								{effectiveMissing.length} required missing
							</Badge>
						{/if}
					</div>
					<div class="grid grid-cols-1 items-start gap-3.5 sm:grid-cols-2">
						{#each selected.env as ev (ev.key)}
							{#if ev.secret}
								<PasswordInput
									bind:value={() => envValues[ev.key] ?? '', (v) => (envValues[ev.key] = v)}
									label={ev.label || ev.key}
									required={ev.required}
									description={ev.description || undefined}
									placeholder={ev.placeholder || ev.default}
									size="sm"
									class="font-mono text-xs"
								/>
							{:else}
								<Field
									label={ev.label || ev.key}
									required={ev.required}
									description={ev.description || undefined}
								>
									<Input
										type="text"
										bind:value={() => envValues[ev.key] ?? '', (v) => (envValues[ev.key] = v)}
										placeholder={ev.placeholder || ev.default}
										class="font-mono text-xs"
									/>
								</Field>
							{/if}
						{/each}
					</div>
				</div>
			{/if}

			<!-- Target & Naming -->
			<div
				class="grid grid-cols-1 items-start gap-3.5 border-t border-[var(--border-subtle)] pt-4 sm:grid-cols-2"
			>
				<Field label="Target project" required={true}>
					<Select
						label=""
						bind:value={targetProject}
						options={projects.map((p) => ({ label: p.name, value: p.id }))}
						size="sm"
					/>
				</Field>
				<Field label="Service name" required={true}>
					<Input bind:value={serviceName} class="text-xs" />
				</Field>
			</div>

			<!-- Preview section -->
			<div class="flex flex-col gap-2.5 border-t border-[var(--border-subtle)] pt-4">
				<div class="flex items-center justify-between gap-2">
					<span class="text-[13px] font-semibold text-[var(--text-primary)]">
						Normalized compose preview
					</span>
					<Button
						variant="secondary"
						size="sm"
						onclick={() => runPreview()}
						disabled={previewing}
						class="gap-1.5"
					>
						<ArrowsClockwise size={13} class={previewing ? 'animate-spin' : ''} />
						{previewing ? 'Normalizing…' : 'Refresh preview'}
					</Button>
				</div>
				<p class="m-0 text-xs text-[var(--text-tertiary)]">
					Environment values are stored encrypted in the Environment tab; Compose keeps
					<code class="font-mono">$&#123;VAR&#125;</code> references.
				</p>

				{#if previewError}
					<Banner variant="error" size="sm"><div class="text-xs">{previewError}</div></Banner>
				{/if}

				{#if effectiveMissing.length > 0}
					<Banner variant="alert" size="sm">
						<div class="text-xs">
							Missing required variables: <span class="font-mono">
								{effectiveMissing.join(', ')}
							</span>
						</div>
					</Banner>
				{/if}

				{#if preview?.warnings?.length}
					<Banner variant="alert" size="sm">
						<div class="flex flex-col gap-1 text-xs">
							{#each preview.warnings as w, i (i)}
								<span>• {w}</span>
							{/each}
						</div>
					</Banner>
				{/if}

				{#if preview?.changes?.length}
					<div
						class="rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2.5 text-xs"
					>
						<div class="mb-1 font-medium text-[var(--text-primary)]">Normalizer changes</div>
						<div class="flex flex-col gap-0.5 text-[var(--text-secondary)]">
							{#each preview.changes as c, i (i)}
								<div>• {c}</div>
							{/each}
						</div>
					</div>
				{/if}

				{#if preview}
					<pre
						class="m-0 max-h-[220px] overflow-auto rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-shell)] p-3 font-mono text-xs leading-relaxed text-[var(--text-primary)]">{preview.compose}</pre>
				{/if}
			</div>

			{#if deployError}
				<Banner variant="error" size="sm"><div class="text-xs">{deployError}</div></Banner>
			{/if}
		</div>

		{#snippet footer()}
			<Button variant="ghost" size="sm" onclick={onClose}>Cancel</Button>
			<Button
				variant="primary"
				size="sm"
				disabled={deploying || !serviceName.trim() || !targetProject || effectiveMissing.length > 0}
				onclick={createFromTemplate}
			>
				{deploying ? 'Creating…' : 'Create & Configure'}
				<ArrowRight size={14} />
			</Button>
		{/snippet}
	</Modal>
{/if}
