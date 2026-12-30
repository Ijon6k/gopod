<script lang="ts">
	import type { Service } from '$lib/types';
	import { dataStore } from '$lib/data';
	import { CodeEditor } from '$lib/components/ui';
	import { CopyButton } from '$lib/components/ui';
	import { LayerCard, Banner, useKumoToastManager } from 'kumo-svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import { errorToastOptions } from '$lib/utils/toast';
	import {
		FileText,
		Check,
		ShieldCheck,
		Lightning,
		Plus,
		FileCode,
		WarningCircle,
		Info,
		Eye,
		EyeSlash
	} from 'phosphor-svelte';

	import { QUADLET_TEMPLATES, type QuadletTemplate } from '../manifests/quadlet-templates';
	import { getDefaultQuadletConfig } from '../manifests/defaults';
	import {
		hasSensitiveQuadletInlineEnv,
		maskQuadletRawSecrets
	} from '$lib/parsers/quadlet-secrets';

	interface Props {
		service: Service;
	}

	let { service }: Props = $props();

	const toast = useKumoToastManager();

	let providerTab = $state<'raw' | 'templates'>('raw');
	let quadletConfig = $state('');
	let saveStatus = $state<'idle' | 'saving' | 'saved'>('idle');
	let maskSecrets = $state(true);
	let hasInlineSecrets = $derived(hasSensitiveQuadletInlineEnv(quadletConfig));
	let displayedQuadletConfig = $derived(
		maskSecrets && hasInlineSecrets ? maskQuadletRawSecrets(quadletConfig) : quadletConfig
	);

	let lastLoadedServiceId = $state<string | null>(null);

	$effect(() => {
		if (service.id !== lastLoadedServiceId) {
			lastLoadedServiceId = service.id;
			quadletConfig = service.quadletConfig || getDefaultQuadletConfig(service);
		}
	});

	function extractUnitName(cfg: string, svc: Service): string {
		if (cfg) {
			const m = cfg.match(/ContainerName\s*=\s*([^\r\n#]+)/i);
			if (m && m[1]?.trim()) {
				return m[1]
					.trim()
					.toLowerCase()
					.replace(/[^a-z0-9_-]/g, '-');
			}
			const p = cfg.match(/PodName\s*=\s*([^\r\n#]+)/i);
			if (p && p[1]?.trim()) {
				return p[1]
					.trim()
					.toLowerCase()
					.replace(/[^a-z0-9_-]/g, '-');
			}
		}
		return (svc.id || svc.name).toLowerCase().replace(/[^a-z0-9_-]/g, '-');
	}

	let cleanUnitName = $derived(extractUnitName(quadletConfig, service));
	let unitPath = $derived(`~/.config/containers/systemd/${cleanUnitName}.container`);
	let systemctlStatusCmd = $derived(`systemctl --user status ${cleanUnitName}.service`);
	const templates = QUADLET_TEMPLATES;

	// Supervision truth from the server (populated on service GET):
	// unit supervised by host systemd vs served by a direct container.
	let supervisedUnit = $derived(service.quadletUnit || `${cleanUnitName}.service`);
	let supervisedFile = $derived(service.quadletFile || unitPath);
	let isSupervised = $derived(service.quadletActive === true);
	let activateCmd = $derived(
		`systemctl --user daemon-reload && systemctl --user start ${supervisedUnit}`
	);

	let pendingTemplatePort = $state<number | null>(null);
	let pendingTemplateImage = $state<string | null>(null);

	function applyTemplate(tpl: QuadletTemplate) {
		quadletConfig = tpl.content;
		pendingTemplatePort = tpl.port;
		pendingTemplateImage = tpl.image;
		providerTab = 'raw';
	}

	function insertSnippet(snippet: string) {
		quadletConfig += `\n${snippet}`;
	}

	async function handleSave() {
		saveStatus = 'saving';
		toast.add({
			title: 'Saving Quadlet units…',
			description: `Writing ${cleanUnitName} unit files and reloading systemd in the background.`,
			variant: 'info'
		});
		const updated: Service = {
			...service,
			quadletConfig,
			...(pendingTemplatePort !== null ? { port: pendingTemplatePort } : {}),
			...(pendingTemplateImage !== null ? { image: pendingTemplateImage } : {})
		};

		try {
			await dataStore.updateService(updated);
			pendingTemplatePort = null;
			pendingTemplateImage = null;
			saveStatus = 'saved';
			toast.add({
				title: 'Quadlet Saved & Reloaded',
				description: `Systemd unit ${cleanUnitName}.container compiled and daemon-reloaded.`,
				variant: 'success'
			});
			setTimeout(() => (saveStatus = 'idle'), 2500);
		} catch (err: any) {
			console.error('Failed to save Quadlet config:', err);
			saveStatus = 'idle';
			toast.add(
				errorToastOptions('Quadlet Save Failed', err?.message || 'Failed to save Quadlet config')
			);
		}
	}
</script>

<div id="quadlet-editor-section" class="flex flex-col gap-6">
	<!-- 1. Provider Card -->
	<LayerCard class="overflow-hidden p-0">
		<div
			class="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--border-subtle)] px-5 py-4"
		>
			<div class="flex flex-col gap-0.5">
				<h3 class="m-0 text-sm font-semibold text-[var(--text-primary)]">Provider</h3>
				<p class="m-0 text-xs text-[var(--text-tertiary)]">
					Select the source for your Quadlet systemd unit
				</p>
			</div>
		</div>

		<!-- Provider Tabs Bar -->
		<div
			class="flex items-center gap-2 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)]/30 px-5 py-3"
		>
			<button
				type="button"
				onclick={() => (providerTab = 'raw')}
				class="flex cursor-pointer items-center gap-2 rounded-md border-0 px-3 py-1.5 text-xs font-medium transition-colors {providerTab ===
				'raw'
					? 'bg-[var(--accent)] text-white shadow-xs'
					: 'bg-transparent text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'}"
			>
				<FileCode size={14} /> Raw / Unit Editor
			</button>

			<button
				type="button"
				onclick={() => (providerTab = 'templates')}
				class="flex cursor-pointer items-center gap-2 rounded-md border-0 px-3 py-1.5 text-xs font-medium transition-colors {providerTab ===
				'templates'
					? 'bg-[var(--accent)] text-white shadow-xs'
					: 'bg-transparent text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'}"
			>
				<Lightning size={14} /> Presets & Templates
			</button>
		</div>

		<!-- Provider Tab Contents -->
		{#if providerTab === 'raw'}
			<div
				class="flex items-start gap-2 px-5 pt-3 text-xs leading-relaxed text-[var(--text-tertiary)]"
			>
				<Info size={14} class="mt-0.5 shrink-0" />
				<span> Unit files written here sync directly to your systemd user directory on save. </span>
			</div>
		{:else if providerTab === 'templates'}
			<div class="flex flex-col gap-3 p-5">
				<span class="text-xs font-medium text-[var(--text-secondary)]">
					Select a Quadlet boilerplate template:
				</span>
				<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
					{#each templates as tpl}
						<button
							type="button"
							onclick={() => applyTemplate(tpl)}
							class="flex cursor-pointer flex-col rounded-md border border-[var(--border)] bg-[var(--bg-surface)] p-3.5 text-left transition-all hover:border-[var(--accent)] hover:bg-[var(--bg-hover)]"
						>
							<div class="mb-1 flex items-center justify-between">
								<span class="text-xs font-semibold text-[var(--text-primary)]">{tpl.name}</span>
								<span class="text-[10px] font-[var(--font-mono)] text-[var(--accent)]">
									:{tpl.port}
								</span>
							</div>
							<span
								class="truncate text-[11px] font-[var(--font-mono)] text-[var(--text-tertiary)]"
							>
								{tpl.image}
							</span>
						</button>
					{/each}
				</div>
			</div>
		{/if}
	</LayerCard>

	<!-- 2. Quadlet Unit File Card with Kumo LayerCard -->
	<LayerCard class="overflow-hidden p-0">
		<!-- Unit Card Header -->
		<div
			class="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--border-subtle)] px-5 py-4"
		>
			<div class="flex flex-col gap-0.5">
				<div class="flex items-center gap-2">
					<FileText size={16} class="text-[var(--accent)]" />
					<h3 class="m-0 text-sm font-semibold text-[var(--text-primary)]">Quadlet Unit File</h3>
				</div>
				<p class="m-0 text-xs text-[var(--text-tertiary)]">
					Configure your Podman Quadlet <code class="text-[var(--accent)]">.container</code> unit for
					this service.
				</p>
			</div>

			<!-- Quick Snippets Inserter -->
			<div class="flex flex-wrap items-center gap-1.5">
				<span class="mr-1 hidden text-[11px] text-kumo-subtle sm:inline">Snippets:</span>
				<Button
					variant="secondary"
					size="xs"
					onclick={() => insertSnippet('Volume=app-data:/data:Z')}
				>
					+ Volume
				</Button>
				<Button
					variant="secondary"
					size="xs"
					onclick={() => insertSnippet('Environment=KEY=value')}
				>
					+ Env
				</Button>
				<Button variant="secondary" size="xs" onclick={() => insertSnippet('UserNS=auto')}>
					+ UserNS
				</Button>
				<Button variant="secondary" size="xs" onclick={() => insertSnippet('AutoUpdate=registry')}>
					+ AutoUpdate
				</Button>
			</div>
		</div>

		<!-- Editor Container -->
		<div class="flex flex-col gap-3 p-5">
			{#if !isSupervised}
				<Banner variant={service.status === 'running' ? 'default' : 'alert'} class="shadow-xs">
					{#snippet icon()}
						{#if service.status === 'running'}
							<Info size={18} weight="fill" class="shrink-0 text-[var(--accent)]" />
						{:else}
							<WarningCircle size={18} weight="fill" class="text-kumo-warning shrink-0" />
						{/if}
					{/snippet}
					<div class="flex flex-col gap-1 text-xs">
						<span class="font-semibold text-[var(--color-kumo-default)]">
							{#if service.status === 'running'}
								Served by a direct container — systemd is not supervising this unit
							{:else}
								Unit is not supervised and no container is running
							{/if}
						</span>
						<span class="leading-relaxed text-[var(--color-kumo-subtle)]">
							Unit file is written at
							<code class="font-mono text-[var(--accent)]">{supervisedFile}</code>.
							{#if service.status === 'running'}
								Traffic works, but restarts and reboots are not managed. To hand supervision to host
								systemd, stop the direct container first to free the name and ports, then activate
								the unit on the host.
							{:else}
								Activate the unit on the host to bring this workload up under systemd.
							{/if}
						</span>
						<code class="mt-1 font-mono text-[11px] text-[var(--color-kumo-default)]">
							podman stop {cleanUnitName} && {activateCmd}
						</code>
					</div>
				</Banner>
			{/if}
			<!-- System path orientation banner -->
			<div
				class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-kumo-line bg-kumo-elevated px-3 py-2 text-xs font-[var(--font-mono)] text-kumo-subtle"
			>
				<div class="flex min-w-0 items-center gap-2">
					<span class="shrink-0 text-kumo-subtle">Host Path:</span>
					<span class="truncate font-semibold text-kumo-default">{unitPath}</span>
					<CopyButton
						text={unitPath}
						title="Copy unit file path"
						variant="icon"
						size={13}
						class="p-0 text-kumo-subtle hover:text-kumo-default"
					/>
				</div>
				<div class="flex items-center gap-3">
					{#if hasInlineSecrets}
						<Button
							variant="secondary"
							size="xs"
							onclick={() => (maskSecrets = !maskSecrets)}
							class="gap-1.5"
						>
							{#if maskSecrets}
								<Eye size={13} />
								<span>Reveal secrets</span>
							{:else}
								<EyeSlash size={13} />
								<span>Mask secrets</span>
							{/if}
						</Button>
					{/if}
					<div class="flex items-center gap-1.5 text-kumo-subtle">
						<span class="shrink-0">Supervise:</span>
						<code class="rounded bg-black/30 px-1 py-0.5 text-[11px] text-[var(--accent)]">
							{systemctlStatusCmd}
						</code>
						<CopyButton
							text={systemctlStatusCmd}
							title="Copy systemctl status command"
							variant="icon"
							size={13}
							class="p-0 text-kumo-subtle hover:text-kumo-default"
						/>
					</div>
					<span class="flex shrink-0 items-center gap-1 text-[var(--status-green)]">
						<ShieldCheck size={14} /> Rootless (--user)
					</span>
				</div>
			</div>

			<!-- Monospace Code Editor -->
			{#if maskSecrets && hasInlineSecrets}
				<div
					class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-[var(--status-amber)]/40 bg-[var(--status-amber)]/10 px-3 py-2 text-xs text-[var(--text-primary)]"
				>
					<span>
						Read-only while inline <code class="font-mono">Environment=</code> secrets are masked. Reveal
						secrets to edit or delete lines directly.
					</span>
					<Button variant="secondary" size="xs" onclick={() => (maskSecrets = false)} class="gap-1">
						<Eye size={13} />
						<span>Reveal & edit</span>
					</Button>
				</div>
			{/if}
			<div class="overflow-hidden rounded-md border border-[var(--border)] shadow-inner">
				{#if maskSecrets && hasInlineSecrets}
					<CodeEditor
						value={displayedQuadletConfig}
						language="quadlet"
						height="auto"
						readOnly={true}
					/>
				{:else}
					<CodeEditor bind:value={quadletConfig} language="quadlet" height="auto" />
				{/if}
			</div>
		</div>

		<!-- Card Footer (1 Explicit Save Button per Card) -->
		<div
			class="flex items-center justify-between gap-3 border-t border-[var(--border)] bg-[var(--bg-panel)] px-5 py-3"
		>
			<span class="text-xs text-[var(--text-tertiary)]">
				Edits take effect after systemd unit reload (<code class="text-[var(--text-secondary)]">
					systemctl --user daemon-reload
				</code>).
			</span>

			<div class="flex items-center gap-2">
				{#if saveStatus === 'saved'}
					<span class="mr-1 flex items-center gap-1 text-xs text-[var(--status-green)]">
						<Check size={14} weight="bold" /> Saved & Reloaded
					</span>
				{/if}
				<Button variant="primary" onclick={handleSave} disabled={saveStatus === 'saving'}>
					{saveStatus === 'saving' ? 'Reloading...' : 'Save & Reload Systemd'}
				</Button>
			</div>
		</div>
	</LayerCard>
</div>
