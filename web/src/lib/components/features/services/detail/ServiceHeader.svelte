<script lang="ts">
	import { goto } from '$app/navigation';
	import { StatusBadge, ConfirmDialog, Checkbox } from '$lib/components/ui';
	import { findPodMembers } from './pod/pod-membership';
	import type { Service, Project } from '$lib/types';
	import { dataStore } from '$lib/data';
	import { Trash, Package, Copy } from 'phosphor-svelte';
	import CloneServiceModal from './CloneServiceModal.svelte';

	interface Props {
		service: Service;
		project: Project;
		onTerminalClick?: () => void;
		onRedeploy?: () => void;
	}

	let { service, project, onTerminalClick, onRedeploy }: Props = $props();

	let deleteConfirmOpen = $state(false);
	let deleteVolumes = $state(false);
	let isDeleting = $state(false);
	let cloneModalOpen = $state(false);

	let podMemberCount = $derived.by(() => {
		if (service.type !== 'pod' && service.runtimeTarget !== 'pod') return 0;
		const count = findPodMembers(service, dataStore.services).length;
		return count || service.workloads?.length || 0;
	});

	let workloadSubtitle = $derived.by(() => {
		if (service.type === 'application') {
			return service.port && service.port > 0
				? `Application · Port ${service.port}`
				: `Application · Background worker`;
		}
		if (service.type === 'compose') {
			const count = service.workloads?.length ?? 1;
			return `Compose · ${count} workload${count > 1 ? 's' : ''}`;
		}
		if (service.type === 'pod') {
			return `Podman Pod · ${podMemberCount} container${podMemberCount === 1 ? '' : 's'}`;
		}
		if (service.type === 'kubernetes') {
			return `Kubernetes YAML · Port ${service.port || 80}`;
		}
		if (service.type === 'quadlet') {
			return `Quadlet (systemd) · Port ${service.port || 8080}`;
		}
		if (service.type === 'database') {
			return service.image
				? `Database · ${service.image.split('/').pop()} · Port ${service.port || 5432}`
				: `Database · Engine not yet selected`;
		}
		return `Container · ${service.image || 'image'} :${service.port || 8080}`;
	});

	async function handleDeleteService() {
		if (isDeleting) return;
		isDeleting = true;
		try {
			await dataStore.deleteService(service.id, deleteVolumes);
			deleteConfirmOpen = false;
			goto(`/projects/${project.id}`);
		} catch (err) {
			console.error('Failed to teardown service:', err);
		} finally {
			isDeleting = false;
		}
	}
</script>

<!-- Clean, spacious Service Header (No redundant duplicate breadcrumbs) -->
<div
	class="flex w-full flex-col gap-4 border-b border-[var(--border)] pb-3 sm:flex-row sm:items-center sm:justify-between"
>
	<div class="flex flex-col gap-1">
		<div class="flex items-center gap-3">
			<h1 class="m-0 text-xl font-semibold text-[var(--text-primary)]">
				{service.name}
			</h1>
			<StatusBadge status={service.status} size="sm" />
		</div>
		<div
			class="flex min-w-0 items-center gap-2 text-xs font-[var(--font-mono)] text-[var(--text-tertiary)]"
		>
			<span class="truncate">{service.id}</span>
			<span class="shrink-0">·</span>
			<span class="truncate">{workloadSubtitle}</span>
		</div>
	</div>

	<!-- Right Badges & Controls -->
	<div class="flex flex-wrap items-center gap-2.5">
		{#if service.type === 'pod' || service.runtimeTarget === 'pod'}
			<div
				class="inline-flex items-center gap-1.5 rounded-full border border-[var(--border)] bg-[var(--bg-surface)] px-3 py-1.5 text-xs font-medium text-[var(--text-primary)]"
			>
				<Package size={14} class="text-[var(--accent)]" />
				<span>
					Podman Pod · {podMemberCount}
					{podMemberCount === 1 ? 'Container' : 'Containers'}
				</span>
			</div>
		{/if}

		<!-- Duplicate Service Button -->
		<button
			type="button"
			onclick={() => (cloneModalOpen = true)}
			class="cursor-pointer rounded-md border border-[var(--border)] bg-[var(--bg-surface)] p-2 text-[var(--text-tertiary)] transition-colors hover:border-[var(--accent)] hover:text-[var(--text-primary)]"
			title="Duplicate service"
			aria-label="Duplicate service"
		>
			<Copy size={15} />
		</button>

		<!-- Delete Service Button -->
		<button
			type="button"
			onclick={() => {
				deleteVolumes = false;
				deleteConfirmOpen = true;
			}}
			class="cursor-pointer rounded-md border border-[var(--border)] bg-[var(--bg-surface)] p-2 text-[var(--text-tertiary)] transition-colors hover:border-[var(--status-red-muted)] hover:bg-[var(--status-red-muted)] hover:text-[var(--status-red)]"
			aria-label="Delete service"
		>
			<Trash size={15} />
		</button>
	</div>
</div>

<!-- Clean, Modular Confirm Dialog for Service Teardown & Deletion -->
<ConfirmDialog
	open={deleteConfirmOpen}
	title={`Delete Service "${service.name}"?`}
	description={`This action cannot be undone. GOPOD will immediately stop and force-remove all running containers/pods, destroy Quadlet systemd service units, purge Caddy reverse proxy routes, and clean up workspace files for ${service.name}.`}
	matchValue={service.name}
	matchLabel="To confirm, type the exact service name below:"
	confirmText="Confirm & Delete"
	isConfirming={isDeleting}
	oncancel={() => (deleteConfirmOpen = false)}
	onconfirm={handleDeleteService}
>
	<!-- Persistent Volumes Option Checkbox -->
	<div
		class="flex cursor-pointer items-start gap-2.5 rounded-md border border-[var(--border)] bg-[var(--bg-surface)] p-3 select-none"
	>
		<Checkbox bind:checked={deleteVolumes} id="delete-volumes" class="mt-0.5" />
		<label for="delete-volumes" class="flex cursor-pointer flex-col gap-0.5">
			<span class="text-xs font-medium text-[var(--text-primary)]">
				Purge persistent storage & volumes
			</span>
			<span class="text-[11px] text-[var(--text-tertiary)]">
				Delete named storage volumes and local databases attached to this service
			</span>
		</label>
	</div>
</ConfirmDialog>

<CloneServiceModal open={cloneModalOpen} {service} onclose={() => (cloneModalOpen = false)} />
