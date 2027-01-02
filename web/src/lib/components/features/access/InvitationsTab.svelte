<script lang="ts">
	import { onMount } from 'svelte';
	import { authApi } from '$lib/api/auth/api';
	import type { Invitation } from '$lib/api/auth/types';
	import {
		Badge,
		Button,
		ConfirmDialog,
		LayerCard,
		Table,
		TableBody,
		TableCell,
		TableHead,
		TableHeader,
		TableRow
	} from '$lib/components/ui';
	import { useKumoToastManager } from 'kumo-svelte';
	import { errorToastOptions } from '$lib/utils/toast';
	import { EnvelopeSimple, Plus, Trash } from 'phosphor-svelte';

	interface Props {
		onInviteClick?: () => void;
	}

	let { onInviteClick }: Props = $props();
	const toast = useKumoToastManager();

	let invitations = $state<Invitation[]>([]);
	let loading = $state(true);
	let revoking = $state<Invitation | null>(null);

	async function load() {
		loading = true;
		try {
			invitations = await authApi.listInvitations();
		} catch (err: unknown) {
			toast.add(
				errorToastOptions(
					'Failed to load invitations',
					err instanceof Error ? err.message : undefined
				)
			);
		} finally {
			loading = false;
		}
	}

	onMount(() => {
		void load();
	});

	export function refresh() {
		void load();
	}

	async function confirmRevoke() {
		if (!revoking) return;
		const target = revoking;
		revoking = null;
		try {
			await authApi.revokeInvitation(target.id);
			invitations = invitations.filter((i) => i.id !== target.id);
			toast.add({
				title: 'Invitation revoked',
				description: `Invalidated invite link for ${target.email}.`,
				variant: 'default'
			});
		} catch (err: unknown) {
			toast.add(
				errorToastOptions(
					'Failed to revoke invitation',
					err instanceof Error ? err.message : undefined
				)
			);
		}
	}

	function statusVariant(status: Invitation['status']): 'success' | 'warning' | 'neutral' {
		if (status === 'accepted') return 'success';
		if (status === 'pending') return 'warning';
		return 'neutral';
	}

	function formatDate(iso: string): string {
		if (!iso) return '—';
		const d = new Date(iso);
		if (Number.isNaN(d.getTime())) return iso;
		return d.toLocaleString(undefined, {
			year: 'numeric',
			month: 'short',
			day: 'numeric',
			hour: '2-digit',
			minute: '2-digit'
		});
	}
</script>

<div class="flex flex-col gap-4">
	<div class="flex flex-wrap items-center justify-between gap-3">
		<p class="m-0 text-xs text-[var(--text-tertiary)]">
			Single-use links let invited teammates set their own display name and password.
		</p>
		{#if onInviteClick}
			<Button variant="primary" size="sm" onclick={onInviteClick}>
				<Plus size={14} />
				<span>Invite user</span>
			</Button>
		{/if}
	</div>

	<LayerCard class="overflow-hidden p-0">
		<div class="w-full overflow-x-auto md:overflow-x-visible">
			<Table class="w-full text-left text-xs">
				<TableHeader
					class="sticky top-0 z-20 border-b border-[var(--border)] bg-[var(--bg-table-header)]"
				>
					<TableRow>
						<TableHead class="px-3.5 py-2.5 text-[13px] font-semibold text-[var(--text-secondary)]">
							Email
						</TableHead>
						<TableHead class="px-3 py-2.5 text-[13px] font-semibold text-[var(--text-secondary)]">
							Role
						</TableHead>
						<TableHead class="px-3 py-2.5 text-[13px] font-semibold text-[var(--text-secondary)]">
							Status
						</TableHead>
						<TableHead class="px-3 py-2.5 text-[13px] font-semibold text-[var(--text-secondary)]">
							Invited by
						</TableHead>
						<TableHead class="px-3 py-2.5 text-[13px] font-semibold text-[var(--text-secondary)]">
							Expires
						</TableHead>
						<TableHead
							class="px-3.5 py-2.5 text-right text-[13px] font-semibold text-[var(--text-secondary)]"
						>
							Actions
						</TableHead>
					</TableRow>
				</TableHeader>
				<TableBody class="divide-y divide-[var(--border-subtle)]">
					{#if loading}
						<TableRow>
							<TableCell colspan={6} class="px-4 py-8 text-center text-[var(--text-tertiary)]">
								Loading invitations…
							</TableCell>
						</TableRow>
					{:else if invitations.length === 0}
						<TableRow>
							<TableCell colspan={6} class="px-4 py-10 text-center">
								<div class="flex flex-col items-center gap-2 text-[var(--text-tertiary)]">
									<EnvelopeSimple size={22} />
									<span class="text-xs font-medium text-[var(--text-secondary)]">
										No invitations yet
									</span>
									<span class="text-xs">Create an invite link to onboard a new user safely.</span>
								</div>
							</TableCell>
						</TableRow>
					{:else}
						{#each invitations as inv (inv.id)}
							<TableRow class="bg-[var(--bg-table-row)] hover:bg-[var(--bg-hover)]">
								<TableCell class="px-3.5 py-2.5 text-[13px] font-medium text-[var(--text-primary)]">
									{inv.email}
								</TableCell>
								<TableCell class="px-3 py-2.5">
									<Badge variant={inv.role === 'admin' ? 'info' : 'neutral'}>{inv.role}</Badge>
								</TableCell>
								<TableCell class="px-3 py-2.5">
									<Badge variant={statusVariant(inv.status)}>{inv.status}</Badge>
								</TableCell>
								<TableCell class="px-3 py-2.5 text-xs text-[var(--text-secondary)]">
									{inv.invitedBy || '—'}
								</TableCell>
								<TableCell class="px-3 py-2.5 text-xs text-[var(--text-tertiary)] tabular-nums">
									{formatDate(inv.expiresAt)}
								</TableCell>
								<TableCell class="px-3.5 py-2.5 text-right">
									<button
										type="button"
										onclick={() => (revoking = inv)}
										class="inline-flex min-h-[28px] min-w-[28px] cursor-pointer items-center justify-center rounded-[var(--radius-sm)] border-0 bg-transparent p-1.5 text-[var(--text-tertiary)] hover:bg-[var(--bg-hover)] hover:text-[var(--status-red)]"
										title="Revoke invitation"
										aria-label="Revoke invitation for {inv.email}"
									>
										<Trash size={14} />
									</button>
								</TableCell>
							</TableRow>
						{/each}
					{/if}
				</TableBody>
			</Table>
		</div>
	</LayerCard>
</div>

<ConfirmDialog
	open={revoking !== null}
	title="Revoke invitation?"
	description={revoking
		? `The invite link for "${revoking.email}" will stop working immediately.`
		: ''}
	confirmText="Revoke link"
	variant="danger"
	oncancel={() => (revoking = null)}
	onconfirm={confirmRevoke}
/>
