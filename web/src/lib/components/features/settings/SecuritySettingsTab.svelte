<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import { authStore } from '$lib/stores/auth.svelte';
	import type { KeyStatusResponse } from '$lib/api/system/types';
	import type { SessionSummary } from '$lib/api/auth/types';
	import ActiveSessionsTab from '$lib/components/features/access/ActiveSessionsTab.svelte';
	import { Badge, Button, CopyButton, LayerCard, PasswordInput } from '$lib/components/ui';
	import { useKumoToastManager } from 'kumo-svelte';
	import { errorToastOptions } from '$lib/utils/toast';
	import { ArrowRight, CircleNotch, Key, LockKey, ShieldCheck, Warning } from 'phosphor-svelte';

	const toast = useKumoToastManager();

	let keyStatus = $state<KeyStatusResponse | null>(null);
	let isLoadingKey = $state(true);
	let sessions = $state<SessionSummary[]>([]);

	// Change password form state
	let currentPassword = $state('');
	let newPassword = $state('');
	let confirmPassword = $state('');
	let isChangingPassword = $state(false);
	let passwordError = $state('');

	const currentSession = $derived(sessions.find((s) => s.isCurrent) ?? null);

	async function loadKeyStatus() {
		if (!authStore.isAdmin) {
			isLoadingKey = false;
			return;
		}
		try {
			keyStatus = await api.system.getKeyStatus();
		} catch (err) {
			console.error('Failed to load key status:', err);
		} finally {
			isLoadingKey = false;
		}
	}

	onMount(() => {
		void loadKeyStatus();
	});

	async function handleChangePassword() {
		passwordError = '';
		if (!currentPassword) {
			passwordError = 'Current password is required.';
			return;
		}
		if (newPassword.length < 8) {
			passwordError = 'New password must be at least 8 characters long.';
			return;
		}
		if (newPassword === currentPassword) {
			passwordError = 'New password cannot be the same as current password.';
			return;
		}
		if (newPassword !== confirmPassword) {
			passwordError = 'New password and confirmation do not match.';
			return;
		}

		isChangingPassword = true;
		try {
			await api.auth.changePassword({
				currentPassword,
				newPassword
			});
			toast.add({
				title: 'Password updated',
				description: 'Account credentials updated successfully.',
				variant: 'success'
			});
			currentPassword = '';
			newPassword = '';
			confirmPassword = '';
		} catch (err: unknown) {
			const msg = err instanceof Error ? err.message : 'Failed to update password';
			passwordError = msg;
			toast.add(errorToastOptions('Update failed', msg));
		} finally {
			isChangingPassword = false;
		}
	}
</script>

<div class="flex flex-col gap-5">
	<!-- Tier 1: Security Posture Strip -->
	<div class="grid grid-cols-2 gap-3 lg:grid-cols-4">
		{#if authStore.isAdmin}
			<LayerCard class="flex flex-col gap-1.5 p-4">
				<span class="text-[11px] font-medium text-[var(--text-tertiary)]">Encryption at rest</span>
				<span class="text-sm font-semibold text-[var(--text-primary)]">
					{keyStatus?.algorithm || 'AES-256-GCM'}
				</span>
				<span class="truncate text-[11px] text-[var(--text-tertiary)]">
					{#if isLoadingKey}
						Checking key status...
					{:else if keyStatus?.keyExists}
						Active · {keyStatus.keyFromEnv ? 'Environment' : 'Key file'}
					{:else}
						Key missing
					{/if}
				</span>
			</LayerCard>
		{:else}
			<LayerCard class="flex flex-col gap-1.5 p-4">
				<span class="text-[11px] font-medium text-[var(--text-tertiary)]">Account role</span>
				<span class="text-sm font-semibold text-[var(--text-primary)] capitalize">
					{authStore.user?.role || 'Member'}
				</span>
				<span class="truncate text-[11px] text-[var(--text-tertiary)]">Standard access</span>
			</LayerCard>
		{/if}

		<LayerCard class="flex flex-col gap-1.5 p-4">
			<span class="text-[11px] font-medium text-[var(--text-tertiary)]">Password policy</span>
			<span class="text-sm font-semibold text-[var(--text-primary)]">Minimum 8 chars</span>
			<span class="truncate text-[11px] text-[var(--text-tertiary)]">
				Revokes other sessions on change
			</span>
		</LayerCard>

		<LayerCard class="flex flex-col gap-1.5 p-4">
			<span class="text-[11px] font-medium text-[var(--text-tertiary)]">Two-factor auth</span>
			<div class="flex items-center gap-2">
				<Badge variant="neutral">Not enabled</Badge>
			</div>
			<span class="truncate text-[11px] text-[var(--text-tertiary)]">TOTP 2FA coming soon</span>
		</LayerCard>

		<LayerCard class="flex flex-col gap-1.5 p-4">
			<span class="text-[11px] font-medium text-[var(--text-tertiary)]">Active sessions</span>
			<span class="text-sm font-semibold text-[var(--text-primary)] tabular-nums">
				{sessions.length}
			</span>
			<span class="truncate text-[11px] text-[var(--text-tertiary)]">
				{currentSession ? currentSession.device : 'Manage below'}
			</span>
		</LayerCard>
	</div>

	<!-- Tier 2: Balanced 2-Column Primary Grid -->
	<div class="grid grid-cols-1 gap-5 {authStore.isAdmin ? 'lg:grid-cols-2' : ''}">
		<!-- Change Password Card -->
		<LayerCard class="flex flex-col justify-between gap-4 p-5">
			<div class="flex flex-col gap-4">
				<div class="flex items-center justify-between border-b border-[var(--border-subtle)] pb-3">
					<div class="flex items-center gap-2">
						<LockKey size={16} class="text-[var(--accent)]" />
						<h3 class="m-0 text-[13px] font-semibold text-[var(--text-primary)]">
							{authStore.isAdmin ? 'Administrator password' : 'Account password'}
						</h3>
					</div>
					<Badge variant="neutral">Authentication</Badge>
				</div>

				<p class="m-0 text-xs leading-relaxed text-[var(--text-secondary)]">
					Update your sign-in credentials. Changing your password immediately invalidates all other
					active sessions.
				</p>

				<div class="flex flex-col gap-3.5">
					<PasswordInput
						id="sec-current-password"
						label="Current password"
						autocomplete="current-password"
						bind:value={currentPassword}
						placeholder="Enter current password"
						class="font-mono text-xs"
						required
						disabled={isChangingPassword}
					/>

					<PasswordInput
						id="sec-new-password"
						label="New password"
						description="Must be at least 8 characters long"
						autocomplete="new-password"
						bind:value={newPassword}
						placeholder="Enter new password"
						class="font-mono text-xs"
						required
						disabled={isChangingPassword}
					/>

					<PasswordInput
						id="sec-confirm-password"
						label="Confirm new password"
						autocomplete="new-password"
						bind:value={confirmPassword}
						placeholder="Re-enter new password"
						class="font-mono text-xs"
						required
						disabled={isChangingPassword}
					/>

					{#if passwordError}
						<div
							class="rounded-[var(--radius-sm)] border border-[var(--status-red)]/30 bg-[var(--status-red-muted)] p-2.5 text-xs text-[var(--status-red)]"
						>
							{passwordError}
						</div>
					{/if}
				</div>
			</div>

			<Button
				variant="primary"
				size="base"
				class="w-full"
				disabled={isChangingPassword}
				onclick={handleChangePassword}
			>
				{#if isChangingPassword}
					<CircleNotch size={14} class="animate-spin" /> Updating credentials...
				{:else}
					<ShieldCheck size={14} /> Update password
				{/if}
			</Button>
		</LayerCard>

		<!-- Master Encryption Key Card (Admin Only) -->
		{#if authStore.isAdmin}
			<LayerCard class="flex flex-col justify-between gap-4 p-5">
				<div class="flex flex-col gap-4">
					<div
						class="flex items-center justify-between border-b border-[var(--border-subtle)] pb-3"
					>
						<div class="flex items-center gap-2">
							<Key size={16} class="text-[var(--accent)]" />
							<h3 class="m-0 text-[13px] font-semibold text-[var(--text-primary)]">
								Master encryption key
							</h3>
						</div>
						{#if keyStatus?.keyExists}
							<Badge variant="success">Active</Badge>
						{:else if isLoadingKey}
							<Badge variant="neutral">Checking...</Badge>
						{:else}
							<Badge variant="error">Key missing</Badge>
						{/if}
					</div>

					<p class="m-0 text-xs leading-relaxed text-[var(--text-secondary)]">
						GoPod encrypts sensitive data (passwords, registry tokens, and S3 credentials) at rest
						using a 256-bit symmetric cipher.
					</p>

					<div
						class="grid grid-cols-1 gap-3 rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-3 text-xs sm:grid-cols-3"
					>
						<div class="flex flex-col gap-1 sm:col-span-2">
							<span class="text-[11px] text-[var(--text-tertiary)]">Storage path</span>
							<span class="truncate font-mono text-xs text-[var(--text-primary)]">
								{keyStatus?.keyFilePath || 'data/keys/master.key'}
							</span>
						</div>
						<div class="flex flex-col gap-1">
							<span class="text-[11px] text-[var(--text-tertiary)]">Source</span>
							<span class="text-xs font-medium text-[var(--text-primary)]">
								{keyStatus?.keyFromEnv ? 'Environment' : 'Key file'}
							</span>
						</div>
					</div>

					{#if keyStatus?.fingerprint}
						<div class="flex flex-col gap-1.5">
							<span class="text-[11px] font-medium text-[var(--text-tertiary)]">
								SHA-256 fingerprint
							</span>
							<div
								class="flex items-center justify-between gap-2 rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2 font-mono text-xs text-[var(--text-secondary)]"
							>
								<span class="truncate">sha256:{keyStatus.fingerprint}</span>
								<CopyButton text={`sha256:${keyStatus.fingerprint}`} />
							</div>
						</div>
					{/if}
				</div>

				<div
					class="flex items-start gap-2.5 rounded-[var(--radius-sm)] border border-[var(--status-amber)]/30 bg-[var(--status-amber-muted)] p-3 text-xs"
				>
					<Warning size={16} class="mt-0.5 shrink-0 text-[var(--status-amber)]" />
					<div class="flex flex-col gap-1">
						<span class="font-semibold text-[var(--status-amber)]">Disaster recovery notice</span>
						<span class="text-[11px] leading-relaxed text-[var(--text-secondary)]">
							Keep an offline copy of
							<code class="font-mono text-[var(--text-primary)]">keys/master.key</code>. Losing it
							makes encrypted database secrets permanently unrecoverable.
						</span>
						<a
							href="/settings?tab=backups"
							class="inline-flex w-fit items-center gap-1 pt-0.5 text-[11px] font-medium text-[var(--accent)] hover:underline"
						>
							Configure backups <ArrowRight size={11} />
						</a>
					</div>
				</div>
			</LayerCard>
		{/if}
	</div>

	<!-- Tier 3: Full-Width Active Login Sessions Table -->
	<ActiveSessionsTab scope="self" onSessionsLoaded={(list) => (sessions = list)} />
</div>
