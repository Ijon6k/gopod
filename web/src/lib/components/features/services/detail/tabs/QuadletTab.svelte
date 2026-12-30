<script lang="ts">
	import type { Service } from '$lib/types';
	import type { QuadletSupervisionDetail } from '$lib/api/services/types';
	import { api } from '$lib/api';
	import { dataStore } from '$lib/data';
	import { untrack } from 'svelte';
	import { Badge, Banner, LayerCard, useKumoToastManager } from 'kumo-svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';
	import Select from '$lib/components/ui/Select.svelte';
	import { errorToastOptions } from '$lib/utils/toast';
	import {
		Table,
		FileCode,
		SpinnerGap,
		Check,
		ShieldCheck,
		Lightning,
		ArrowsClockwise,
		WarningCircle,
		Play,
		Stop,
		ArrowCounterClockwise,
		TerminalWindow,
		CaretLeft,
		CaretRight
	} from 'phosphor-svelte';
	import QuadletEditorCard from '../QuadletEditorCard.svelte';
	import QuadletUnitCard from '../QuadletUnitCard.svelte';
	import PromotionWorkflowModal from '../advanced/PromotionWorkflowModal.svelte';
	import { splitQuadletText } from '$lib/parsers/quadlet-units';
	import { joinQuadletFiles, inferQuadletSourceType } from '../quadlet-promotion';

	interface Props {
		service: Service;
		onNavigateLogs?: (source: 'container' | 'journal') => void;
	}

	let { service, onNavigateLogs }: Props = $props();

	const toast = useKumoToastManager();

	// Supervision truth: the service is quadlet-managed when its type is
	// quadlet, or when it is a pod with the generated bundle recorded on it.
	let isQuadletManaged = $derived(
		service.type === 'quadlet' ||
			(service.type === 'pod' && (service.quadletConfig || '').trim() !== '')
	);

	let mode = $state<'structured' | 'raw'>('structured');

	// ── Structured editing state ────────────────────────────────────────────
	let loadedFor = $state('');
	let isLoadingPreview = $state(false);
	let previewError = $state('');
	let files = $state<Record<string, string>>({});
	let isValidating = $state(false);
	let validateResult = $state<{
		valid: boolean;
		output: string;
		dryRunMode?: 'binary' | 'ast';
		error?: string;
	} | null>(null);
	let isSaving = $state(false);

	// ── Systemd Supervision Status Bar state ────────────────────────────────
	let supervision = $state<QuadletSupervisionDetail | null>(null);
	let isLoadingStatus = $state(false);
	let controllingAction = $state<'start' | 'stop' | 'restart' | 'daemon-reload' | null>(null);
	let isDemoteDialogOpen = $state(false);
	let isDemoting = $state(false);

	let revertTargetLabel = $derived.by(() => {
		if (service.sourceType === 'database') return 'Database (Podman)';
		if (
			service.sourceType === 'compose' ||
			Boolean(service.composeYaml?.trim()) ||
			Boolean(service.composePath?.trim())
		) {
			return 'Compose';
		}
		if (service.sourceType === 'kubernetes' || Boolean(service.k8sYaml?.trim())) {
			return 'Kubernetes Pod';
		}
		if (service.sourceType === 'pod' || service.inPod) return 'Pod';
		if (
			service.sourceType === 'git' ||
			Boolean(service.githubRepo?.trim()) ||
			Boolean(service.source?.trim())
		) {
			return 'Application (Podman)';
		}
		return 'Podman Container';
	});

	let supervisionBadgeText = $derived.by(() => {
		if (!supervision) return 'Checking systemd…';
		if (!supervision.hasUserManager) return 'Unsupervised (fallback-direct)';
		if (supervision.activeState) {
			return supervision.subState
				? `${supervision.activeState} (${supervision.subState})`
				: supervision.activeState;
		}
		return supervision.active ? 'active (running)' : 'inactive';
	});

	let supervisionStateColor = $derived.by(() => {
		if (!supervision || !supervision.hasUserManager) return 'text-[var(--status-amber)]';
		if (supervision.activeState === 'active') return 'text-[var(--status-green)]';
		if (supervision.activeState === 'failed') return 'text-[var(--status-red)]';
		if (supervision.activeState === 'activating' || supervision.activeState === 'reloading') {
			return 'text-[var(--status-amber)]';
		}
		return 'text-[var(--text-secondary)]';
	});

	async function loadSupervisionStatus() {
		if (!isQuadletManaged) return;
		isLoadingStatus = true;
		try {
			supervision = await api.services.getQuadletStatus(service.id);
		} catch {
			// Keep previous snapshot if transient error
		} finally {
			isLoadingStatus = false;
		}
	}

	async function handleSystemdControl(action: 'start' | 'stop' | 'restart' | 'daemon-reload') {
		controllingAction = action;
		toast.add({
			title: `Systemd ${action} started…`,
			description: supervision?.unitService
				? `Running systemctl --user ${action} on ${supervision.unitService} in the background.`
				: `Running systemctl --user ${action} in the background.`,
			variant: 'info'
		});
		try {
			supervision = await api.services.controlQuadlet(service.id, action);
			await dataStore.refreshRuntime().catch(() => {});
			toast.add({
				title: `Systemd ${action} completed`,
				description: supervision.unitService
					? `${supervision.unitService}: ${supervision.activeState || 'updated'}`
					: 'Systemd user daemon updated.',
				variant: 'success'
			});
		} catch (err: any) {
			await loadSupervisionStatus();
			toast.add(
				errorToastOptions(
					`Systemd ${action} failed`,
					err?.response?.data?.error || err?.message || `Could not run systemctl --user ${action}`
				)
			);
		} finally {
			controllingAction = null;
		}
	}

	async function handleConfirmDemote() {
		isDemoting = true;
		toast.add({
			title: `Reverting to ${revertTargetLabel}…`,
			description: 'Removing Quadlet units and redeploying in-place in the background.',
			variant: 'info'
		});
		try {
			await api.services.demoteQuadlet(service.id);
			isDemoteDialogOpen = false;
			await Promise.allSettled([dataStore.fetchInitialData(0), dataStore.refreshRuntime()]);
			toast.add({
				title: `Reverted to ${revertTargetLabel}`,
				description:
					'Quadlet units were removed and the service was restored in-place with all metadata intact.',
				variant: 'success'
			});
		} catch (err: any) {
			toast.add(
				errorToastOptions(
					'Revert failed',
					err?.response?.data?.error || err?.message || 'Could not revert service from Quadlet'
				)
			);
		} finally {
			isDemoting = false;
		}
	}

	let units = $derived(
		[...splitQuadletText(toBundle(files))].sort((a, b) => {
			// Put .pod unit first so operators see shared network/ports immediately (Serial Position Effect).
			const aPod = a.name.endsWith('.pod') ? 0 : 1;
			const bPod = b.name.endsWith('.pod') ? 0 : 1;
			if (aPod !== bPod) return aPod - bPod;
			return a.name.localeCompare(b.name);
		})
	);

	let selectedUnitName = $state('');

	$effect(() => {
		if (units.length === 0) {
			selectedUnitName = '';
			return;
		}
		if (!units.some((u) => u.name === selectedUnitName)) {
			selectedUnitName = units[0].name;
		}
	});

	let selectedUnitIndex = $derived(units.findIndex((u) => u.name === selectedUnitName));
	let selectedUnit = $derived(
		selectedUnitIndex >= 0 ? units[selectedUnitIndex] : (units[0] ?? null)
	);
	let podUnitCount = $derived(units.filter((u) => u.name.endsWith('.pod')).length);
	let containerUnitCount = $derived(units.filter((u) => u.name.endsWith('.container')).length);

	function formatUnitOptionLabel(name: string): string {
		if (name.endsWith('.pod')) return `${name} — Pod`;
		if (name.endsWith('.network')) return `${name} — Network`;
		if (name.endsWith('.volume')) return `${name} — Volume`;
		return `${name} — Container`;
	}

	function toBundle(map: Record<string, string>): string {
		const entries = Object.entries(map);
		if (entries.length <= 1) return entries[0]?.[1] ?? '';
		return entries
			.map(([fname, content]) => {
				const body = content.replace(/^#\s*File:.*\r?\n/i, '').trim();
				return `# File: ${fname}\n${body}`;
			})
			.join('\n---\n');
	}

	async function loadPreview() {
		isLoadingPreview = true;
		previewError = '';
		validateResult = null;
		try {
			const res = await api.services.quadletPreview(service.id);
			files = res.files || {};
			if (Object.keys(files).length === 0) {
				previewError = res.error || 'The generator produced no unit files for this service.';
			}
		} catch (err: any) {
			previewError = err?.message || 'Failed to generate unit files';
			toast.add(
				errorToastOptions(
					'Quadlet preview failed',
					err?.message || 'Could not load generated unit files'
				)
			);
		} finally {
			isLoadingPreview = false;
		}
	}

	// Preview once per service so per-unit cards always mirror what is on disk.
	$effect(() => {
		if (!isQuadletManaged) return;
		if (loadedFor === service.id) return;
		loadedFor = service.id;
		untrack(() => {
			loadPreview();
			loadSupervisionStatus();
		});
	});

	function handleApplyUnit(name: string, nextContent: string) {
		files = { ...files, [name]: nextContent };
		toast.add({
			title: 'Changes applied locally',
			description: 'Use “Save unit files” to persist, or Validate to dry-run the current text.',
			variant: 'info'
		});
	}

	async function handleValidate() {
		isValidating = true;
		validateResult = null;
		toast.add({
			title: 'Validating Quadlet units…',
			description: 'Checking unit syntax in the background.',
			variant: 'info'
		});
		try {
			const res = await api.services.validateQuadlet(service.id, { files: { ...files } });
			validateResult = {
				valid: res.valid,
				output: res.output,
				dryRunMode: res.dryRunMode,
				error: res.error
			};
			const modeLabel = res.dryRunMode === 'binary' ? 'quadlet -dryrun' : 'AST syntax validator';
			toast.add({
				title: res.valid ? 'Validation passed' : 'Validation failed',
				description:
					res.error || (res.valid ? `Every unit passed ${modeLabel}` : 'See the validation output'),
				variant: res.valid ? 'success' : 'error'
			});
		} catch (err: any) {
			toast.add(
				errorToastOptions(
					'Validation request failed',
					err?.message || 'Could not reach the backend validator'
				)
			);
		} finally {
			isValidating = false;
		}
	}

	async function handleSave() {
		isSaving = true;
		try {
			service.quadletConfig = toBundle(files);
			await dataStore.updateService(service);
			toast.add({
				title: 'Quadlet unit files saved',
				description: 'Persisted configuration reloaded through systemd.',
				variant: 'success'
			});
			// Reload so the cards reflect the backend-healed truth.
			loadedFor = '';
		} catch (err: any) {
			toast.add(
				errorToastOptions('Save failed', err?.message || 'Could not save Quadlet configuration')
			);
		} finally {
			isSaving = false;
		}
	}

	// ── Promotion flow (single source: the backend preview endpoint) ────────
	let isPromotionReviewOpen = $state(false);
	let isPromoting = $state(false);
	let isValidatingDryRun = $state(false);
	let validationMessage = $state<{ text: string; success: boolean } | null>(null);
	let activePromoTab = $state('');
	let promoFiles = $state<Record<string, string>>({});
	let promoCode = $state('');
	let dryrunOutput = $state('');

	async function startPromotionFlow() {
		isPromoting = false;
		isValidatingDryRun = false;
		isLoadingPreview = true;
		try {
			const res = await api.services.quadletPreview(service.id);
			promoFiles = res.files || {};
			const firstKey = Object.keys(promoFiles)[0] || '';
			activePromoTab = firstKey;
			promoCode = promoFiles[firstKey] || '';
			const isBinary = res.dryRunMode === 'binary';
			validationMessage = res.valid
				? {
						text: isBinary
							? 'Generated unit files passed the real quadlet -dryrun. Review and activate.'
							: 'Generated unit files passed AST syntax validation (host quadlet binary unavailable). Review and activate.',
						success: true
					}
				: {
						text: `Generated units failed ${isBinary ? 'quadlet -dryrun' : 'AST validation'}: ${res.error || 'invalid definition'}`,
						success: false
					};
			dryrunOutput = res.dryrun || '';
			isPromotionReviewOpen = true;
		} catch (err: any) {
			toast.add(
				errorToastOptions(
					'Quadlet preview failed',
					err?.message || 'Could not generate unit files for promotion'
				)
			);
		} finally {
			isLoadingPreview = false;
		}
	}

	function handleSwitchPromoTab(tabKey: string) {
		promoFiles[activePromoTab] = promoCode;
		activePromoTab = tabKey;
		promoCode = promoFiles[tabKey] || '';
	}

	async function handlePromoDryRun() {
		isValidatingDryRun = true;
		validationMessage = null;
		dryrunOutput = '';
		promoFiles[activePromoTab] = promoCode;
		try {
			const res = await api.services.validateQuadlet(service.id, { files: { ...promoFiles } });
			const isBinary = res.dryRunMode === 'binary';
			validationMessage = {
				text: res.valid
					? isBinary
						? 'Pre-flight dry-run passed! The Podman Quadlet generator validated every unit without errors.'
						: 'Pre-flight AST validation passed (host quadlet binary unavailable for full dry-run).'
					: `Pre-flight validation failed: ${res.error || 'Invalid Quadlet unit definition'}`,
				success: res.valid
			};
			dryrunOutput = res.output;
		} catch (err: any) {
			validationMessage = {
				text: `Dry-run request error: ${err?.message || 'Failed to connect to backend validator'}`,
				success: false
			};
		} finally {
			isValidatingDryRun = false;
		}
	}

	async function handleConfirmPromotion() {
		isPromoting = true;
		const originalType = service.type;
		const originalTarget = service.runtimeTarget;

		service.sourceType = inferQuadletSourceType(service, originalType);
		service.quadletConfig = joinQuadletFiles(promoFiles, activePromoTab, promoCode);
		service.type = 'quadlet';
		service.runtimeTarget = 'quadlet';

		try {
			await dataStore.updateService(service);
			const dep = await dataStore.deployService(service.id, 'promote-quadlet');
			toast.add({
				title: 'Quadlet promotion started',
				description: `Deploying and activating systemd Quadlet units for ${service.name}…`,
				variant: 'info'
			});
			isPromotionReviewOpen = false;
			loadedFor = '';
			if (dep?.id) {
				const deadline = Date.now() + 30000;
				while (Date.now() < deadline) {
					await new Promise((r) => setTimeout(r, 1500));
					const cur = await api.services.getDeployment(dep.id).catch(() => null);
					if (!cur || cur.status === 'building' || cur.status === 'deploying') continue;
					await Promise.allSettled([
						dataStore.fetchInitialData(0),
						dataStore.refreshRuntime(),
						loadSupervisionStatus()
					]);
					if (cur.status === 'success') {
						toast.add({
							title: 'Promoted to Systemd Quadlet',
							description: `Workload ${service.name} is active under Quadlet supervision.`,
							variant: 'success'
						});
					} else {
						toast.add(
							errorToastOptions(
								'Promotion Deployment Failed',
								`Status: ${cur.status}. Check deployment logs for details.`
							)
						);
					}
					break;
				}
			}
		} catch (err: any) {
			service.type = originalType;
			service.runtimeTarget = originalTarget;
			await dataStore.updateService(service).catch(() => {});
			validationMessage = {
				text: `Promotion activation failed: ${err?.message || 'systemd daemon-reload error'}. Previous state restored.`,
				success: false
			};
			toast.add(
				errorToastOptions(
					'Promotion Failed (Rolled Back)',
					err?.message || 'Systemd daemon-reload failed. Restored to previous state.'
				)
			);
		} finally {
			isPromoting = false;
		}
	}
</script>

<div class="flex w-full flex-col gap-4">
	{#if !isQuadletManaged}
		<!-- Not yet supervised: the promotion workspace -->
		<LayerCard class="w-full shadow-xs">
			<div class="flex flex-col justify-between gap-3 p-5 sm:flex-row sm:items-center">
				<div class="flex flex-col gap-1">
					<div class="flex items-center gap-2">
						<Lightning size={16} weight="fill" class="text-[var(--accent)]" />
						<span class="text-sm font-semibold text-[var(--text-primary)]">
							Systemd Quadlet Supervision
						</span>
					</div>
					<span class="max-w-2xl text-xs text-[var(--text-tertiary)]">
						Generate declarative unit files from this service's current configuration through the
						backend Podman Quadlet generator. Multi-container Compose stacks default to an isolated
						<code class="font-[var(--font-mono)] text-[var(--accent)]">.network</code> bridge with
						<code class="font-[var(--font-mono)] text-[var(--accent)]">NetworkAlias</code> DNS and
						<code class="font-[var(--font-mono)] text-[var(--accent)]">EnvironmentFile</code> (or a
						<code class="font-[var(--font-mono)] text-[var(--accent)]">.pod</code> when Pod mode is enabled).
						Review them, dry-run the bundle, then activate under systemd user supervision.
					</span>
				</div>
				<Button
					variant="primary"
					size="sm"
					disabled={isLoadingPreview}
					onclick={startPromotionFlow}
					class="shrink-0 gap-1.5"
				>
					{#if isLoadingPreview}
						<SpinnerGap size={14} class="animate-spin" /> Generating…
					{:else}
						<Lightning size={14} weight="bold" />
						<span>Generate unit files (preview)</span>
					{/if}
				</Button>
			</div>
		</LayerCard>
	{:else}
		<!-- Systemd Supervision Status Bar -->
		<LayerCard class="w-full shadow-xs">
			<div class="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
				<div class="flex flex-wrap items-center gap-2.5 text-xs">
					<ShieldCheck size={16} class={supervisionStateColor} />
					<span class="font-semibold text-[var(--text-primary)]">
						{supervision?.unitService || service.quadletUnit || `${service.name}.service`}
					</span>
					<Badge variant="secondary" class="font-mono text-[11px] {supervisionStateColor}">
						{supervisionBadgeText}
					</Badge>
					{#if supervision && (supervision.execMainStatus !== 0 || supervision.activeState === 'failed')}
						<span class="font-mono text-[11px] text-[var(--status-red)]">
							ExecMainStatus={supervision.execMainStatus}
							{#if supervision.result && supervision.result !== 'success'}
								({supervision.result})
							{/if}
						</span>
					{/if}
					{#if supervision && supervision.nRestarts > 0}
						<span class="font-mono text-[11px] text-[var(--text-tertiary)]">
							Restarts: {supervision.nRestarts}
						</span>
					{/if}
					{#if supervision?.loadError}
						<span class="text-[11px] text-[var(--status-red)]">
							LoadError: {supervision.loadError}
						</span>
					{/if}
				</div>

				<div class="flex flex-wrap items-center gap-1.5">
					<Button
						variant="secondary"
						size="xs"
						disabled={controllingAction !== null || !supervision?.hasUserManager}
						onclick={() => handleSystemdControl('start')}
						title="Start systemd user unit"
						class="gap-1"
					>
						<Play size={12} weight="fill" />
						<span>Start</span>
					</Button>
					<Button
						variant="secondary"
						size="xs"
						disabled={controllingAction !== null || !supervision?.hasUserManager}
						onclick={() => handleSystemdControl('stop')}
						title="Stop systemd user unit"
						class="gap-1"
					>
						<Stop size={12} weight="fill" />
						<span>Stop</span>
					</Button>
					<Button
						variant="secondary"
						size="xs"
						disabled={controllingAction !== null || !supervision?.hasUserManager}
						onclick={() => handleSystemdControl('restart')}
						title="Restart systemd user unit"
						class="gap-1"
					>
						<ArrowsClockwise
							size={12}
							class={controllingAction === 'restart' ? 'animate-spin' : ''}
						/>
						<span>Restart</span>
					</Button>
					<Button
						variant="secondary"
						size="xs"
						disabled={controllingAction !== null || !supervision?.hasUserManager}
						onclick={() => handleSystemdControl('daemon-reload')}
						title="Run systemctl --user daemon-reload"
						class="gap-1"
					>
						<ArrowsClockwise
							size={12}
							class={controllingAction === 'daemon-reload' || isLoadingStatus ? 'animate-spin' : ''}
						/>
						<span>Daemon Reload</span>
					</Button>
					{#if onNavigateLogs}
						<Button
							variant="ghost"
							size="xs"
							onclick={() => onNavigateLogs('journal')}
							title="Open systemd journal logs for this service"
							class="gap-1 text-[var(--accent)]"
						>
							<TerminalWindow size={12} />
							<span>Systemd Journal</span>
						</Button>
					{/if}
					<Button
						variant="secondary-destructive"
						size="xs"
						disabled={isDemoting}
						onclick={() => (isDemoteDialogOpen = true)}
						title={`Revert in-place to ${revertTargetLabel} without losing metadata`}
						class="gap-1"
					>
						<ArrowCounterClockwise size={12} />
						<span>Revert to {revertTargetLabel}</span>
					</Button>
				</div>
			</div>
		</LayerCard>

		<!-- Mode switch bar -->
		<div class="flex flex-wrap items-center justify-between gap-3">
			<div
				class="flex items-center gap-1 rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-surface)] p-1"
			>
				<button
					type="button"
					onclick={() => (mode = 'structured')}
					class="flex cursor-pointer items-center gap-1.5 rounded px-3 py-1.5 text-xs font-medium transition-colors {mode ===
					'structured'
						? 'bg-[var(--accent)] text-white shadow-xs'
						: 'bg-transparent text-[var(--text-secondary)] hover:text-[var(--text-primary)]'}"
				>
					<Table size={14} /> Structured (recommended)
				</button>
				<button
					type="button"
					onclick={() => (mode = 'raw')}
					class="flex cursor-pointer items-center gap-1.5 rounded px-3 py-1.5 text-xs font-medium transition-colors {mode ===
					'raw'
						? 'bg-[var(--accent)] text-white shadow-xs'
						: 'bg-transparent text-[var(--text-secondary)] hover:text-[var(--text-primary)]'}"
				>
					<FileCode size={14} /> Raw INI
				</button>
			</div>
			{#if mode === 'structured'}
				<div class="flex items-center gap-2">
					<Button
						variant="secondary"
						size="sm"
						disabled={isLoadingPreview}
						onclick={loadPreview}
						class="gap-1.5"
					>
						<ArrowsClockwise size={13} /> Reload
					</Button>
					<Button
						variant="secondary"
						size="sm"
						disabled={isValidating || isLoadingPreview}
						onclick={handleValidate}
						class="gap-1.5"
					>
						<ShieldCheck size={14} /> Validate
					</Button>
					<Button
						variant="primary"
						size="sm"
						disabled={isSaving || isLoadingPreview}
						onclick={handleSave}
						class="gap-1.5"
					>
						{#if isSaving}
							<SpinnerGap size={13} class="animate-spin" /> Saving…
						{:else}
							<Check size={13} weight="bold" /> Save unit files
						{/if}
					</Button>
				</div>
			{/if}
		</div>

		{#if mode === 'structured'}
			{#if isLoadingPreview}
				<div
					class="flex items-center justify-center gap-2 py-16 text-xs text-[var(--text-tertiary)]"
				>
					<SpinnerGap size={18} class="animate-spin text-[var(--accent)]" /> Generating unit files…
				</div>
			{:else if previewError}
				<Banner variant="alert" class="shadow-xs">
					{#snippet icon()}
						<WarningCircle size={18} weight="fill" class="text-kumo-warning shrink-0" />
					{/snippet}
					<div class="flex flex-wrap items-center justify-between gap-3">
						<div class="flex flex-col gap-0.5">
							<span class="text-xs font-semibold text-[var(--text-primary)]">
								Unit preview failed
							</span>
							<span class="text-xs text-[var(--text-secondary)]">{previewError}</span>
						</div>
						<Button
							variant="secondary-destructive"
							size="xs"
							disabled={isDemoting}
							onclick={() => (isDemoteDialogOpen = true)}
							class="shrink-0 gap-1"
						>
							<ArrowCounterClockwise size={12} />
							<span>Revert to {revertTargetLabel}</span>
						</Button>
					</div>
				</Banner>
			{:else if Object.keys(files).length === 0}
				<LayerCard class="w-full shadow-xs">
					<div class="p-8 text-center text-xs text-[var(--text-tertiary)]">
						No unit files yet. Use “Reload” to generate them from the service configuration.
					</div>
				</LayerCard>
			{:else}
				{#if units.length > 1}
					<LayerCard class="w-full p-3 shadow-xs">
						<div class="flex flex-wrap items-center justify-between gap-3">
							<div class="flex min-w-[260px] flex-1 items-center gap-2.5">
								<span class="shrink-0 text-xs font-medium text-[var(--text-secondary)]">Unit</span>
								<div class="min-w-[220px] flex-1">
									<Select
										required={true}
										size="sm"
										value={selectedUnitName}
										onValueChange={(v: unknown) => {
											if (typeof v === 'string' && v) selectedUnitName = v;
										}}
										options={units.map((u) => ({
											label: formatUnitOptionLabel(u.name),
											value: u.name
										}))}
									/>
								</div>
							</div>
							<div class="flex items-center gap-2">
								<div class="flex items-center gap-1.5 text-xs text-[var(--text-tertiary)]">
									<Badge variant="neutral">{units.length} units</Badge>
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
											if (selectedUnitIndex > 0)
												selectedUnitName = units[selectedUnitIndex - 1].name;
										}}
									>
										<CaretLeft size={14} />
									</Button>
									<span
										class="min-w-[44px] text-center font-mono text-[11px] text-[var(--text-tertiary)]"
									>
										{selectedUnitIndex + 1}/{units.length}
									</span>
									<Button
										variant="secondary"
										size="xs"
										class="min-h-[28px] min-w-[28px] p-1.5"
										disabled={selectedUnitIndex < 0 || selectedUnitIndex >= units.length - 1}
										title="Next unit"
										onclick={() => {
											if (selectedUnitIndex < units.length - 1) {
												selectedUnitName = units[selectedUnitIndex + 1].name;
											}
										}}
									>
										<CaretRight size={14} />
									</Button>
								</div>
							</div>
						</div>
					</LayerCard>
				{/if}

				{#if selectedUnit}
					<QuadletUnitCard unit={selectedUnit} onApply={handleApplyUnit} />
				{/if}

				{#if validateResult}
					<div
						class="flex flex-col gap-2 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)] p-4"
					>
						<span
							class="flex items-center gap-2 text-xs font-semibold {validateResult.valid
								? 'text-[var(--status-green)]'
								: 'text-[var(--status-red)]'}"
						>
							{#if validateResult.valid}
								<ShieldCheck size={14} />
								{validateResult.dryRunMode === 'binary'
									? 'quadlet -dryrun passed — verbatim generator output'
									: 'AST validation passed (host quadlet binary unavailable for full dry-run)'}
							{:else}
								<WarningCircle size={14} />
								{validateResult.dryRunMode === 'binary'
									? 'quadlet -dryrun failed'
									: 'AST validation failed'}{validateResult.error
									? `: ${validateResult.error}`
									: ''}
							{/if}
						</span>
						<pre
							class="m-0 max-h-72 overflow-auto rounded-md border border-[var(--border-subtle)] bg-[var(--bg-table-header)] p-3 font-mono text-[11px] leading-relaxed whitespace-pre-wrap text-[var(--text-secondary)] select-text">{validateResult.output ||
								'(no output — see error above)'}</pre>
					</div>
				{/if}
			{/if}
		{:else}
			<QuadletEditorCard {service} />
		{/if}
	{/if}

	<!-- Promotion review modal (single promotion flow for every workload type) -->
	<PromotionWorkflowModal
		bind:isOpen={isPromotionReviewOpen}
		{service}
		bind:podFiles={promoFiles}
		bind:activePromoTab
		bind:promoCode
		bind:validationMessage
		bind:dryrunOutput
		{isPromoting}
		{isValidatingDryRun}
		onSwitchTab={handleSwitchPromoTab}
		onValidateDryRun={handlePromoDryRun}
		onConfirm={handleConfirmPromotion}
		onCancel={() => (isPromotionReviewOpen = false)}
	/>

	<!-- In-place Revert / Demote confirmation modal -->
	<ConfirmDialog
		open={isDemoteDialogOpen}
		title={`Revert to ${revertTargetLabel}?`}
		description={`This will stop and remove the systemd Quadlet unit files for "${service.name}" and redeploy it in-place as a ${revertTargetLabel} service. Your GitHub App / private repository link, domains & Caddy routes, environment variables, deployment history, and named volumes will remain intact.`}
		confirmText={`Revert to ${revertTargetLabel}`}
		isConfirming={isDemoting}
		variant="warning"
		onconfirm={handleConfirmDemote}
		oncancel={() => (isDemoteDialogOpen = false)}
	/>
</div>
