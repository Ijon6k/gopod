<script lang="ts">
	import type { Service } from '$lib/types';
	import DeploySettingsCard from '../DeploySettingsCard.svelte';
	import ComposeEditorCard from '../ComposeEditorCard.svelte';
	import PodWorkspaceCard from '../PodWorkspaceCard.svelte';
	import ApplicationConfigCard from '../ApplicationConfigCard.svelte';
	import DatabaseCredentialsCard from '../DatabaseCredentialsCard.svelte';
	import DatabaseSetupCatalog from '../DatabaseSetupCatalog.svelte';
	import QuadletOverviewCard from '../QuadletOverviewCard.svelte';
	import AddCredentialModal from '../modals/AddCredentialModal.svelte';

	interface Props {
		service: Service;
		onNavigateTab?: (tabId: string) => void;
		onTerminalClick?: () => void;
		onRedeploy?: () => void;
	}

	let { service, onNavigateTab, onTerminalClick, onRedeploy }: Props = $props();

	let credentialModalOpen = $state(false);
	let credentialInitialTab = $state<'ssh' | 'registry' | 'git'>('ssh');
	let isChangingEngine = $state(false);

	function handleOpenCredentialModal(type: 'ssh' | 'registry' | 'git') {
		credentialInitialTab = type;
		credentialModalOpen = true;
	}
</script>

<div class="flex w-full flex-col gap-4">
	<!-- 1. Operational Action Bar at top of General tab (hidden if engine setup is active) -->
	{#if service.type !== 'database' || (service.image && !isChangingEngine)}
		<DeploySettingsCard
			{service}
			{onTerminalClick}
			{onRedeploy}
			onOpenQuadlet={() => onNavigateTab?.('quadlet')}
		/>
	{/if}

	<!-- 2. Main Workload Body depending on Type -->
	{#if service.type === 'pod' || service.type === 'kubernetes'}
		<!-- First-Class Pod Multi-Container Workspace (Visual Studio & Kubernetes Manifest) -->
		<PodWorkspaceCard {service} />
	{:else if service.type === 'compose'}
		<!-- First-Class Docker / Podman Compose Manifest -->
		<ComposeEditorCard {service} onOpenCredentialModal={handleOpenCredentialModal} />
	{:else if service.type === 'database'}
		<!-- First-Class Dedicated Database Instance -->
		{#if !service.image || isChangingEngine}
			<DatabaseSetupCatalog
				{service}
				onConfigured={() => (isChangingEngine = false)}
				onCancel={service.image ? () => (isChangingEngine = false) : undefined}
			/>
		{:else}
			<DatabaseCredentialsCard
				{service}
				{onRedeploy}
				onChangeEngine={() => (isChangingEngine = true)}
			/>
		{/if}
	{:else if service.type === 'quadlet'}
		<!-- Declarative Systemd Quadlet Overview (replaces misleading single-container form) -->
		<QuadletOverviewCard
			{service}
			onOpenQuadlet={() => onNavigateTab?.('quadlet')}
			onOpenContainers={() => onNavigateTab?.('containers')}
			onOpenEnvironment={() => onNavigateTab?.('environment')}
		/>
	{:else}
		<!-- Standard Application / Image / Container Workloads (Unified Kumo UI) -->
		<ApplicationConfigCard {service} onOpenCredentialModal={handleOpenCredentialModal} />
	{/if}
</div>

<!-- Modal to add SSH key or Registry in-context without leaving page -->
<AddCredentialModal bind:open={credentialModalOpen} initialTab={credentialInitialTab} />
