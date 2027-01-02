<script lang="ts">
	import type { Service } from '$lib/types';
	import { dataStore } from '$lib/data';
	import { CopyButton, Select } from '$lib/components/ui';
	import CodeEditor from '$lib/components/ui/CodeEditor.svelte';
	import { Badge, LayerCard, Banner, useKumoToastManager } from 'kumo-svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import { errorToastOptions } from '$lib/utils/toast';
	import {
		Check,
		ShieldCheck,
		Plus,
		WarningCircle,
		Info,
		Eye,
		EyeSlash,
		CaretLeft,
		CaretRight,
		Files
	} from 'phosphor-svelte';

	import { getDefaultQuadletConfig } from '../manifests/defaults';
	import { splitQuadletText } from '$lib/parsers/quadlet-units';
	import { joinQuadletFiles } from './quadlet-promotion';
	import {
		hasSensitiveQuadletInlineEnv,
		maskQuadletRawSecrets
	} from '$lib/parsers/quadlet-secrets';

	interface Props {
		service: Service;
	}

	let { service }: Props = $props();

	const toast = useKumoToastManager();

	let unitFiles = $state<Record<string, string>>({});
	let selectedUnitName = $state('');
	let showFullBundle = $state(false);
	let saveStatus = $state<'idle' | 'saving' | 'saved'>('idle');
	let maskSecrets = $state(true);
	let lastLoadedServiceId = $state<string | null>(null);

	function loadFromService(svc: Service) {
		const raw = svc.quadletConfig || getDefaultQuadletConfig(svc);
		const parsed = splitQuadletText(raw);
		const next: Record<string, string> = {};
		if (parsed.length === 0) {
			const fallbackName = `${(svc.id || svc.name).toLowerCase().replace(/[^a-z0-9_-]/g, '-')}.container`;
			next[fallbackName] = raw;
		} else {
			for (const u of parsed) {
				next[u.name] = u.content;
			}
		}
		unitFiles = next;
		const sorted = Object.keys(next).sort((a, b) => {
			const aPod = a.endsWith('.pod') ? 0 : 1;
			const bPod = b.endsWith('.pod') ? 0 : 1;
			if (aPod !== bPod) return aPod - bPod;
			return a.localeCompare(b);
		});
		selectedUnitName = sorted[0] ?? '';
	}

	$effect(() => {
		if (service.id !== lastLoadedServiceId) {
			lastLoadedServiceId = service.id;
			loadFromService(service);
		}
	});

	let unitNames = $derived(
		Object.keys(unitFiles).sort((a, b) => {
			const aPod = a.endsWith('.pod') ? 0 : 1;
			const bPod = b.endsWith('.pod') ? 0 : 1;
			if (aPod !== bPod) return aPod - bPod;
			return a.localeCompare(b);
		})
	);

	let selectedUnitIndex = $derived(unitNames.indexOf(selectedUnitName));
	let currentUnitContent = $derived(selectedUnitName ? (unitFiles[selectedUnitName] ?? '') : '');
	let fullBundleText = $derived(joinQuadletFiles(unitFiles, selectedUnitName, currentUnitContent));
	let hasInlineSecrets = $derived(hasSensitiveQuadletInlineEnv(currentUnitContent));
	let displayedUnitContent = $derived(
		maskSecrets && hasInlineSecrets ? maskQuadletRawSecrets(currentUnitContent) : currentUnitContent
	);
	let displayedBundleText = $derived(
		maskSecrets && hasSensitiveQuadletInlineEnv(fullBundleText)
			? maskQuadletRawSecrets(fullBundleText)
			: fullBundleText
	);

	let podUnitCount = $derived(unitNames.filter((n) => n.endsWith('.pod')).length);
	let containerUnitCount = $derived(unitNames.filter((n) => n.endsWith('.container')).length);

	function formatUnitOptionLabel(name: string): string {
		if (name.endsWith('.pod')) return `${name} — Pod`;
		if (name.endsWith('.network')) return `${name} — Network`;
		if (name.endsWith('.volume')) return `${name} — Volume`;
		return `${name} — Container`;
	}

	function systemdUnitFor(fileName: string): string {
		if (fileName.endsWith('.pod')) {
			return `${fileName.slice(0, -4)}-pod.service`;
		}
		if (fileName.endsWith('.container')) {
			return `${fileName.slice(0, -10)}.service`;
		}
		return fileName;
	}

	let unitPath = $derived(`~/.config/containers/systemd/${selectedUnitName}`);
	let supervisedUnit = $derived(
		selectedUnitName ? systemdUnitFor(selectedUnitName) : service.quadletUnit || ''
	);
	let supervisedFile = $derived(service.quadletFile || unitPath);
	let systemctlStatusCmd = $derived(`systemctl --user status ${supervisedUnit}`);
	let activateCmd = $derived(
		`systemctl --user daemon-reload && systemctl --user start ${supervisedUnit}`
	);
	let isSupervised = $derived(service.quadletActive === true);

	function updateSelectedUnit(nextContent: string) {
		if (!selectedUnitName) return;
		unitFiles = { ...unitFiles, [selectedUnitName]: nextContent };
	}

	function insertSnippet(snippet: string) {
		if (!selectedUnitName || showFullBundle) return;
		if (maskSecrets && hasInlineSecrets) {
			maskSecrets = false;
		}
		updateSelectedUnit(`${currentUnitContent.trimEnd()}\n${snippet}`);
	}

	async function handleSave() {
		saveStatus = 'saving';
		toast.add({
			title: 'Saving Quadlet units…',
			description: `Writing ${unitNames.length} unit file(s) and reloading systemd in the background.`,
			variant: 'info'
		});
		const updated: Service = {
			...service,
			quadletConfig: joinQuadletFiles(unitFiles, selectedUnitName, currentUnitContent)
		};

		try {
			await dataStore.updateService(updated);
			saveStatus = 'saved';
			toast.add({
				title: 'Quadlet Saved & Reloaded',
				description: `Updated ${unitNames.length} unit file(s) and ran daemon-reload.`,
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

<div id="quadlet-editor-section" class="flex flex-col gap-4">
	{#if unitNames.length > 1}
		<LayerCard class="w-full p-3 shadow-xs">
			<div class="flex flex-wrap items-center justify-between gap-3">
				<div class="flex min-w-[260px] flex-1 items-center gap-2.5">
					<span class="shrink-0 text-xs font-medium text-[var(--text-secondary)]">Unit File</span>
					<div class="min-w-[220px] flex-1">
						<Select
							required={true}
							size="sm"
							value={selectedUnitName}
							onValueChange={(v: unknown) => {
								if (typeof v === 'string' && v) {
									selectedUnitName = v;
									showFullBundle = false;
								}
							}}
							options={unitNames.map((name) => ({
								label: formatUnitOptionLabel(name),
								value: name
							}))}
						/>
					</div>
				</div>
				<div class="flex flex-wrap items-center gap-2">
					<div class="flex items-center gap-1.5 text-xs text-[var(--text-tertiary)]">
						<Badge variant="neutral">{unitNames.length} units</Badge>
						{#if podUnitCount > 0}
							<Badge variant="secondary">{podUnitCount} pod</Badge>
						{/if}
						{#if containerUnitCount > 0}
							<Badge variant="secondary">{containerUnitCount} containers</Badge>
						{/if}
					</div>
					<div class="flex items-center gap-1">
						<Button
							variant="secondary"
							size="xs"
							class="min-h-[28px] min-w-[28px] p-1.5"
							disabled={selectedUnitIndex <= 0}
							title="Previous unit"
							onclick={() => {
								if (selectedUnitIndex > 0) {
									selectedUnitName = unitNames[selectedUnitIndex - 1];
									showFullBundle = false;
								}
							}}
						>
							<CaretLeft size={14} />
						</Button>
						<span
							class="min-w-[44px] text-center font-mono text-[11px] text-[var(--text-tertiary)]"
						>
							{selectedUnitIndex + 1}/{unitNames.length}
						</span>
						<Button
							variant="secondary"
							size="xs"
							class="min-h-[28px] min-w-[28px] p-1.5"
							disabled={selectedUnitIndex < 0 || selectedUnitIndex >= unitNames.length - 1}
							title="Next unit"
							onclick={() => {
								if (selectedUnitIndex < unitNames.length - 1) {
									selectedUnitName = unitNames[selectedUnitIndex + 1];
									showFullBundle = false;
								}
							}}
						>
							<CaretRight size={14} />
						</Button>
					</div>
					<Button
						variant={showFullBundle ? 'primary' : 'secondary'}
						size="xs"
						class="gap-1"
						onclick={() => (showFullBundle = !showFullBundle)}
					>
						<Files size={13} />
						<span>{showFullBundle ? 'Back to single file' : 'View full bundle'}</span>
					</Button>
				</div>
			</div>
		</LayerCard>
	{/if}

	<LayerCard class="overflow-hidden p-0">
		<div
			class="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--border-subtle)] px-5 py-3.5"
		>
			<div class="flex flex-col gap-0.5">
				<h3 class="m-0 text-sm font-semibold text-[var(--text-primary)]">
					{showFullBundle
						? 'Full Quadlet Bundle (read-only)'
						: selectedUnitName || 'Quadlet Unit File'}
				</h3>
				<p class="m-0 text-xs text-[var(--text-tertiary)]">
					{showFullBundle
						? 'Combined view of all unit files stored for this service. Switch back to single file to edit.'
						: 'Edits apply only to this unit file. Keep secrets in the Environment tab (EnvironmentFile=).'}
				</p>
			</div>

			{#if !showFullBundle}
				<div class="flex flex-wrap items-center gap-1.5">
					<span class="mr-1 text-[11px] font-medium text-[var(--text-tertiary)]">Snippets:</span>
					<Button
						variant="secondary"
						size="xs"
						onclick={() => insertSnippet('Volume=data:/data:Z')}
						class="gap-1 font-mono text-[11px]"
					>
						<Plus size={11} /> Volume
					</Button>
					<Button
						variant="secondary"
						size="xs"
						onclick={() =>
							insertSnippet(
								'EnvironmentFile=%h/.config/containers/systemd/' + service.name + '.env'
							)}
						class="gap-1 font-mono text-[11px]"
					>
						<Plus size={11} /> EnvFile
					</Button>
					<Button
						variant="secondary"
						size="xs"
						onclick={() => insertSnippet('AutoUpdate=registry')}
						class="gap-1 font-mono text-[11px]"
					>
						<Plus size={11} /> AutoUpdate
					</Button>
				</div>
			{/if}
		</div>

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
						</span>
						<code class="mt-1 font-mono text-[11px] text-[var(--color-kumo-default)]">
							{activateCmd}
						</code>
					</div>
				</Banner>
			{/if}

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
				<div class="flex flex-wrap items-center gap-3">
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

			{#if !showFullBundle && maskSecrets && hasInlineSecrets}
				<div
					class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-[var(--status-amber)]/40 bg-[var(--status-amber)]/10 px-3 py-2 text-xs text-[var(--text-primary)]"
				>
					<span>
						Read-only while inline <code class="font-mono">Environment=</code> secrets are masked. Reveal
						secrets to edit this unit directly.
					</span>
					<Button variant="secondary" size="xs" onclick={() => (maskSecrets = false)} class="gap-1">
						<Eye size={13} />
						<span>Reveal & edit</span>
					</Button>
				</div>
			{/if}

			<div class="overflow-hidden rounded-md border border-[var(--border)] shadow-inner">
				{#if showFullBundle}
					<CodeEditor
						value={displayedBundleText}
						language="quadlet"
						title="All units (bundle)"
						height="auto"
						readOnly={true}
					/>
				{:else if maskSecrets && hasInlineSecrets}
					<CodeEditor
						value={displayedUnitContent}
						language="quadlet"
						title={selectedUnitName}
						height="auto"
						readOnly={true}
					/>
				{:else}
					<CodeEditor
						value={currentUnitContent}
						language="quadlet"
						title={selectedUnitName}
						height="auto"
						onchange={updateSelectedUnit}
					/>
				{/if}
			</div>
		</div>

		<div
			class="flex flex-wrap items-center justify-between gap-3 border-t border-[var(--border)] bg-[var(--bg-panel)] px-5 py-3"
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
