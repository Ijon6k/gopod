<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import { dataStore } from '$lib/data';
	import { formatBytes, formatTimeAgo, pluralize } from '$lib/utils/format';
	import { describeCron } from '$lib/utils/cron';
	import type { VolumeSnapshot } from '$lib/api/storage/types';
	import {
		Banner,
		Button,
		CopyButton,
		Field,
		Select,
		Switch,
		LayerCard,
		Table,
		TableHeader,
		TableHead,
		TableBody,
		TableRow,
		TableCell,
		Badge,
		Empty,
		InputGroup,
		InputGroupAddon,
		InputGroupButton,
		InputGroupInput,
		CronScheduleInput,
		ConfirmDialog,
		Modal
	} from '$lib/components/ui';
	import type {
		DecryptBackupKeyResult,
		KeyStatusResponse,
		RecoveryKeyGenerated,
		RecoveryKeyStatus,
		SystemBackupVerification
	} from '$lib/api/system/types';
	import { useKumoToastManager } from 'kumo-svelte';
	import { errorToastOptions } from '$lib/utils/toast';
	import BackupDestinationsCard from '$lib/components/features/storage/BackupDestinationsCard.svelte';
	import {
		Archive,
		ArrowClockwise,
		ArrowRight,
		CalendarCheck,
		DownloadSimple,
		Trash,
		CircleNotch,
		FileArchive,
		FileMagnifyingGlass,
		WarningCircle,
		CloudCheck,
		CloudWarning,
		ClockCounterClockwise,
		CheckCircle,
		Minus,
		Plus,
		Database,
		Key,
		ShieldCheck,
		Sliders
	} from 'phosphor-svelte';

	const toast = useKumoToastManager();

	let backups = $state<VolumeSnapshot[]>([]);
	let keyStatus = $state<KeyStatusResponse | null>(null);
	let recoveryKey = $state<RecoveryKeyStatus | null>(null);
	let isLoadingKey = $state(true);
	let isLoading = $state(true);
	let loadFailed = $state(false);
	let isBackingUp = $state(false);
	let isSavingSchedule = $state(false);

	// Optional X25519 recovery key state
	let isGeneratingRecoveryKey = $state(false);
	let isDisablingRecoveryKey = $state(false);
	let showDisableRecoveryConfirm = $state(false);
	let generatedRecoveryKey = $state<RecoveryKeyGenerated | null>(null);

	// Dry-run decryption verification state
	let testDecryptSecret = $state('');
	let testDecryptResult = $state<DecryptBackupKeyResult | null>(null);
	let isTestingDecrypt = $state(false);

	// Manual backup form
	let selectedDestination = $state('');

	// Schedule form
	let schedCron = $state('0 3 * * *');
	let schedRetention = $state(7);
	let schedDestination = $state('');
	let schedEnabled = $state(true);

	// Delete confirmation
	let snapToDelete = $state<string | null>(null);
	let isDeleting = $state(false);

	// Archive verification report
	let verifyTarget = $state<VolumeSnapshot | null>(null);
	let verifyResult = $state<SystemBackupVerification | null>(null);
	let isVerifying = $state(false);

	const httpDestinations = $derived(
		dataStore.backupDestinations.filter((d) =>
			d.endpoint.trim().toLowerCase().startsWith('http://')
		)
	);

	const totalArchiveBytes = $derived(backups.reduce((sum, snap) => sum + (snap.sizeBytes ?? 0), 0));
	const latestBackup = $derived(backups.length > 0 ? backups[0] : null);
	const cronSummary = $derived(describeCron(schedCron));

	// Single source for both destination selects on this tab.
	const destinationItems = $derived([
		{ label: '— Local only —', value: '' },
		...dataStore.backupDestinations.map((d) => ({ label: d.name, value: d.id }))
	]);

	function clampRetention(next: number | string): number {
		const n = Math.floor(Number(next));
		if (!Number.isFinite(n)) return 7;
		return Math.min(365, Math.max(1, n));
	}

	async function loadBackupData() {
		try {
			const [historyList, schedRes, keyRes, recoveryRes] = await Promise.all([
				api.system.listBackups(),
				api.system.getBackupSchedule().catch(() => null),
				api.system.getKeyStatus().catch(() => null),
				api.system.getRecoveryKeyStatus().catch(() => null),
				dataStore.fetchBackupDestinations().catch(() => null)
			]);
			backups = historyList;
			loadFailed = false;
			if (keyRes) {
				keyStatus = keyRes;
			}
			if (recoveryRes) {
				recoveryKey = recoveryRes;
			}
			if (schedRes) {
				// Form fields are the single source of truth for the UI; schedule
				// metadata only feeds them (no duplicated read/write state).
				schedCron = schedRes.cron;
				schedRetention = clampRetention(schedRes.retentionCount ?? 7);
				schedDestination = schedRes.destinationId ?? '';
				schedEnabled = schedRes.enabled;
			}
		} catch (err: unknown) {
			console.error('Failed to load system backup data:', err);
			loadFailed = true;
			const msg = err instanceof Error ? err.message : 'Unknown backend error';
			toast.add(
				errorToastOptions('Load failed', `Disaster recovery backups could not be loaded: ${msg}`)
			);
		} finally {
			isLoading = false;
			isLoadingKey = false;
		}
	}

	onMount(() => {
		void loadBackupData();
	});

	async function handleTriggerBackup() {
		isBackingUp = true;
		try {
			const created = await api.system.createBackup(selectedDestination || undefined);
			if (created.remoteStatus === 'synced') {
				toast.add({
					title: 'Instance backup completed',
					description: `Archive ${created.filename} created and mirrored to remote storage.`,
					variant: 'success'
				});
			} else {
				// HTTP 201 with a failed mirror is still a success condition for the
				// archive itself — but hiding the mirror failure would make the
				// off-host copy a silent assumption.
				toast.add({
					title: 'Local backup completed',
					description: `Archive ${created.filename} created, but the remote mirror copy failed: ${
						created.remoteError || 'unreachable destination'
					}`,
					variant: 'warning'
				});
			}
			await loadBackupData();
		} catch (err: unknown) {
			const msg = err instanceof Error ? err.message : 'Instance backup failed';
			toast.add(errorToastOptions('Backup failed', msg));
		} finally {
			isBackingUp = false;
		}
	}

	async function handleSaveSchedule() {
		const parts = schedCron.trim().split(/\s+/);
		if (parts.length !== 5) {
			toast.add(
				errorToastOptions(
					'Invalid cron expression',
					'Standard cron requires 5 fields (minute hour day month weekday).'
				)
			);
			return;
		}
		const retention = clampRetention(schedRetention);
		if (Number(schedRetention) !== retention) {
			// A cleared or mistyped field must not fall back silently to the
			// server default; state the correction explicitly.
			toast.add(
				errorToastOptions(
					'Invalid retention',
					'Retention copies must be a number between 1 and 365.'
				)
			);
			return;
		}

		isSavingSchedule = true;
		try {
			const saved = await api.system.setBackupSchedule({
				cron: schedCron.trim(),
				retentionCount: retention,
				destinationId: schedDestination || undefined,
				enabled: schedEnabled
			});
			// Reflect the values the backend actually stored (it clamps), so the
			// form never shows stale or edited-out numbers after a save.
			schedCron = saved.cron;
			schedRetention = clampRetention(saved.retentionCount ?? retention);
			schedDestination = saved.destinationId ?? '';
			schedEnabled = saved.enabled;
			toast.add({
				title: 'Schedule updated',
				description: 'Automated disaster recovery backup policy saved.',
				variant: 'success'
			});
		} catch (err: unknown) {
			const msg = err instanceof Error ? err.message : 'Failed to save schedule';
			toast.add(errorToastOptions('Save failed', msg));
		} finally {
			isSavingSchedule = false;
		}
	}

	function handleDownload(snap: VolumeSnapshot) {
		const url = api.volumes.getDownloadUrl(snap.id);
		const a = document.createElement('a');
		a.href = url;
		a.download = snap.filename;
		document.body.appendChild(a);
		a.click();
		document.body.removeChild(a);
	}

	async function handleVerify(snap: VolumeSnapshot) {
		if (isVerifying) return;
		isVerifying = true;
		verifyTarget = snap;
		verifyResult = null;
		try {
			// A backend report with valid=false still renders: the modal is the
			// product of the request, not an exception condition.
			verifyResult = await api.system.verifyBackup(snap.id);
		} catch (err: unknown) {
			const msg = err instanceof Error ? err.message : 'Verification request failed';
			verifyTarget = null;
			toast.add(errorToastOptions('Verification failed', msg));
		} finally {
			isVerifying = false;
		}
	}

	async function confirmDelete() {
		if (!snapToDelete || isDeleting) return;
		isDeleting = true;
		try {
			await api.volumes.deleteSnapshot(snapToDelete);
			toast.add({
				title: 'Backup deleted',
				description: 'Disaster recovery archive removed.',
				variant: 'success'
			});
			await loadBackupData();
		} catch (err: unknown) {
			const msg = err instanceof Error ? err.message : 'Delete failed';
			toast.add(errorToastOptions('Delete failed', msg));
		} finally {
			snapToDelete = null;
			isDeleting = false;
		}
	}

	async function handleGenerateRecoveryKey() {
		if (isGeneratingRecoveryKey) return;
		isGeneratingRecoveryKey = true;
		try {
			const res = await api.system.generateRecoveryKey();
			generatedRecoveryKey = res;
			recoveryKey = {
				enabled: true,
				mode: 'recovery_key',
				publicKey: res.publicKey,
				fingerprint: res.fingerprint
			};
			toast.add({
				title: 'Recovery key generated',
				description: 'Save the private recovery key now — it will not be shown again.',
				variant: 'success'
			});
		} catch (err: unknown) {
			const msg = err instanceof Error ? err.message : 'Failed to generate recovery key';
			toast.add(errorToastOptions('Generation failed', msg));
		} finally {
			isGeneratingRecoveryKey = false;
		}
	}

	async function confirmDisableRecoveryKey() {
		if (isDisablingRecoveryKey) return;
		isDisablingRecoveryKey = true;
		try {
			await api.system.disableRecoveryKey();
			recoveryKey = await api.system.getRecoveryKeyStatus().catch(() => ({
				enabled: false,
				mode: 'none'
			}));
			toast.add({
				title: 'Recovery key disabled',
				description: 'Future backups will no longer encrypt master.key with a recovery key.',
				variant: 'default'
			});
		} catch (err: unknown) {
			const msg = err instanceof Error ? err.message : 'Failed to disable recovery key';
			toast.add(errorToastOptions('Disable failed', msg));
		} finally {
			showDisableRecoveryConfirm = false;
			isDisablingRecoveryKey = false;
		}
	}

	function downloadRecoveryKeyFile(key: RecoveryKeyGenerated) {
		const content = [
			'GoPod Backup Recovery Key (X25519)',
			`Fingerprint: ${key.fingerprint}`,
			`Generated: ${new Date().toISOString()}`,
			'',
			'Store this private key safely offline. GoPod only keeps the public key.',
			'',
			key.privateKey,
			''
		].join('\n');
		const blob = new Blob([content], { type: 'text/plain;charset=utf-8' });
		const url = URL.createObjectURL(blob);
		const a = document.createElement('a');
		a.href = url;
		a.download = `gopod-recovery-key-${key.fingerprint}.txt`;
		document.body.appendChild(a);
		a.click();
		document.body.removeChild(a);
		URL.revokeObjectURL(url);
	}

	async function handleTestDecrypt() {
		if (!verifyTarget || !testDecryptSecret.trim() || isTestingDecrypt) return;
		isTestingDecrypt = true;
		testDecryptResult = null;
		try {
			testDecryptResult = await api.system.testDecryptBackup(
				verifyTarget.id,
				testDecryptSecret.trim()
			);
		} catch (err: unknown) {
			const msg = err instanceof Error ? err.message : 'Decryption probe failed';
			testDecryptResult = {
				valid: false,
				matchesManifest: false,
				error: msg
			};
		} finally {
			isTestingDecrypt = false;
		}
	}

	function closeVerifyModal() {
		verifyTarget = null;
		verifyResult = null;
		testDecryptSecret = '';
		testDecryptResult = null;
	}
</script>

<div class="flex flex-col gap-5">
	{#if httpDestinations.length > 0}
		<Banner variant="alert" size="sm">
			<div class="text-xs leading-relaxed">
				<strong>Unencrypted S3 transport:</strong>
				{httpDestinations.map((d) => d.name).join(', ')}
				{pluralize(httpDestinations.length, 'uses', 'use')} plain <code>http://</code>. System
				backups bundle your database and master key — use <code>https://</code> for any non-local or
				remote destination, or set <code>GOPOD_BACKUP_PASSPHRASE</code>.
			</div>
		</Banner>
	{/if}

	<!-- Tier 1: Status Summary Strip -->
	<div class="grid grid-cols-2 gap-3 lg:grid-cols-4">
		<LayerCard class="flex flex-col gap-1.5 p-4">
			<span class="text-[11px] font-medium text-[var(--text-tertiary)]">Backup schedule</span>
			<div class="flex items-center gap-2">
				<span
					class="h-2 w-2 shrink-0 rounded-full {schedEnabled
						? 'bg-[var(--status-green)]'
						: 'bg-[var(--text-tertiary)]'}"
				></span>
				<span class="text-sm font-semibold text-[var(--text-primary)]">
					{schedEnabled ? 'Active' : 'Paused'}
				</span>
			</div>
			<span class="truncate text-[11px] text-[var(--text-tertiary)]">
				{cronSummary.valid ? cronSummary.description : schedCron} · keep {schedRetention}
			</span>
		</LayerCard>

		<LayerCard class="flex flex-col gap-1.5 p-4">
			<span class="text-[11px] font-medium text-[var(--text-tertiary)]">Last backup</span>
			<span class="text-sm font-semibold text-[var(--text-primary)] tabular-nums">
				{latestBackup ? formatTimeAgo(latestBackup.createdAt) : 'Never'}
			</span>
			<span class="truncate text-[11px] text-[var(--text-tertiary)]">
				{latestBackup ? latestBackup.size : 'No snapshots yet'}
			</span>
		</LayerCard>

		<LayerCard class="flex flex-col gap-1.5 p-4">
			<span class="text-[11px] font-medium text-[var(--text-tertiary)]">Stored archives</span>
			<span class="text-sm font-semibold text-[var(--text-primary)] tabular-nums">
				{backups.length}
				{pluralize(backups.length, 'snapshot')}
			</span>
			<span class="truncate text-[11px] text-[var(--text-tertiary)]">
				{formatBytes(totalArchiveBytes)} · {dataStore.backupDestinations.length}
				{pluralize(dataStore.backupDestinations.length, 'remote')}
			</span>
		</LayerCard>

		<LayerCard class="flex flex-col gap-1.5 p-4">
			<span class="text-[11px] font-medium text-[var(--text-tertiary)]">Key protection</span>
			<div class="flex items-center gap-1.5">
				<ShieldCheck
					size={14}
					class={recoveryKey?.mode === 'recovery_key' ||
					recoveryKey?.mode === 'passphrase_env' ||
					keyStatus?.keyExists
						? 'text-[var(--status-green)]'
						: 'text-[var(--text-tertiary)]'}
				/>
				<span class="truncate text-sm font-semibold text-[var(--text-primary)]">
					{#if isLoadingKey}
						Checking...
					{:else if recoveryKey?.mode === 'recovery_key'}
						Recovery key active
					{:else if recoveryKey?.mode === 'passphrase_env'}
						Env passphrase
					{:else if keyStatus?.keyFromEnv}
						Env key
					{:else if keyStatus?.keyExists}
						Master key active
					{:else}
						Key missing
					{/if}
				</span>
			</div>
			{#if recoveryKey?.mode === 'recovery_key' && recoveryKey.fingerprint}
				<span class="truncate font-mono text-[11px] text-[var(--text-tertiary)]">
					fp: {recoveryKey.fingerprint}
				</span>
			{:else if recoveryKey?.mode === 'passphrase_env'}
				<span class="truncate font-mono text-[11px] text-[var(--text-tertiary)]">
					GOPOD_BACKUP_PASSPHRASE
				</span>
			{:else}
				<a
					href="/settings?tab=security"
					class="inline-flex items-center gap-1 text-[11px] font-medium text-[var(--accent)] hover:underline"
				>
					Manage in Security <ArrowRight size={11} />
				</a>
			{/if}
		</LayerCard>
	</div>

	<!-- Tier 2: Balanced 2-Column Primary Grid -->
	<div class="grid grid-cols-1 gap-5 lg:grid-cols-2">
		<!-- Manual Backup Trigger Card -->
		<LayerCard class="flex flex-col justify-between gap-5 p-5">
			<div class="flex flex-col gap-4">
				<div class="flex items-center justify-between border-b border-[var(--border-subtle)] pb-3">
					<div class="flex items-center gap-2">
						<Archive size={16} class="text-[var(--accent)]" />
						<h3 class="m-0 text-[13px] font-semibold text-[var(--text-primary)]">
							Create snapshot
						</h3>
					</div>
					<Badge variant="success">Full state</Badge>
				</div>

				<p class="m-0 text-xs leading-relaxed text-[var(--text-secondary)]">
					Package an atomic snapshot of the SQLite database, master encryption key, and reverse
					proxy configs into a single archive.
				</p>

				<!-- Compact inline asset pills -->
				<div class="flex flex-wrap items-center gap-1.5">
					<span
						class="inline-flex items-center gap-1.5 rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-1 text-[11px] font-medium text-[var(--text-secondary)]"
					>
						<Database size={12} class="text-[var(--accent)]" />
						<code class="font-mono text-[var(--text-primary)]">gopod.db</code>
					</span>
					<span
						class="inline-flex items-center gap-1.5 rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-1 text-[11px] font-medium text-[var(--text-secondary)]"
					>
						<Key size={12} class="text-[var(--accent)]" />
						<code class="font-mono text-[var(--text-primary)]">master.key</code>
					</span>
					<span
						class="inline-flex items-center gap-1.5 rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-1 text-[11px] font-medium text-[var(--text-secondary)]"
					>
						<Sliders size={12} class="text-[var(--accent)]" />
						Caddy &amp; Quadlets
					</span>
					<span
						class="inline-flex items-center gap-1.5 rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-1 text-[11px] font-medium text-[var(--text-secondary)]"
					>
						<CheckCircle size={12} class="text-[var(--status-green)]" />
						<code class="font-mono text-[var(--text-primary)]">manifest.json</code>
					</span>
				</div>

				<Field
					label="Remote mirror destination"
					description="Optionally push this backup archive to S3"
				>
					<Select
						bind:value={selectedDestination}
						items={destinationItems}
						placeholder="Select remote destination..."
						disabled={isBackingUp}
					/>
				</Field>
			</div>

			<Button
				variant="primary"
				size="base"
				class="w-full"
				disabled={isBackingUp}
				onclick={handleTriggerBackup}
			>
				{#if isBackingUp}
					<CircleNotch size={14} class="animate-spin" /> Packaging instance backup...
				{:else}
					<Archive size={14} /> Backup instance now
				{/if}
			</Button>
		</LayerCard>

		<!-- Automated Backup Schedule Card -->
		<LayerCard class="flex flex-col justify-between gap-5 p-5">
			<div class="flex flex-col gap-4">
				<div class="flex items-center justify-between border-b border-[var(--border-subtle)] pb-3">
					<div class="flex items-center gap-2">
						<CalendarCheck size={16} class="text-[var(--accent)]" />
						<h3 class="m-0 text-[13px] font-semibold text-[var(--text-primary)]">
							Automated schedule
						</h3>
					</div>
					<div class="flex items-center gap-2">
						<span class="text-xs text-[var(--text-secondary)]">
							{schedEnabled ? 'Active' : 'Paused'}
						</span>
						<Switch
							bind:checked={schedEnabled}
							disabled={isSavingSchedule}
							aria-label="Schedule active"
						/>
					</div>
				</div>

				<div class="flex flex-col gap-3.5">
					<CronScheduleInput
						id="instance-backup-cron"
						label="Backup schedule"
						bind:value={schedCron}
						disabled={isSavingSchedule}
					/>

					<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
						<Field label="Retention copies" description="Max archives retained">
							<InputGroup class="w-full">
								<InputGroupAddon>
									<InputGroupButton
										icon={Minus}
										aria-label="Decrease retention"
										disabled={schedRetention <= 1 || isSavingSchedule}
										onclick={() => (schedRetention = Math.max(1, Number(schedRetention) - 1))}
									/>
								</InputGroupAddon>
								<InputGroupInput
									type="number"
									min="1"
									max="365"
									bind:value={schedRetention}
									onchange={() => (schedRetention = clampRetention(schedRetention))}
									class="text-center font-mono text-xs"
									disabled={isSavingSchedule}
								/>
								<InputGroupAddon align="end">
									<InputGroupButton
										icon={Plus}
										aria-label="Increase retention"
										disabled={schedRetention >= 365 || isSavingSchedule}
										onclick={() => (schedRetention = Math.min(365, Number(schedRetention) + 1))}
									/>
								</InputGroupAddon>
							</InputGroup>
						</Field>

						<Field label="Remote mirror" description="S3 bucket destination">
							<Select
								bind:value={schedDestination}
								items={destinationItems}
								disabled={isSavingSchedule}
							/>
						</Field>
					</div>
				</div>
			</div>

			<Button
				variant="secondary"
				size="base"
				class="w-full"
				disabled={isSavingSchedule}
				onclick={handleSaveSchedule}
			>
				{#if isSavingSchedule}
					<CircleNotch size={14} class="animate-spin" /> Saving policy...
				{:else}
					Save schedule policy
				{/if}
			</Button>
		</LayerCard>
	</div>

	<!-- Optional Asymmetric Recovery Key Encryption Card -->
	<LayerCard class="flex flex-col gap-4 p-5">
		<div class="flex flex-wrap items-center justify-between gap-3">
			<div class="flex items-center gap-2">
				<Key size={16} class="text-[var(--accent)]" />
				<h3 class="m-0 text-[13px] font-semibold text-[var(--text-primary)]">
					Backup key encryption
				</h3>
				{#if recoveryKey?.mode === 'recovery_key'}
					<Badge variant="success">X25519 Recovery Key</Badge>
				{:else if recoveryKey?.mode === 'passphrase_env'}
					<Badge variant="neutral">Env Passphrase</Badge>
				{:else}
					<Badge variant="neutral">Standard (unencrypted)</Badge>
				{/if}
			</div>

			<div class="flex items-center gap-2">
				{#if recoveryKey?.mode === 'recovery_key'}
					<Button
						variant="secondary"
						size="sm"
						disabled={isGeneratingRecoveryKey}
						onclick={handleGenerateRecoveryKey}
					>
						{#if isGeneratingRecoveryKey}
							<CircleNotch size={13} class="animate-spin" /> Rotating...
						{:else}
							Rotate key
						{/if}
					</Button>
					<Button
						variant="secondary"
						size="sm"
						disabled={isDisablingRecoveryKey}
						onclick={() => (showDisableRecoveryConfirm = true)}
					>
						Disable
					</Button>
				{:else}
					<Button
						variant="secondary"
						size="sm"
						disabled={isGeneratingRecoveryKey}
						onclick={handleGenerateRecoveryKey}
					>
						{#if isGeneratingRecoveryKey}
							<CircleNotch size={13} class="animate-spin" /> Generating...
						{:else}
							<Key size={13} /> Generate recovery key
						{/if}
					</Button>
				{/if}
			</div>
		</div>

		<p class="m-0 text-xs leading-relaxed text-[var(--text-secondary)]">
			Optionally encrypt <code class="font-mono text-[var(--text-primary)]">master.key</code> inside backup
			archives using an X25519 public key. Scheduled backups stay unattended while off-host archives remain
			protected.
		</p>

		{#if recoveryKey?.mode === 'recovery_key' && recoveryKey.fingerprint}
			<div
				class="flex flex-wrap items-center justify-between gap-2 rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2 text-xs"
			>
				<span class="text-[var(--text-tertiary)]">Active public key fingerprint</span>
				<span class="font-mono text-[var(--text-primary)]">
					sha256:{recoveryKey.fingerprint}
				</span>
			</div>
		{/if}
	</LayerCard>

	<!-- Tier 3: Full-Width Data Tables -->
	<LayerCard class="flex flex-col gap-0 overflow-hidden p-0">
		<div class="flex items-center justify-between border-b border-[var(--border-subtle)] px-5 py-4">
			<div class="flex items-center gap-2">
				<ClockCounterClockwise size={16} class="text-[var(--accent)]" />
				<h3 class="m-0 text-[13px] font-semibold text-[var(--text-primary)]">
					Disaster recovery archives
				</h3>
			</div>
			<Badge variant="neutral">{backups.length} {pluralize(backups.length, 'snapshot')}</Badge>
		</div>

		{#if isLoading}
			<!-- Skeleton rows keep the card height stable while the list loads -->
			<div class="flex flex-col gap-2 p-5">
				<div class="h-9 animate-pulse rounded-[var(--radius-sm)] bg-[var(--bg-surface)]"></div>
				<div class="h-9 animate-pulse rounded-[var(--radius-sm)] bg-[var(--bg-surface)]"></div>
				<div class="h-9 animate-pulse rounded-[var(--radius-sm)] bg-[var(--bg-surface)]"></div>
			</div>
		{:else if loadFailed}
			<div class="p-8">
				<Empty
					size="sm"
					title="Backups could not be loaded"
					description="The backend did not respond while loading disaster recovery archives."
				>
					<Button variant="secondary" size="sm" onclick={loadBackupData}>
						<ArrowClockwise size={13} /> Retry
					</Button>
				</Empty>
			</div>
		{:else if backups.length === 0}
			<div class="p-8">
				<Empty
					size="sm"
					title="No disaster recovery archives"
					description="Generate a manual backup snapshot or configure the automated schedule to protect your instance state."
				>
					<Button
						variant="secondary"
						size="sm"
						onclick={handleTriggerBackup}
						disabled={isBackingUp}
					>
						{#if isBackingUp}
							<CircleNotch size={13} class="animate-spin" /> Packaging backup...
						{:else}
							<Archive size={13} /> Create first backup
						{/if}
					</Button>
				</Empty>
			</div>
		{:else}
			<div class="w-full overflow-x-auto md:overflow-x-visible">
				<Table class="w-full border-collapse text-left text-[13px]">
					<TableHeader
						class="sticky top-0 z-20 border-b border-[var(--border)] bg-[var(--bg-table-header)]"
					>
						<TableRow>
							<TableHead class="px-4 py-3 text-[12px] font-semibold text-[var(--text-tertiary)]">
								Archive filename
							</TableHead>
							<TableHead class="px-4 py-3 text-[12px] font-semibold text-[var(--text-tertiary)]">
								Size
							</TableHead>
							<TableHead class="px-4 py-3 text-[12px] font-semibold text-[var(--text-tertiary)]">
								Storage target
							</TableHead>
							<TableHead class="px-4 py-3 text-[12px] font-semibold text-[var(--text-tertiary)]">
								Created
							</TableHead>
							<TableHead
								class="px-4 py-3 text-right text-[12px] font-semibold text-[var(--text-tertiary)]"
							>
								Actions
							</TableHead>
						</TableRow>
					</TableHeader>
					<TableBody class="divide-y divide-[var(--border-subtle)]">
						{#each backups as snap (snap.id)}
							<TableRow class="hover:bg-[var(--bg-table-row-alt)]">
								<TableCell class="px-4 py-3 font-mono font-medium text-[var(--text-primary)]">
									<div class="flex items-center gap-2">
										<FileArchive size={15} class="shrink-0 text-[var(--accent)]" />
										<span class="truncate">{snap.filename}</span>
									</div>
								</TableCell>
								<TableCell class="px-4 py-3 font-mono text-[var(--text-secondary)] tabular-nums">
									{snap.size}
								</TableCell>
								<TableCell class="px-4 py-3">
									<span
										title={snap.remoteStatus === 'local-only'
											? `Mirror to remote failed: ${snap.remoteError || 'unreachable destination'}`
											: undefined}
									>
										{#if snap.remoteStatus === 'synced'}
											<Badge variant="success">
												<CloudCheck size={13} class="mr-1" /> Remote mirror
											</Badge>
										{:else if snap.remoteStatus === 'local-only'}
											<Badge variant="warning">
												<CloudWarning size={13} class="mr-1" /> Local only
											</Badge>
										{:else}
											<Badge variant="neutral">Local</Badge>
										{/if}
									</span>
								</TableCell>
								<TableCell class="px-4 py-3 text-[var(--text-tertiary)]">
									{formatTimeAgo(snap.createdAt)}
								</TableCell>
								<TableCell class="px-4 py-3 text-right">
									<div class="inline-flex items-center gap-1">
										<button
											type="button"
											onclick={() => handleVerify(snap)}
											disabled={isVerifying}
											class="flex h-7 w-7 cursor-pointer items-center justify-center rounded p-1.5 text-[var(--text-tertiary)] hover:text-[var(--text-primary)] disabled:cursor-default disabled:opacity-50"
											title="Verify archive integrity"
											aria-label="Verify archive integrity for {snap.filename}"
										>
											{#if isVerifying && verifyTarget?.id === snap.id}
												<CircleNotch size={14} class="animate-spin" />
											{:else}
												<FileMagnifyingGlass size={14} />
											{/if}
										</button>
										<button
											type="button"
											onclick={() => handleDownload(snap)}
											class="flex h-7 w-7 cursor-pointer items-center justify-center rounded p-1.5 text-[var(--text-tertiary)] hover:text-[var(--text-primary)]"
											title="Download archive"
											aria-label="Download archive {snap.filename}"
										>
											<DownloadSimple size={14} />
										</button>
										<button
											type="button"
											onclick={() => (snapToDelete = snap.id)}
											class="flex h-7 w-7 cursor-pointer items-center justify-center rounded p-1.5 text-[var(--status-red)] hover:text-[var(--status-red)]"
											title="Delete archive"
											aria-label="Delete archive {snap.filename}"
										>
											<Trash size={14} />
										</button>
									</div>
								</TableCell>
							</TableRow>
						{/each}
					</TableBody>
				</Table>
			</div>
		{/if}
	</LayerCard>

	<!-- Remote destination pool (shared with projects; managed at the settings level) -->
	<BackupDestinationsCard />
</div>

<!-- Confirm Dialog for Snapshot Deletion -->
<ConfirmDialog
	open={!!snapToDelete}
	title="Delete backup archive"
	description="Are you sure you want to permanently delete this instance disaster recovery archive?"
	confirmText="Delete archive"
	variant="danger"
	isConfirming={isDeleting}
	onconfirm={confirmDelete}
	oncancel={() => (snapToDelete = null)}
/>

<!-- Archive Integrity Verification Report -->
<Modal
	open={verifyTarget !== null || verifyResult !== null}
	onclose={closeVerifyModal}
	title="Archive integrity report"
	subtitle={verifyTarget?.filename ?? ''}
	icon={FileMagnifyingGlass}
	size="md"
>
	{#if verifyResult}
		<div class="flex flex-col gap-4">
			<!-- Verdict banner -->
			<div
				class="flex items-center gap-2 rounded-[var(--radius-sm)] border p-3 text-xs font-medium {verifyResult.valid
					? 'border-[var(--status-green)] bg-[var(--status-green-muted)] text-[var(--status-green)]'
					: 'border-[var(--status-red)] bg-[var(--status-red-muted)] text-[var(--status-red)]'}"
			>
				{#if verifyResult.valid}
					<CheckCircle size={16} class="shrink-0 text-[var(--status-green)]" />
					<span>Archive passes all integrity checks and is safe to keep as a recovery copy.</span>
				{:else}
					<WarningCircle size={16} class="shrink-0 text-[var(--status-red)]" />
					<span>Archive failed verification — re-run the backup before relying on it.</span>
				{/if}
			</div>

			<!-- Detail board -->
			<div
				class="grid grid-cols-1 gap-2 rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-3 text-xs sm:grid-cols-2"
			>
				<div class="flex flex-col gap-0.5">
					<span class="text-[var(--text-tertiary)]">Checked at</span>
					<span class="font-mono text-[var(--text-primary)]">
						{new Date(verifyResult.checkedAt).toLocaleString()}
					</span>
				</div>
				<div class="flex flex-col gap-0.5">
					<span class="text-[var(--text-tertiary)]">Archive structure</span>
					<Badge variant={verifyResult.archiveReadable ? 'success' : 'error'}>
						{verifyResult.archiveReadable ? 'Valid gzip/tar stream' : 'Corrupt or unreadable'}
					</Badge>
				</div>
				<div class="flex flex-col gap-0.5">
					<span class="text-[var(--text-tertiary)]">Packaged database</span>
					{#if verifyResult.databaseFound}
						<Badge variant={verifyResult.databaseIntegrity === 'ok' ? 'success' : 'error'}>
							SQLite {verifyResult.databaseIntegrity === 'ok' ? 'integrity: ok' : 'failed'}
						</Badge>
					{:else}
						<Badge variant="error">Not found in archive</Badge>
					{/if}
				</div>
				<div class="flex flex-col gap-0.5">
					<span class="text-[var(--text-tertiary)]">Checksum vs mirror</span>
					<Badge
						variant={verifyResult.checksumMatch === 'match'
							? 'success'
							: verifyResult.checksumMatch === 'mismatch'
								? 'error'
								: 'neutral'}
					>
						{verifyResult.checksumMatch === 'match'
							? 'Match'
							: verifyResult.checksumMatch === 'mismatch'
								? 'Mismatch'
								: 'No reference stored'}
					</Badge>
				</div>
				<div class="flex flex-col gap-0.5">
					<span class="text-[var(--text-tertiary)]">Manifest</span>
					{#if verifyResult.manifestFound}
						<span class="text-[var(--text-primary)]">
							Version {verifyResult.manifestVersion ?? 1}
							{#if verifyResult.manifestCreatedAt}
								· {new Date(verifyResult.manifestCreatedAt).toLocaleDateString()}
							{/if}
						</span>
					{:else}
						<Badge variant="warning">Missing</Badge>
					{/if}
				</div>
				<div class="flex flex-col gap-0.5">
					<span class="text-[var(--text-tertiary)]">Encryption key</span>
					{#if verifyResult.keyBundleFound}
						<Badge variant="success">
							{#if verifyResult.keyEncryptionMode === 'recovery_key'}
								Bundled (Recovery Key)
							{:else if verifyResult.keyEncryptionMode === 'passphrase'}
								Bundled (Passphrase)
							{:else}
								Bundled in archive
							{/if}
						</Badge>
					{:else if verifyResult.manifestKeyFromEnv}
						<Badge variant="neutral">Env key (GOPOD_ENCRYPTION_KEY)</Badge>
					{:else}
						<Badge variant="error">Missing</Badge>
					{/if}
				</div>
				<div class="flex flex-col gap-0.5 sm:col-span-2">
					<span class="text-[var(--text-tertiary)]">Archive contents</span>
					<span class="text-[var(--text-primary)]">
						{verifyResult.entries?.length ?? 0} entries
						{#if verifyResult.entries?.length}
							<span class="text-[var(--text-tertiary)]">
								— {verifyResult.entries.slice(0, 12).join(', ')}{verifyResult.entries.length > 12
									? `, +${verifyResult.entries.length - 12} more`
									: ''}
							</span>
						{/if}
					</span>
				</div>
			</div>

			{#if verifyResult.errors?.length}
				<div
					class="flex flex-col gap-1 rounded-[var(--radius-sm)] border border-[var(--status-red)] bg-[var(--status-red-muted)] p-3 text-xs text-[var(--status-red)]"
				>
					<span class="font-semibold">Problems</span>
					{#each verifyResult.errors as problem (problem)}
						<span>{problem}</span>
					{/each}
				</div>
			{/if}

			{#if verifyResult.warnings?.length}
				<div
					class="flex flex-col gap-1 rounded-[var(--radius-sm)] border border-[var(--status-amber)] bg-[var(--status-amber-muted)] p-3 text-xs text-[var(--status-amber)]"
				>
					<span class="font-semibold">Notes</span>
					{#each verifyResult.warnings as note (note)}
						<span>{note}</span>
					{/each}
				</div>
			{/if}

			{#if verifyResult.keyEncryptionMode === 'recovery_key' || verifyResult.keyEncryptionMode === 'passphrase'}
				<div
					class="flex flex-col gap-2 rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-3"
				>
					<span class="text-xs font-semibold text-[var(--text-primary)]">Test decryption</span>
					<div class="flex flex-col gap-2 sm:flex-row">
						<InputGroup class="flex-1">
							<InputGroupInput
								type="password"
								bind:value={testDecryptSecret}
								placeholder={verifyResult.keyEncryptionMode === 'recovery_key'
									? 'Paste GOPOD-RK-SECRET-V1:... key'
									: 'Enter GOPOD_BACKUP_PASSPHRASE'}
								aria-label="Recovery key or passphrase"
								class="font-mono text-xs"
								disabled={isTestingDecrypt}
							/>
						</InputGroup>
						<Button
							variant="secondary"
							size="sm"
							disabled={!testDecryptSecret.trim() || isTestingDecrypt}
							onclick={handleTestDecrypt}
						>
							{#if isTestingDecrypt}
								<CircleNotch size={13} class="animate-spin" /> Checking...
							{:else}
								Test key
							{/if}
						</Button>
					</div>
					{#if testDecryptResult}
						{#if testDecryptResult.valid}
							<div
								class="flex items-center gap-1.5 text-[11px] font-medium text-[var(--status-green)]"
							>
								<CheckCircle size={13} class="shrink-0" />
								<span>
									Decryption verified
									{#if testDecryptResult.matchesManifest}
										· fingerprint matched
									{:else if testDecryptResult.fingerprint}
										· fp: {testDecryptResult.fingerprint}
									{/if}
								</span>
							</div>
						{:else}
							<div class="text-[11px] font-medium text-[var(--status-red)]">
								{testDecryptResult.error || 'Decryption failed.'}
							</div>
						{/if}
					{/if}
				</div>
			{/if}

			<p class="m-0 text-[11px] text-[var(--text-tertiary)]">
				Verification is a read-only inspection. Restoring this archive happens offline on the host:
				stop GoPod, extract the tar.gz over the data directory, then start the service again.
			</p>
		</div>
	{:else}
		<div class="flex items-center justify-center gap-2 p-8 text-xs text-[var(--text-tertiary)]">
			<CircleNotch size={14} class="animate-spin" /> Inspecting archive...
		</div>
	{/if}
	{#snippet footer()}
		<Button variant="secondary" size="sm" onclick={closeVerifyModal}>Close</Button>
	{/snippet}
</Modal>

<!-- Disable Recovery Key Confirm Dialog -->
<ConfirmDialog
	open={showDisableRecoveryConfirm}
	title="Disable backup recovery key"
	description="Future backups will no longer encrypt master.key with the X25519 public key. Existing encrypted archives still require your saved private recovery key to decrypt."
	confirmText="Disable recovery key"
	variant="danger"
	isConfirming={isDisablingRecoveryKey}
	onconfirm={confirmDisableRecoveryKey}
	oncancel={() => (showDisableRecoveryConfirm = false)}
/>

<!-- One-Time Recovery Key Reveal Modal -->
<Modal
	open={generatedRecoveryKey !== null}
	onclose={() => (generatedRecoveryKey = null)}
	title="Save your backup recovery key"
	subtitle={generatedRecoveryKey ? `Fingerprint: ${generatedRecoveryKey.fingerprint}` : ''}
	icon={Key}
	size="md"
>
	{#if generatedRecoveryKey}
		<div class="flex flex-col gap-4">
			<Banner variant="alert" size="sm">
				<div class="text-xs leading-relaxed">
					Save this recovery key now. GoPod only stores the public key — this private key will never
					be shown again.
				</div>
			</Banner>

			<div
				class="flex items-start justify-between gap-2 rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-3 font-mono text-xs break-all text-[var(--text-primary)]"
			>
				<span>{generatedRecoveryKey.privateKey}</span>
				<CopyButton text={generatedRecoveryKey.privateKey} />
			</div>

			<div class="flex justify-end">
				<Button
					variant="secondary"
					size="sm"
					onclick={() => generatedRecoveryKey && downloadRecoveryKeyFile(generatedRecoveryKey)}
				>
					<DownloadSimple size={13} /> Download .txt
				</Button>
			</div>
		</div>
	{/if}
	{#snippet footer()}
		<Button variant="primary" size="sm" onclick={() => (generatedRecoveryKey = null)}>
			I have saved my recovery key
		</Button>
	{/snippet}
</Modal>
