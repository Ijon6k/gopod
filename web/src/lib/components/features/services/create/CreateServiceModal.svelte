<script lang="ts">
	import { goto } from '$app/navigation';
	import { Button, Input, Field, Select, Banner } from '$lib/components/ui';
	import { Modal } from '$lib/components/ui';
	import { dataStore, projects } from '$lib/data';
	import type { Service, ServiceType } from '$lib/types';
	import WorkloadTypeSelector, { type WorkloadChoice } from './WorkloadTypeSelector.svelte';
	import { ArrowRight, CaretDown } from 'phosphor-svelte';
	import { serializePodK8sYaml } from '$lib/parsers/pod-ports';

	interface Props {
		projectId?: string;
		open?: boolean;
		inline?: boolean;
		initialType?: WorkloadChoice;
		onclose?: () => void;
	}

	let {
		projectId = '',
		open = $bindable(true),
		inline = false,
		initialType = 'application',
		onclose
	}: Props = $props();

	let projectOverride = $state<string | null>(null);
	let selectedProjectId = $derived(projectOverride ?? (projectId || projects[0]?.id || ''));
	let selectedType = $state<WorkloadChoice>('application');
	let stackSubtype = $state<'compose' | 'kubernetes' | 'pod'>('compose');
	let showMore = $state(false);
	let serviceName = $state('');
	let serviceDescription = $state('');
	let servicePort = $state('');
	let isCreating = $state(false);
	let createError = $state<string | null>(null);

	$effect(() => {
		if (initialType) selectedType = initialType;
	});

	let isFormValid = $derived(serviceName.trim().length > 0 && selectedProjectId !== '');

	function slugify(text: string) {
		return text
			.toLowerCase()
			.trim()
			.replace(/[^a-z0-9_-]/g, '-')
			.replace(/-+/g, '-');
	}

	async function handleCreate() {
		if (!isFormValid || isCreating) return;
		isCreating = true;
		createError = null;

		const targetProj = selectedProjectId;
		const sName = serviceName.trim();
		const sSlug = slugify(sName);
		const randomSuffix =
			typeof crypto !== 'undefined' && crypto.getRandomValues
				? Array.from(crypto.getRandomValues(new Uint8Array(3)))
						.map((b) => b.toString(16).padStart(2, '0'))
						.join('')
				: Math.random().toString(36).substring(2, 8);
		const internalId = `${targetProj}-${sSlug}-${randomSuffix}`;
		const desc = serviceDescription.trim();

		let newService: Service;

		if (selectedType === 'application') {
			newService = {
				id: internalId,
				projectId: targetProj,
				name: sName,
				type: 'application',
				status: 'stopped',
				source: '',
				sourceType: 'git',
				branch: 'main',
				buildType: 'railpack',
				runtimeTarget: 'standalone',
				autoDeploy: true,
				port: servicePort.trim() ? parseInt(servicePort.trim(), 10) || 0 : 0,
				cpu: 0,
				memory: 0,
				restartPolicy: 'always',
				health: 'healthy',
				replicas: 1,
				description: desc || 'Application deployed from Git repository',
				envVars: [{ key: 'NODE_ENV', value: 'production', secret: false }],
				deployments: [],
				createdAt: new Date().toISOString()
			};
		} else if (selectedType === 'quadlet') {
			const defaultUnit = `[Unit]
Description=${sName} Quadlet Service
After=network-online.target

[Container]
Image=docker.io/library/nginx:alpine
PublishPort=8080:80
AutoUpdate=registry

[Service]
Restart=always

[Install]
WantedBy=default.target`;

			newService = {
				id: internalId,
				projectId: targetProj,
				name: sName,
				type: 'quadlet',
				sourceType: 'quadlet',
				status: 'stopped',
				source: `${sSlug}.container`,
				image: 'docker.io/library/nginx:alpine',
				port: 8080,
				hostPort: 8080,
				cpu: 0,
				memory: 0,
				restartPolicy: 'always',
				health: 'healthy',
				replicas: 1,
				description: desc || 'Declarative systemd Quadlet service unit',
				quadletConfig: defaultUnit,
				runtimeTarget: 'quadlet',
				envVars: [],
				deployments: [],
				createdAt: new Date().toISOString()
			};
		} else if (selectedType === 'database') {
			newService = {
				id: internalId,
				projectId: targetProj,
				name: sName,
				type: 'database',
				status: 'stopped',
				source: '',
				sourceType: 'image',
				image: '',
				port: 0,
				cpu: 0,
				memory: 0,
				restartPolicy: 'always',
				health: 'healthy',
				replicas: 1,
				description: desc || 'Dedicated database instance',
				envVars: [],
				advanced: {
					runtime: { userNamespace: '', devices: [] },
					lifecycle: {
						restartPolicy: 'always'
					},
					security: {
						privileged: false,
						selinuxLabel: '',
						capAdd: [],
						capDrop: [],
						noNewPrivileges: true
					},
					storage: {
						volumes: [{ source: `${sSlug}-data`, target: '/data', options: 'Z' }]
					},
					resources: { pidsLimit: 0, swapLimit: '0' }
				},
				deployments: [],
				createdAt: new Date().toISOString()
			};
		} else {
			const realType: ServiceType =
				stackSubtype === 'pod' ? 'pod' : stackSubtype === 'kubernetes' ? 'kubernetes' : 'compose';
			newService = {
				id: internalId,
				projectId: targetProj,
				name: sName,
				type: realType,
				sourceType: realType,
				status: 'stopped',
				runtimeTarget: realType === 'pod' ? 'pod' : 'standalone',
				source: realType === 'compose' ? 'compose.yaml' : 'manifest.yaml',
				port: 0,
				cpu: 0,
				memory: 0,
				restartPolicy: 'always',
				health: 'healthy',
				replicas: 1,
				composeYaml:
					realType === 'compose'
						? `version: "3.8"\nservices:\n  ${sSlug || 'app'}:\n    image: nginx:alpine\n    ports:\n      - "8080:80"\n    restart: always`
						: '',
				composePath: realType === 'compose' ? 'docker-compose.yml' : undefined,
				k8sYaml:
					realType === 'pod'
						? serializePodK8sYaml(sSlug || 'pod', [])
						: realType === 'kubernetes'
							? `apiVersion: v1\nkind: Pod\nmetadata:\n  name: ${sSlug || 'app'}\nspec:\n  containers:\n    - name: ${sSlug || 'app'}\n      image: docker.io/library/nginx:alpine\n      ports:\n        - containerPort: 80\n`
							: '',
				workloads:
					realType === 'pod'
						? []
						: [{ name: sSlug || 'app', image: 'nginx:alpine', status: 'stopped' }],
				envVars: [],
				deployments: [],
				createdAt: new Date().toISOString()
			};
		}

		try {
			await dataStore.addService(newService);
			open = false;
			onclose?.();
			await goto(`/projects/${targetProj}/services/${newService.id}`);
		} catch (err: any) {
			createError = err?.message || 'Failed to create service';
		} finally {
			isCreating = false;
		}
	}

	function handleCancel() {
		open = false;
		onclose?.();
		if (inline) {
			goto(projectId ? `/projects/${projectId}` : '/projects');
		}
	}
</script>

{#snippet formBody()}
	<div class="flex flex-col gap-4">
		{#if createError}
			<Banner variant="error" size="sm">
				<div class="text-xs">
					<span class="font-medium">Failed to create service:</span>
					<span>{createError}</span>
				</div>
			</Banner>
		{/if}

		{#if projects.length === 0}
			<Banner variant="alert" size="sm">
				<div class="text-xs">
					<span class="font-medium">No project available:</span>
					<span>create a project before adding a service.</span>
				</div>
			</Banner>
		{:else}
			<Select
				id="create-target-project"
				label="Project"
				value={selectedProjectId}
				options={projects.map((p) => ({ label: p.name, value: p.id }))}
				onValueChange={(val) => {
					if (typeof val === 'string') projectOverride = val;
				}}
				size="sm"
			/>
		{/if}

		<WorkloadTypeSelector selected={selectedType} onselect={(t) => (selectedType = t)} />
		<div
			class="flex flex-wrap items-center justify-between gap-2 rounded-[var(--radius-sm)] border border-dashed border-[var(--border)] px-3 py-2"
		>
			<span class="text-xs text-[var(--text-tertiary)]">
				Start from a Compose template instead?
			</span>
			<Button
				variant="secondary"
				size="sm"
				onclick={() => {
					open = false;
					onclose?.();
					goto(selectedProjectId ? `/templates?project=${selectedProjectId}` : '/templates');
				}}
			>
				Browse templates
			</Button>
		</div>

		{#if selectedType === 'compose'}
			<div class="flex flex-col gap-1.5">
				<span class="text-xs font-medium text-[var(--text-secondary)]">Manifest type</span>
				<div class="grid grid-cols-3 gap-1.5">
					{#each [{ id: 'compose', label: 'Compose' }, { id: 'kubernetes', label: 'Kubernetes' }, { id: 'pod', label: 'Pod' }] as s (s.id)}
						<button
							type="button"
							onclick={() => (stackSubtype = s.id as 'compose' | 'kubernetes' | 'pod')}
							aria-pressed={stackSubtype === s.id}
							class="min-h-[34px] cursor-pointer rounded-[var(--radius-sm)] border px-2 text-xs font-medium transition-colors {stackSubtype ===
							s.id
								? 'border-[var(--accent)] bg-[var(--accent-muted)] text-[var(--text-primary)]'
								: 'border-[var(--border)] bg-[var(--bg-panel)] text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'}"
						>
							{s.label}
						</button>
					{/each}
				</div>
			</div>
		{/if}

		<Field label="Service Name" required>
			<Input
				id="create-svc-name"
				bind:value={serviceName}
				placeholder="e.g. api-gateway, cache, or media-server"
				class="text-xs"
				onkeydown={(e: KeyboardEvent) => {
					if (e.key === 'Enter') handleCreate();
				}}
			/>
		</Field>

		<div>
			<button
				type="button"
				onclick={() => (showMore = !showMore)}
				aria-expanded={showMore}
				class="flex min-h-[28px] cursor-pointer items-center gap-1 rounded px-1 text-xs text-[var(--text-tertiary)] transition-colors hover:text-[var(--text-primary)]"
			>
				<CaretDown size={12} class="transition-transform {showMore ? 'rotate-180' : ''}" />
				More options
			</button>
			{#if showMore}
				<div class="mt-2 grid grid-cols-1 gap-3 sm:grid-cols-2">
					<Field label="Description (Optional)">
						<Input
							id="create-svc-desc"
							bind:value={serviceDescription}
							placeholder="Short description"
							class="text-xs"
						/>
					</Field>
					{#if selectedType === 'application'}
						<Field label="Container Port (Optional)">
							<Input
								id="create-svc-port"
								bind:value={servicePort}
								placeholder="e.g. 80, 8080"
								class="text-xs font-[var(--font-mono)]"
							/>
						</Field>
					{/if}
				</div>
			{/if}
		</div>
	</div>
{/snippet}

{#snippet formFooter()}
	<Button variant="ghost" size="sm" onclick={handleCancel} disabled={isCreating}>Cancel</Button>
	<Button variant="primary" size="sm" disabled={!isFormValid || isCreating} onclick={handleCreate}>
		{#if isCreating}
			Creating…
		{:else}
			Create & Configure <ArrowRight size={13} />
		{/if}
	</Button>
{/snippet}

{#if open}
	{#if inline}
		<div class="flex w-full max-w-[620px] flex-col gap-5">
			<div>
				<h1 class="m-0 mb-1 text-lg font-medium text-[var(--text-primary)]">Create Service</h1>
				<p class="m-0 text-xs text-[var(--text-tertiary)]">
					Pick a workload type and name it. Source details come next.
				</p>
			</div>
			{@render formBody()}
			<div class="flex items-center justify-end gap-2 border-t border-[var(--border-subtle)] pt-3">
				{@render formFooter()}
			</div>
		</div>
	{:else}
		<Modal
			open={true}
			onclose={handleCancel}
			title="Create Service"
			subtitle="Pick a workload type and name it. Source details come next."
			size="md"
		>
			{@render formBody()}
			{#snippet footer()}
				{@render formFooter()}
			{/snippet}
		</Modal>
	{/if}
{/if}
