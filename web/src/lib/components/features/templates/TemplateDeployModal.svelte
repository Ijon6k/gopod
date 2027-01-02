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
	import { ArrowRight } from 'phosphor-svelte';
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

	$effect(() => {
		const current = selected;
		if (!current) return;
		untrack(() => {
			preview = null;
			previewError = null;
			deployError = null;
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
		<div class="flex flex-col gap-4">
			<div class="flex flex-wrap items-center gap-2">
				<TemplateIcon iconUrl={selected.iconUrl} size={40} />
				<Badge variant={selected.source === 'builtin' ? 'info' : 'neutral'}>
					{selected.origin || (selected.source === 'builtin' ? 'GOPOD Catalog' : 'Custom')}
				</Badge>
				<Badge variant="outline">{selected.category}</Badge>
			</div>

			{#if selected.env?.length}
				<div class="flex flex-col gap-2.5">
					<span class="text-[13px] font-medium text-[var(--text-primary)]">Variables</span>
					<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
						{#each selected.env as ev (ev.key)}
							<Field
								label={ev.label || ev.key}
								required={ev.required}
								description={ev.description || undefined}
							>
								{#if ev.secret}
									<PasswordInput
										bind:value={() => envValues[ev.key] ?? '', (v) => (envValues[ev.key] = v)}
										placeholder={ev.placeholder || ev.default}
									/>
								{:else}
									<Input
										type="text"
										bind:value={() => envValues[ev.key] ?? '', (v) => (envValues[ev.key] = v)}
										placeholder={ev.placeholder || ev.default}
									/>
								{/if}
							</Field>
						{/each}
					</div>
				</div>
			{/if}

			<div>
				<Button variant="secondary" size="sm" onclick={runPreview} disabled={previewing}>
					{previewing ? 'Normalizing…' : 'Refresh normalized preview'}
				</Button>
			</div>

			{#if selected.notes}
				<div
					class="rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-surface)] p-3 text-[13px] leading-relaxed text-[var(--text-secondary)]"
				>
					{selected.notes}
				</div>
			{/if}

			{#if previewError}
				<Banner variant="error" size="sm"><div class="text-[13px]">{previewError}</div></Banner>
			{/if}

			{#if preview}
				{#if preview.missing?.length}
					<Banner variant="alert" size="sm">
						<div class="text-[13px]">Missing variables: {preview.missing.join(', ')}</div>
					</Banner>
				{/if}
				{#if preview.warnings?.length}
					<Banner variant="alert" size="sm">
						<div class="flex flex-col gap-1 text-[13px]">
							{#each preview.warnings as w, i (i)}
								<span>• {w}</span>
							{/each}
						</div>
					</Banner>
				{/if}
				{#if preview.changes?.length}
					<div
						class="rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-surface)] p-3 text-[13px]"
					>
						<div class="mb-1 font-medium text-[var(--text-primary)]">Normalizer changes</div>
						{#each preview.changes as c, i (i)}
							<div class="text-[var(--text-secondary)]">• {c}</div>
						{/each}
					</div>
				{/if}
				<div class="flex flex-col gap-1.5">
					<span class="text-[13px] font-medium text-[var(--text-primary)]">Normalized compose</span>
					<pre
						class="max-h-[240px] overflow-auto rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-surface)] p-3 font-mono text-xs leading-relaxed text-[var(--text-primary)]">{preview.compose}</pre>
				</div>
			{/if}

			<div
				class="grid grid-cols-1 gap-3 border-t border-[var(--border-subtle)] pt-3 sm:grid-cols-2"
			>
				<Field label="Target project">
					<Select
						label=""
						bind:value={targetProject}
						options={projects.map((p) => ({ label: p.name, value: p.id }))}
						size="sm"
					/>
				</Field>
				<Field label="Service name">
					<Input bind:value={serviceName} />
				</Field>
			</div>

			{#if deployError}
				<Banner variant="error" size="sm"><div class="text-[13px]">{deployError}</div></Banner>
			{/if}
		</div>

		{#snippet footer()}
			<Button variant="ghost" size="sm" onclick={onClose}>Cancel</Button>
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
				<ArrowRight size={14} />
			</Button>
		{/snippet}
	</Modal>
{/if}
