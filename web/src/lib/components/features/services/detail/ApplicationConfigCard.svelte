<script lang="ts">
	import type { Service } from '$lib/types';
	import { useKumoToastManager } from 'kumo-svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import { errorToastOptions } from '$lib/utils/toast';
	import { untrack } from 'svelte';
	import { dataStore } from '$lib/data';
	import { Check, ArrowClockwise } from 'phosphor-svelte';
	import SourceBuildConfig from './config/SourceBuildConfig.svelte';
	import ServicePortConfig from './config/ServicePortConfig.svelte';
	import ServiceAdvancedConfig from './config/ServiceAdvancedConfig.svelte';
	import GitWebhookSection from './config/GitWebhookSection.svelte';

	interface Props {
		service: Service;
		onOpenCredentialModal?: (type: 'ssh' | 'registry' | 'git') => void;
	}

	let { service, onOpenCredentialModal }: Props = $props();

	const toast = useKumoToastManager();

	// 1. Source & Build State
	let sourceType = $state<'git' | 'image' | 'drop'>('git');
	let repoUrl = $state('');
	let branch = $state('main');
	let buildType = $state<'railpack' | 'dockerfile' | 'nixpacks' | 'static'>('railpack');
	let buildPath = $state('/');
	let dockerfilePath = $state('./Dockerfile');
	let publishDir = $state('dist');
	let installCmd = $state('');
	let buildCmd = $state('');
	let startCmd = $state('');
	let spaOutput = $state(false);
	let githubAppId = $state('');
	let githubOwner = $state('');
	let githubRepo = $state('');
	let sshKeyId = $state('');
	let gitCredentialId = $state('');
	let buildArgsText = $state('');
	let webhookProvider = $state<'' | 'github' | 'gitlab' | 'gitea'>('');
	let rawImageName = $state('');
	let selectedRegistry = $state('docker.io');
	let dropFileName = $state<string | null>(null);

	// 2. Port & Networking State
	let containerPort = $state('');
	let hostPort = $state('');
	let hostIp = $state('0.0.0.0');

	// 3. Triggers & Runtime
	let showAdvanced = $state(false);
	let runtimeTarget = $state<'standalone' | 'pod' | 'quadlet'>('standalone');
	let podName = $state('');
	let autoDeploy = $state(true);
	let watchPaths = $state('');

	let isSaving = $state(false);
	let saveStatus = $state<'idle' | 'saved'>('idle');

	let resolvedImage = $derived.by(() => {
		const clean = rawImageName.trim();
		if (!clean) return '';
		if (clean.includes('/') && (clean.startsWith('http') || clean.split('/')[0].includes('.'))) {
			return clean;
		}
		if (selectedRegistry === 'docker.io') {
			return clean.includes('/') ? `docker.io/${clean}` : `docker.io/library/${clean}`;
		}
		if (selectedRegistry === 'ghcr.io') return `ghcr.io/${clean}`;
		if (selectedRegistry === 'quay.io') return `quay.io/${clean}`;
		const customReg = dataStore.registries.find((r) => r.id === selectedRegistry);
		if (customReg) {
			const cleanUrl = customReg.url.replace(/^https?:\/\//, '').replace(/\/$/, '');
			return `${cleanUrl}/${clean}`;
		}
		return clean;
	});

	let initializedFor = $state('');

	$effect(() => {
		if (initializedFor === service.id) return;
		initializedFor = service.id;
		untrack(() => {
			sourceType =
				service.sourceType === 'image' || service.sourceType === 'drop'
					? service.sourceType
					: service.image
						? 'image'
						: 'git';
			repoUrl = service.source || '';
			branch = service.branch || 'main';
			buildType =
				service.buildType === 'railpack' ||
				service.buildType === 'nixpacks' ||
				service.buildType === 'static' ||
				service.buildType === 'dockerfile'
					? service.buildType
					: 'dockerfile';
			buildPath = service.buildPath || '/';
			dockerfilePath = service.dockerfilePath || './Dockerfile';
			publishDir = service.publishDir || 'dist';
			installCmd = service.installCmd || '';
			buildCmd = service.buildCmd || '';
			startCmd = service.startCmd || '';
			spaOutput = Boolean(service.spaOutput);
			githubAppId = service.githubAppId || '';
			githubOwner = service.githubOwner || '';
			githubRepo = service.githubRepo || '';
			sshKeyId = service.sshKeyId || '';
			gitCredentialId = service.gitCredentialId || '';
			buildArgsText = (service.buildArgs ?? []).join('\n');
			webhookProvider =
				service.webhookProvider === 'gitlab' ||
				service.webhookProvider === 'gitea' ||
				service.webhookProvider === 'github'
					? service.webhookProvider
					: '';

			rawImageName = service.image || '';
			if (service.image) {
				if (service.image.includes('ghcr.io/')) selectedRegistry = 'ghcr.io';
				else if (service.image.includes('quay.io/')) selectedRegistry = 'quay.io';
				else selectedRegistry = 'docker.io';
			}

			containerPort = service.port ? String(service.port) : '';
			hostPort = service.hostPort ? String(service.hostPort) : '';
			hostIp = service.hostIp === '127.0.0.1' ? '127.0.0.1' : '0.0.0.0';

			runtimeTarget =
				service.runtimeTarget === 'quadlet'
					? 'quadlet'
					: service.inPod || service.runtimeTarget === 'pod'
						? 'pod'
						: 'standalone';
			podName = service.podId || (dataStore.pods[0]?.name ?? '');
			autoDeploy = service.autoDeploy ?? true;
			watchPaths = service.watchPaths || '';
		});
	});

	function parseBuildArgs(raw: string): string[] {
		return raw
			.split(/\r?\n/)
			.map((line) => line.trim())
			.filter(Boolean);
	}

	function clearDeclarativeWorkloadConfig() {
		service.composeYaml = '';
		service.k8sYaml = '';
		if (service.type === 'quadlet' || service.runtimeTarget === 'quadlet') return;
		service.quadletConfig = '';
	}

	async function handleSave() {
		isSaving = true;
		try {
			if (sourceType === 'git') {
				if (!repoUrl.trim()) {
					toast.add(
						errorToastOptions(
							'Repository URL is required',
							'Specify a Git clone URL or select a repository from your GitHub App.'
						)
					);
					return;
				}
				const buildArgs = parseBuildArgs(buildArgsText);
				const invalidArg = buildArgs.find((arg) => {
					const separator = arg.indexOf('=');
					if (separator <= 0) return true;
					return /\s/.test(arg.slice(0, separator).trim());
				});
				if (invalidArg) {
					toast.add(
						errorToastOptions(
							'Invalid build argument',
							`"${invalidArg}" must use the KEY=VALUE form.`
						)
					);
					return;
				}
				service.sourceType = 'git';
				service.source = repoUrl.trim();
				service.branch = branch.trim() || 'main';
				service.buildType = buildType;
				service.buildPath = buildPath.trim() || '/';
				service.dockerfilePath = dockerfilePath.trim() || './Dockerfile';
				service.publishDir = publishDir.trim() || 'dist';
				service.installCmd = installCmd.trim() || undefined;
				service.buildCmd = buildCmd.trim() || undefined;
				service.startCmd = startCmd.trim() || undefined;
				service.spaOutput = spaOutput;
				service.githubAppId = githubAppId || undefined;
				service.githubOwner = githubOwner || undefined;
				service.githubRepo = githubRepo || undefined;
				service.sshKeyId = githubAppId ? undefined : sshKeyId || undefined;
				service.gitCredentialId = githubAppId ? undefined : gitCredentialId || undefined;
				service.buildArgs = buildArgs;
				service.webhookProvider = webhookProvider;
				service.image = undefined;
			} else if (sourceType === 'image') {
				if (!rawImageName.trim()) {
					toast.add(
						errorToastOptions('Container image is required', 'Specify an image name to deploy.')
					);
					return;
				}
				service.sourceType = 'image';
				service.image = resolvedImage;
				service.source = undefined;
			} else {
				service.sourceType = 'drop';
			}

			if (containerPort.trim()) {
				const cp = parseInt(containerPort.trim(), 10);
				if (isNaN(cp) || cp < 1 || cp > 65535) {
					toast.add(
						errorToastOptions('Invalid container port', 'Must be a number between 1 and 65535.')
					);
					return;
				}
				service.port = cp;
			} else {
				service.port = undefined;
			}

			if (hostPort.trim()) {
				const hp = parseInt(hostPort.trim(), 10);
				if (isNaN(hp) || hp < 1 || hp > 65535) {
					toast.add(
						errorToastOptions('Invalid host port', 'Must be a number between 1 and 65535.')
					);
					return;
				}
				service.hostPort = hp;
				service.hostIp = hostIp === '127.0.0.1' ? '127.0.0.1' : '0.0.0.0';
			} else {
				service.hostPort = undefined;
				service.hostIp = undefined;
			}

			service.runtimeTarget = runtimeTarget;
			service.inPod = runtimeTarget === 'pod';
			service.podId = runtimeTarget === 'pod' ? podName : undefined;
			service.autoDeploy = autoDeploy;
			service.watchPaths = watchPaths.trim();
			clearDeclarativeWorkloadConfig();

			await dataStore.updateService(service);
			saveStatus = 'saved';
			toast.add({
				title: 'Settings saved',
				description: `Configuration updated for ${service.name}.`,
				variant: 'success'
			});
			setTimeout(() => (saveStatus = 'idle'), 2000);
		} catch (err: any) {
			toast.add(
				errorToastOptions('Save failed', err?.message || 'Could not save application configuration')
			);
		} finally {
			isSaving = false;
		}
	}
</script>

<div class="flex w-full flex-col gap-4">
	<SourceBuildConfig
		{service}
		bind:sourceType
		bind:repoUrl
		bind:branch
		bind:buildType
		bind:buildPath
		bind:dockerfilePath
		bind:publishDir
		bind:installCmd
		bind:buildCmd
		bind:startCmd
		bind:spaOutput
		bind:githubAppId
		bind:githubOwner
		bind:githubRepo
		bind:sshKeyId
		bind:gitCredentialId
		bind:buildArgsText
		bind:rawImageName
		bind:selectedRegistry
		bind:dropFileName
		bind:containerPort
		{onOpenCredentialModal}
	/>

	{#if sourceType === 'git'}
		<GitWebhookSection
			{service}
			bind:provider={webhookProvider}
			bind:autoDeploy
			bind:watchPaths
			{githubAppId}
		/>
	{/if}

	<ServicePortConfig {service} bind:containerPort bind:hostPort bind:hostIp />

	<ServiceAdvancedConfig bind:showAdvanced bind:runtimeTarget bind:podName />

	<div class="flex items-center justify-end pt-1">
		<Button
			variant="primary"
			size="sm"
			onclick={handleSave}
			disabled={isSaving}
			class="gap-1.5 px-4"
		>
			{#if isSaving}
				<ArrowClockwise size={14} class="animate-spin" />
				<span>Saving…</span>
			{:else if saveStatus === 'saved'}
				<Check size={14} weight="bold" />
				<span>Saved</span>
			{:else}
				<span>Save changes</span>
			{/if}
		</Button>
	</div>
</div>
