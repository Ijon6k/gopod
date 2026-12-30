<script lang="ts">
	import type { VolumeSnapshot } from '$lib/types';
	import { dataStore } from '$lib/data';
	import { useKumoToastManager } from 'kumo-svelte';
	import { errorToastOptions } from '$lib/utils/toast';
	import { Button, Field, Input, Modal, PasswordInput } from '$lib/components/ui';
	import { Warning, CircleNotch, Database, CloudCheck } from 'phosphor-svelte';

	interface Props {
		snapshot: VolumeSnapshot | null;
		onclose: () => void;
		onrestored?: (msg: string) => void;
	}

	let { snapshot, onclose, onrestored }: Props = $props();

	const toast = useKumoToastManager();

	let isRestoring = $state(false);
	let dbDatabase = $state('');
	let dbUsername = $state('');
	let dbPassword = $state('');
	let confirmText = $state('');

	let isDbSnapshot = $derived(Boolean(snapshot?.volumeName?.startsWith('db:')));
	let isRemoteOnlyHint = $derived(snapshot?.remoteStatus === 'synced');
	let canConfirm = $derived(!isDbSnapshot || confirmText.trim().toUpperCase() === 'RESTORE');

	$effect(() => {
		// Reset form whenever modal opens for a different snapshot
		void snapshot?.id;
		dbDatabase = '';
		dbUsername = '';
		dbPassword = '';
		confirmText = '';
	});

	async function handleConfirmRestore() {
		if (!snapshot || isRestoring || !canConfirm) return;
		isRestoring = true;
		try {
			const opts = isDbSnapshot
				? {
						...(snapshot.serviceId ? { serviceId: snapshot.serviceId } : {}),
						...(dbDatabase.trim() ? { database: dbDatabase.trim() } : {}),
						...(dbUsername.trim() ? { username: dbUsername.trim() } : {}),
						...(dbPassword ? { password: dbPassword } : {})
					}
				: undefined;
			await dataStore.restoreVolumeSnapshot(snapshot.id, opts);
			const msg = isDbSnapshot
				? `Database restored from "${snapshot.filename}" (${snapshot.volumeName}).`
				: `Snapshot restored successfully for "${snapshot.volumeName}".`;
			toast.add({
				title: 'Restore completed',
				description: msg,
				variant: 'default'
			});
			onrestored?.(msg);
			onclose();
		} catch (err: any) {
			toast.add(errorToastOptions('Restore failed', err?.message));
		} finally {
			isRestoring = false;
		}
	}
</script>

{#if snapshot}
	<Modal
		open={true}
		onclose={onclose}
		size="md"
		icon={isDbSnapshot ? Database : Warning}
		title={isDbSnapshot ? 'Restore Database Backup' : 'Restore Volume Snapshot'}
		subtitle={`Restoring "${snapshot.filename}" will overwrite existing data in "${snapshot.volumeName}".`}
	>
		<div
			class="rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-panel)] p-3 text-[11px] leading-relaxed text-[var(--text-secondary)]"
		>
			{#if isDbSnapshot}
				The dump will stream directly into the running database container using configured service
				environment credentials (or the overrides below).
			{:else}
				Target containers mounting this volume will be briefly quiesced to ensure file integrity
				during import.
			{/if}
			{#if isRemoteOnlyHint}
				<div
					class="mt-2 flex items-center gap-1.5 font-mono text-[10.5px] text-[var(--status-green)]"
				>
					<CloudCheck size={13} />
					<span>
						Mirrored in S3 — if missing locally, GOPOD fetches &amp; verifies SHA-256 automatically.
					</span>
				</div>
			{/if}
		</div>

		{#if isDbSnapshot}
			<div class="flex flex-col gap-2.5">
				<div class="grid grid-cols-2 gap-2.5">
					<Field label="Target database (optional)">
						<Input
							bind:value={dbDatabase}
							placeholder="From service env"
							class="font-mono text-xs"
						/>
					</Field>
					<Field label="Username (optional)">
						<Input
							bind:value={dbUsername}
							placeholder="From service env"
							class="font-mono text-xs"
						/>
					</Field>
				</div>
				<Field label="Password override (optional)">
					<PasswordInput
						bind:value={dbPassword}
						size="sm"
						placeholder="Leave blank to use service env"
						class="font-mono text-xs"
					/>
				</Field>
				<Field label="Type RESTORE to confirm destructive overwrite">
					<Input bind:value={confirmText} placeholder="RESTORE" class="font-mono text-xs" />
				</Field>
			</div>
		{/if}

		{#snippet footer()}
			<Button variant="secondary" size="sm" onclick={onclose} disabled={isRestoring}>
				Cancel
			</Button>
			<Button
				variant="primary"
				size="sm"
				disabled={isRestoring || !canConfirm}
				onclick={handleConfirmRestore}
			>
				{#if isRestoring}
					<CircleNotch size={13} class="animate-spin" /> Restoring...
				{:else}
					Confirm &amp; Restore
				{/if}
			</Button>
		{/snippet}
	</Modal>
{/if}
