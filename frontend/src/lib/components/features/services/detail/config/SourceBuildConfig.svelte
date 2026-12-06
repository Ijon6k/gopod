<script lang="ts">
	import type { Service } from '$lib/types';
	import { api } from '$lib/api';
	import { Field, Input, Select, Tabs } from '$lib/components/ui';
	import { LayerCard, Switch, Textarea, useKumoToastManager } from 'kumo-svelte';
	import { dataStore } from '$lib/data';
	import { errorToastOptions } from '$lib/utils/toast';
	import { Check, SpinnerGap, UploadSimple } from 'phosphor-svelte';
	import GitOriginFields from './GitOriginFields.svelte';

	interface Props {
		service: Service;
		sourceType: 'git' | 'image' | 'drop';
		repoUrl: string;
		branch: string;
		buildType: 'railpack' | 'dockerfile' | 'nixpacks' | 'static';
		buildPath: string;
		dockerfilePath: string;
		publishDir: string;
		installCmd: string;
		buildCmd: string;
		startCmd: string;
		spaOutput: boolean;
		githubAppId: string;
		githubOwner: string;
		githubRepo: string;
		sshKeyId: string;
		gitCredentialId: string;
		buildArgsText: string;
		rawImageName: string;
		selectedRegistry: string;
		dropFileName: string | null;
		containerPort: string;
		onOpenCredentialModal?: (type: 'ssh' | 'registry' | 'git') => void;
	}

	let {
		service,
		sourceType = $bindable(),
		repoUrl = $bindable(),
		branch = $bindable(),
		buildType = $bindable(),
		buildPath = $bindable(),
		dockerfilePath = $bindable(),
		publishDir = $bindable(),
		installCmd = $bindable(),
		buildCmd = $bindable(),
		startCmd = $bindable(),
		spaOutput = $bindable(),
		githubAppId = $bindable(),
		githubOwner = $bindable(),
		githubRepo = $bindable(),
		sshKeyId = $bindable(),
		gitCredentialId = $bindable(),
		buildArgsText = $bindable(),
		rawImageName = $bindable(),
		selectedRegistry = $bindable(),
		dropFileName = $bindable(),
		containerPort = $bindable(),
		onOpenCredentialModal
	}: Props = $props();

	const toast = useKumoToastManager();

	const sourceTabs = [
		{ id: 'git', label: 'Git' },
		{ id: 'image', label: 'Image' },
		{ id: 'drop', label: 'Static drop' }
	];

	const buildMethodTabs = [
		{ id: 'railpack', label: 'Railpack' },
		{ id: 'dockerfile', label: 'Dockerfile' },
		{ id: 'nixpacks', label: 'Nixpacks' },
		{ id: 'static', label: 'Static' }
	];

	let gitOriginMode = $state<'github-app' | 'manual'>(githubAppId ? 'github-app' : 'manual');

	let fileInputRef = $state<HTMLInputElement | null>(null);
	let isUploading = $state(false);
	let extractedCount = $state<number | null>(null);

	async function uploadZipFile(file: File) {
		if (!file.name.toLowerCase().endsWith('.zip')) {
			toast.add(
				errorToastOptions(
					'Invalid file format',
					'Please upload a .zip archive containing your static files.'
				)
			);
			return;
		}

		isUploading = true;
		dropFileName = file.name;

		try {
			const data = await api.services.uploadDropArchive(service.id, file);
			extractedCount = data.filesCount;
			sourceType = 'drop';
			service.sourceType = 'drop';
			service.source = data.directory;
			if (!containerPort) containerPort = '80';
			toast.add({
				title: 'Static archive extracted',
				description: `Extracted ${data.filesCount} files.`,
				variant: 'success'
			});
			service.composeYaml = '';
			service.k8sYaml = '';
			if (service.type !== 'quadlet' && service.runtimeTarget !== 'quadlet') {
				service.quadletConfig = '';
			}
			await dataStore.updateService(service);
		} catch (err: any) {
			toast.add(
				errorToastOptions('Upload failed', err?.message || 'Failed to process static archive')
			);
		} finally {
			isUploading = false;
		}
	}

	function handleDrop(e: DragEvent) {
		e.preventDefault();
		if (e.dataTransfer?.files && e.dataTransfer.files[0]) {
			uploadZipFile(e.dataTransfer.files[0]);
		}
	}

	function handleFileInputChange(e: Event) {
		const input = e.target as HTMLInputElement;
		if (input.files && input.files[0]) {
			uploadZipFile(input.files[0]);
		}
	}
</script>

<LayerCard class="w-full overflow-hidden p-0">
	<LayerCard.Secondary
		class="flex flex-wrap items-center justify-between gap-3 border-b border-kumo-hairline px-5 py-3.5"
	>
		<div class="flex flex-col gap-0.5">
			<h3 class="m-0 text-sm font-semibold text-kumo-default">Source &amp; build</h3>
			<p class="m-0 text-xs text-kumo-subtle">
				Select where your application code or container image comes from.
			</p>
		</div>

		<Tabs tabs={sourceTabs} bind:active={sourceType} variant="segmented" size="sm" />
	</LayerCard.Secondary>

	<LayerCard.Primary class="flex flex-col gap-5 p-5">
		{#if sourceType === 'git'}
			<GitOriginFields
				bind:gitOriginMode
				bind:githubAppId
				bind:githubOwner
				bind:githubRepo
				bind:repoUrl
				bind:branch
				bind:sshKeyId
				bind:gitCredentialId
				{onOpenCredentialModal}
			/>

			<!-- Build Method Selector -->
			<div class="flex flex-col gap-4 border-t border-kumo-hairline pt-4">
				<div class="flex flex-wrap items-center justify-between gap-3">
					<div class="flex flex-col gap-0.5">
						<span class="text-[13px] font-medium text-kumo-default">Build method</span>
						<span class="text-xs text-kumo-subtle">
							{#if buildType === 'railpack'}
								Zero-config OCI build via Railpack &amp; rootless BuildKit.
							{:else if buildType === 'nixpacks'}
								Auto-detected Nixpacks plan compiled with Podman.
							{:else if buildType === 'static'}
								Serve static HTML or SPA bundles directly via Nginx.
							{:else}
								Build directly from a repository Dockerfile.
							{/if}
						</span>
					</div>

					<Tabs tabs={buildMethodTabs} bind:active={buildType} variant="segmented" size="sm" />
				</div>

				{#if buildType === 'dockerfile'}
					<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
						<Field label="Dockerfile path">
							<Input
								id="dockerfile-path"
								bind:value={dockerfilePath}
								placeholder="./Dockerfile"
								class="text-[13px]"
							/>
						</Field>
						<Field label="Root directory">
							<Input bind:value={buildPath} placeholder="/" class="text-[13px]" />
						</Field>
					</div>
				{:else if buildType === 'railpack'}
					<div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
						<Field label="Root directory">
							<Input bind:value={buildPath} placeholder="/" class="text-[13px]" />
						</Field>
						<Field label="Build command override">
							<Input bind:value={buildCmd} placeholder="Auto-detected" class="text-[13px]" />
						</Field>
						<Field label="Start command override">
							<Input bind:value={startCmd} placeholder="Auto-detected" class="text-[13px]" />
						</Field>
					</div>
				{:else if buildType === 'nixpacks'}
					<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
						<Field label="Root directory">
							<Input bind:value={buildPath} placeholder="/" class="text-[13px]" />
						</Field>
						<Field label="Install command override">
							<Input bind:value={installCmd} placeholder="Auto-detected" class="text-[13px]" />
						</Field>
						<Field label="Build command override">
							<Input bind:value={buildCmd} placeholder="Auto-detected" class="text-[13px]" />
						</Field>
						<Field label="Start command override">
							<Input bind:value={startCmd} placeholder="Auto-detected" class="text-[13px]" />
						</Field>
					</div>
				{:else}
					<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
						<Field label="Publish directory">
							<Input bind:value={publishDir} placeholder="dist" class="text-[13px]" />
						</Field>
						<Field label="Root directory">
							<Input bind:value={buildPath} placeholder="/" class="text-[13px]" />
						</Field>
					</div>
					<label class="flex cursor-pointer items-center justify-between gap-3 pt-1 select-none">
						<div class="flex flex-col gap-0.5">
							<span class="text-[13px] font-medium text-kumo-default">
								Single-page app fallback
							</span>
							<span class="text-xs text-kumo-subtle">
								Route unmatched paths to <code>index.html</code> (React, SvelteKit SPA, Vue).
							</span>
						</div>
						<Switch bind:checked={spaOutput} size="sm" />
					</label>
				{/if}

				{#if buildType !== 'static'}
					<Field
						label="Build arguments"
						description="One KEY=VALUE per line. Keep runtime secrets in the Environment tab."
					>
						<Textarea
							id="build-args"
							bind:value={buildArgsText}
							rows={2}
							placeholder="NODE_ENV=production&#10;API_URL=https://api.example.com"
							class="text-[13px]"
						/>
					</Field>
				{/if}
			</div>
		{:else if sourceType === 'image'}
			<div class="grid grid-cols-1 gap-4 sm:grid-cols-[minmax(0,1fr)_220px]">
				<Field label="Container image" required={true}>
					<Input
						id="image-name"
						bind:value={rawImageName}
						placeholder="nginx:alpine"
						class="text-[13px]"
					/>
				</Field>

				<div class="flex flex-col gap-1.5">
					<Select
						label="Registry"
						required={true}
						value={selectedRegistry}
						onValueChange={(v: unknown) => {
							if (typeof v === 'string') selectedRegistry = v;
						}}
						options={[
							{ value: 'docker.io', label: 'Docker Hub' },
							{ value: 'ghcr.io', label: 'GitHub (ghcr.io)' },
							{ value: 'quay.io', label: 'Red Hat Quay' },
							...dataStore.registries.map((r) => ({ value: r.id, label: r.name }))
						]}
						size="base"
					/>
					{#if onOpenCredentialModal}
						<button
							type="button"
							onclick={() => onOpenCredentialModal('registry')}
							class="cursor-pointer self-start border-0 bg-transparent p-0 text-xs text-[var(--accent)] hover:underline"
						>
							+ Add registry
						</button>
					{/if}
				</div>
			</div>
		{:else}
			<input
				type="file"
				accept=".zip"
				bind:this={fileInputRef}
				onchange={handleFileInputChange}
				class="hidden"
			/>
			<div
				ondragover={(e) => e.preventDefault()}
				ondrop={handleDrop}
				onclick={() => !isUploading && fileInputRef?.click()}
				role="button"
				tabindex="0"
				onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && fileInputRef?.click()}
				aria-label="Upload static build archive"
				class="flex cursor-pointer flex-col items-center justify-center gap-2 rounded-lg border border-dashed border-kumo-line p-6 text-center transition-colors hover:border-[var(--accent)]"
			>
				{#if isUploading}
					<SpinnerGap size={24} class="animate-spin text-[var(--accent)]" />
					<span class="text-[13px] font-medium text-kumo-default">
						Extracting {dropFileName}…
					</span>
				{:else if extractedCount !== null || service.sourceType === 'drop'}
					<div
						class="bg-kumo-success/20 text-kumo-success flex size-8 items-center justify-center rounded-full"
					>
						<Check size={16} weight="bold" />
					</div>
					<span class="text-[13px] font-medium text-kumo-default">
						{dropFileName ? `Uploaded: ${dropFileName}` : 'Static archive ready'}
					</span>
					<span class="text-xs text-kumo-subtle">
						{extractedCount !== null ? `${extractedCount} files extracted` : 'Served via Nginx'} — click
						or drop another .zip to replace
					</span>
				{:else}
					<UploadSimple size={24} class="text-kumo-subtle" />
					<span class="text-[13px] font-medium text-kumo-default">
						{dropFileName || 'Drop a .zip archive here or click to browse'}
					</span>
					<span class="text-xs text-kumo-subtle">
						Static HTML, SPA build output, or asset bundle served via Nginx.
					</span>
				{/if}
			</div>
		{/if}
	</LayerCard.Primary>
</LayerCard>
