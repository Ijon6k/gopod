<script lang="ts">
	import type { Service } from '$lib/types';
	import { dataStore } from '$lib/data';
	import { CodeEditor, Field, Input, Tabs } from '$lib/components/ui';
	import { LayerCard, Switch, useKumoToastManager } from 'kumo-svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import { errorToastOptions } from '$lib/utils/toast';
	import { Stack, Eye, Check, ArrowsClockwise } from 'phosphor-svelte';
	import { getDefaultComposeYaml } from '../manifests/defaults';
	import { parseComposeManifest } from '$lib/parsers/manifest-engine';
	import { inspectComposeVolumeHints } from '$lib/parsers/volume-hints';
	import ArchitecturePreviewBar from './manifests/ArchitecturePreviewBar.svelte';
	import VolumeMountHint from './manifests/VolumeMountHint.svelte';
	import GitOriginFields from './config/GitOriginFields.svelte';
	import GitWebhookSection from './config/GitWebhookSection.svelte';

	interface Props {
		service: Service;
		onOpenCredentialModal?: (type: 'ssh' | 'registry' | 'git') => void;
	}

	let { service, onOpenCredentialModal }: Props = $props();

	const toast = useKumoToastManager();

	type ComposeSourceTab = 'github' | 'git' | 'raw';

	let sourceTab = $state<ComposeSourceTab>('raw');
	let composeYaml = $state('');
	let composePath = $state('docker-compose.yml');

	let githubAppId = $state('');
	let githubOwner = $state('');
	let githubRepo = $state('');
	let repoUrl = $state('');
	let branch = $state('main');
	let sshKeyId = $state('');
	let gitCredentialId = $state('');
	let webhookProvider = $state<'' | 'github' | 'gitlab' | 'gitea'>('');
	let autoDeploy = $state(true);
	let watchPaths = $state('');

	let previewOpen = $state(false);
	let saveStatus = $state<'idle' | 'saving' | 'saved'>('idle');
	let isSyncing = $state(false);
	let lastLoadedServiceId = $state<string | null>(null);
	let inPod = $state(false);

	const sourceTabs = [
		{ id: 'github', label: 'GitHub App' },
		{ id: 'git', label: 'Git' },
		{ id: 'raw', label: 'Raw' }
	];

	$effect(() => {
		if (service.id !== lastLoadedServiceId) {
			lastLoadedServiceId = service.id;
			composeYaml = service.composeYaml || service.k8sYaml || getDefaultComposeYaml(service);
			composePath = service.composePath || 'docker-compose.yml';
			inPod = service.inPod || service.runtimeTarget === 'pod';

			githubAppId = service.githubAppId || '';
			githubOwner = service.githubOwner || '';
			githubRepo = service.githubRepo || '';
			const candidateUrl = service.source || '';
			repoUrl =
				candidateUrl && candidateUrl !== 'compose.yaml' && candidateUrl !== 'manifest.yaml'
					? candidateUrl
					: '';
			branch = service.branch || 'main';
			sshKeyId = service.sshKeyId || '';
			gitCredentialId = service.gitCredentialId || '';
			webhookProvider = service.webhookProvider || '';
			autoDeploy = service.autoDeploy ?? true;
			watchPaths = service.watchPaths || '';

			if (service.githubAppId) {
				sourceTab = 'github';
			} else if (service.sourceType === 'git') {
				sourceTab = 'git';
			} else {
				sourceTab = 'raw';
			}
		}
	});

	function toggleInPod(checked?: boolean) {
		inPod = checked !== undefined ? checked : !inPod;
		service.inPod = inPod;
		service.runtimeTarget = inPod ? 'pod' : 'standalone';
		dataStore.updateService(service);
		toast.add({
			title: inPod ? 'Podman pod mode enabled' : 'Standalone bridge mode enabled',
			description: inPod
				? 'Services will share localhost network namespace in an isolated Pod.'
				: 'Services will run as independent containers with bridge DNS and custom network isolation.',
			variant: 'info'
		});
	}

	// Keep the YAML parse debounced so typing in Raw mode stays fluid.
	let parseTimer: ReturnType<typeof setTimeout> | undefined;
	let debouncedComposeYaml = $state('');

	$effect(() => {
		const value = composeYaml;
		if (value === debouncedComposeYaml) return;
		clearTimeout(parseTimer);
		parseTimer = setTimeout(() => (debouncedComposeYaml = value), 200);
		return () => clearTimeout(parseTimer);
	});

	let effectiveYaml = $derived(
		sourceTab === 'raw' ? debouncedComposeYaml : service.composeYaml || ''
	);
	let composeParseResult = $derived.by(() => parseComposeManifest(effectiveYaml));
	let volumeHints = $derived.by(() => inspectComposeVolumeHints(debouncedComposeYaml));

	function applyGitFieldsToService(): boolean {
		const cleanPath = composePath.trim() || 'docker-compose.yml';
		const prevSource = service.source || '';
		const prevOwner = service.githubOwner || '';
		const prevRepo = service.githubRepo || '';
		const prevPath = service.composePath || 'docker-compose.yml';
		if (sourceTab === 'github') {
			if (!githubAppId || !githubOwner || !githubRepo) {
				toast.add(
					errorToastOptions(
						'Repository Required',
						'Select a connected GitHub App and repository before saving.'
					)
				);
				return false;
			}
			service.sourceType = 'git';
			service.githubAppId = githubAppId;
			service.githubOwner = githubOwner;
			service.githubRepo = githubRepo;
			service.source = repoUrl.trim() || `https://github.com/${githubOwner}/${githubRepo}.git`;
			service.webhookProvider = 'github';
		} else {
			if (!repoUrl.trim()) {
				toast.add(
					errorToastOptions(
						'Repository URL Required',
						'Enter a valid Git repository URL before saving.'
					)
				);
				return false;
			}
			service.sourceType = 'git';
			service.githubAppId = '';
			service.githubOwner = '';
			service.githubRepo = '';
			service.source = repoUrl.trim();
			service.sshKeyId = sshKeyId;
			service.gitCredentialId = gitCredentialId;
			service.webhookProvider = webhookProvider;
		}
		service.branch = branch.trim() || 'main';
		service.composePath = cleanPath;
		service.autoDeploy = autoDeploy;
		service.watchPaths = watchPaths.trim();
		service.inPod = inPod;
		service.runtimeTarget = inPod ? 'pod' : 'standalone';
		if (
			service.source !== prevSource ||
			(service.githubOwner || '') !== prevOwner ||
			(service.githubRepo || '') !== prevRepo ||
			cleanPath !== prevPath
		) {
			service.composeYaml = '';
		}
		return true;
	}

	async function handleSaveGit(silent = false): Promise<boolean> {
		if (!applyGitFieldsToService()) return false;
		saveStatus = 'saving';
		try {
			await dataStore.updateService(service);
			saveStatus = 'saved';
			if (!silent) {
				toast.add({
					title: 'Git Compose source saved',
					description: `${service.name} will deploy ${service.composePath} from ${service.branch || 'main'}.`,
					variant: 'success'
				});
			}
			setTimeout(() => {
				saveStatus = 'idle';
			}, 2000);
			return true;
		} catch (err: any) {
			saveStatus = 'idle';
			toast.add(
				errorToastOptions(
					'Failed to save Git source',
					err?.message || 'Error occurred while saving Git Compose settings'
				)
			);
			return false;
		}
	}

	async function handleSyncFromGit() {
		const saved = await handleSaveGit(true);
		if (!saved) return;
		isSyncing = true;
		try {
			const updated = await dataStore.syncCompose(service.id);
			composeYaml = updated.composeYaml || '';
			previewOpen = true;
			toast.add({
				title: 'Compose services synced',
				description: `Loaded manifest from ${updated.composePath || composePath}.`,
				variant: 'success'
			});
		} catch (err: any) {
			toast.add(
				errorToastOptions(
					'Sync from Git failed',
					err?.message || 'Could not clone or parse Compose file from repository'
				)
			);
		} finally {
			isSyncing = false;
		}
	}

	async function handleSaveRaw() {
		const current = parseComposeManifest(composeYaml);
		if (!current.valid) {
			toast.add(
				errorToastOptions(
					'Invalid Compose Syntax',
					current.errors[0] || 'Please resolve syntax errors before saving.'
				)
			);
			return;
		}
		const liveHints = inspectComposeVolumeHints(composeYaml);
		if (liveHints.restrictedPaths.length > 0) {
			toast.add(
				errorToastOptions(
					'Restricted volume mount',
					`Remove restricted host path (${liveHints.restrictedPaths[0]}) before saving.`
				)
			);
			return;
		}

		saveStatus = 'saving';
		if (service.type === 'kubernetes') {
			service.k8sYaml = composeYaml;
		} else {
			service.composeYaml = composeYaml;
		}
		service.inPod = inPod;
		service.runtimeTarget = inPod ? 'pod' : 'standalone';
		service.sourceType = 'compose';
		service.githubAppId = '';
		service.githubOwner = '';
		service.githubRepo = '';
		service.source = 'compose.yaml';
		service.composePath = 'docker-compose.yml';

		try {
			await dataStore.updateService(service);
			saveStatus = 'saved';
			toast.add({
				title: 'Compose specification saved',
				description: `${service.name} stack manifest updated.`,
				variant: 'success'
			});
			setTimeout(() => {
				saveStatus = 'idle';
			}, 2000);
		} catch (err: any) {
			saveStatus = 'idle';
			toast.add(
				errorToastOptions(
					'Failed to save specification',
					err?.message || 'Error occurred while saving manifest'
				)
			);
		}
	}
</script>

<div class="flex w-full flex-col gap-4">
	<LayerCard class="w-full shadow-xs">
		<!-- Unified Header -->
		<LayerCard.Secondary
			class="flex flex-wrap items-center justify-between gap-3 border-b border-kumo-hairline px-4 py-3"
		>
			<div class="flex items-center gap-2.5">
				<Stack size={16} class="text-[var(--accent)]" />
				<div class="flex flex-col">
					<div class="flex items-center gap-2">
						<h3 class="m-0 text-sm font-semibold text-kumo-default">
							Docker Compose &amp; Podman Stack
						</h3>
						<span
							class="rounded bg-[var(--accent-muted)] px-1.5 py-0.5 font-mono text-[10.5px] text-[var(--accent-text)]"
						>
							gopod-net
						</span>
					</div>
					<span class="text-xs text-kumo-subtle">
						{sourceTab === 'raw'
							? 'Edit your Compose manifest inline or import from Git.'
							: 'Deploy compose stacks directly from a public or private Git repository.'}
					</span>
				</div>
			</div>

			<div class="flex flex-wrap items-center gap-2.5">
				<Tabs tabs={sourceTabs} bind:active={sourceTab} variant="segmented" size="sm" />

				{#if sourceTab === 'raw' || (service.composeYaml && composeParseResult.workloads.length > 0)}
					<Button
						variant="secondary"
						size="sm"
						onclick={() => (previewOpen = !previewOpen)}
						class="gap-1.5"
					>
						<Eye size={14} />
						<span>{previewOpen ? 'Hide inspection' : 'Inspect stack'}</span>
						<span
							class="py-0.2 ml-1 inline-flex items-center rounded bg-kumo-recessed px-1.5 font-mono text-[11px] text-kumo-subtle"
						>
							{composeParseResult.workloads.length}
						</span>
					</Button>
				{/if}
			</div>
		</LayerCard.Secondary>

		<!-- Main Body -->
		<LayerCard.Primary class="flex flex-col gap-4 p-4">
			{#if sourceTab === 'github' || sourceTab === 'git'}
				{#key sourceTab}
					<GitOriginFields
						showOriginSwitcher={false}
						gitOriginMode={sourceTab === 'github' ? 'github-app' : 'manual'}
						bind:githubAppId
						bind:githubOwner
						bind:githubRepo
						bind:repoUrl
						bind:branch
						bind:sshKeyId
						bind:gitCredentialId
						{onOpenCredentialModal}
					/>
				{/key}

				<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
					<Field
						label="Compose file path"
						hint="Relative path inside the repository (e.g. docker-compose.yml or deploy/compose.prod.yml)."
					>
						<Input
							id="compose-git-path"
							bind:value={composePath}
							placeholder="docker-compose.yml"
							class="font-mono text-[13px]"
						/>
					</Field>

					{#if sourceTab === 'github'}
						<div class="flex items-end justify-start sm:justify-end">
							<a
								href="/credentials?tab=github"
								class="text-xs text-[var(--accent)] hover:underline"
							>
								Manage GitHub Apps →
							</a>
						</div>
					{/if}
				</div>
			{/if}

			<!-- Podman Pod Encapsulation Strategy Banner -->
			<div
				class="flex flex-col justify-between gap-3 rounded-md bg-kumo-base p-3.5 ring ring-kumo-line sm:flex-row sm:items-center"
			>
				<div class="flex items-start gap-3">
					<Switch
						size="sm"
						id="compose-in-pod"
						bind:checked={inPod}
						onCheckedChange={toggleInPod}
						aria-label="Encapsulate stack inside Podman pod"
						class="mt-0.5"
					/>
					<label for="compose-in-pod" class="flex cursor-pointer flex-col select-none">
						<span class="text-sm font-semibold text-kumo-default">
							Encapsulate stack inside Podman pod
						</span>
						<span class="text-[13px] leading-normal text-kumo-subtle">
							Creates an isolated Pod with shared localhost. Uncheck to run services as independent
							containers with bridge DNS and custom network isolation.
						</span>
					</label>
				</div>

				<span
					class="shrink-0 rounded border px-2.5 py-1 font-mono text-xs {inPod
						? 'border-[var(--accent)] bg-[var(--accent-muted)] text-[var(--accent-text)]'
						: 'border-kumo-line bg-kumo-recessed text-kumo-subtle'}"
				>
					{inPod ? '--in-pod=true' : '--in-pod=false'}
				</span>
			</div>

			{#if sourceTab === 'raw' || previewOpen}
				<ArchitecturePreviewBar
					parseResult={composeParseResult}
					bind:expanded={previewOpen}
					rawYaml={sourceTab === 'git' ? composeYaml : undefined}
					sourceFilename={composePath || 'compose.yaml'}
				/>
			{/if}

			{#if sourceTab === 'raw'}
				<VolumeMountHint hints={volumeHints} />

				<div class="overflow-hidden rounded-md ring ring-kumo-line">
					<CodeEditor bind:value={composeYaml} language="yaml" height="auto" />
				</div>
			{/if}

			<!-- Footer Actions -->
			<div
				class="flex flex-wrap items-center justify-between gap-2 border-t border-kumo-hairline pt-3"
			>
				<span class="text-xs text-kumo-subtle">
					{sourceTab === 'raw'
						? 'Configuration is synchronized with the GoPod runtime engine.'
						: 'Synced services appear automatically in Domains and stack inspection.'}
				</span>

				<div class="flex flex-wrap items-center gap-2">
					{#if saveStatus === 'saved'}
						<span class="text-kumo-success flex items-center gap-1 text-xs">
							<Check size={14} weight="bold" /> Saved
						</span>
					{/if}
					{#if sourceTab !== 'raw'}
						<Button
							variant="secondary"
							size="sm"
							onclick={handleSyncFromGit}
							disabled={isSyncing || saveStatus === 'saving'}
							class="gap-1.5"
						>
							<ArrowsClockwise size={14} class={isSyncing ? 'animate-spin' : ''} />
							<span>{isSyncing ? 'Syncing…' : 'Sync services from Git'}</span>
						</Button>
						<Button
							variant="primary"
							size="sm"
							onclick={() => handleSaveGit(false)}
							disabled={saveStatus === 'saving' || isSyncing}
						>
							{saveStatus === 'saving' ? 'Saving…' : 'Save Git Compose source'}
						</Button>
					{:else}
						<Button
							variant="primary"
							size="sm"
							onclick={handleSaveRaw}
							disabled={saveStatus === 'saving'}
						>
							{saveStatus === 'saving' ? 'Saving…' : 'Save compose specification'}
						</Button>
					{/if}
				</div>
			</div>
		</LayerCard.Primary>
	</LayerCard>

	{#if sourceTab !== 'raw'}
		<GitWebhookSection
			{service}
			bind:provider={webhookProvider}
			bind:autoDeploy
			bind:watchPaths
			{githubAppId}
		/>
	{/if}
</div>
