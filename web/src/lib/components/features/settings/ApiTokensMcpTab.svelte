<script lang="ts">
	import { onMount } from 'svelte';
	import { Key, PencilSimple, Plus, Trash } from 'phosphor-svelte';
	import {
		Badge,
		Banner,
		Button,
		ConfirmDialog,
		Empty,
		SectionCard,
		Select,
		Table,
		TableBody,
		TableCell,
		TableHead,
		TableHeader,
		TableRow,
		useKumoToastManager
	} from '$lib/components/ui';
	import { tokensApi, type APIToken, type TokenPreset } from '$lib/api/tokens';
	import { PRESET_META, presetAllowedFor, ROLE_PRESET_ORDER } from '$lib/api/auth/presets';
	import { authStore } from '$lib/stores/auth.svelte';
	import { projectsApi } from '$lib/api/projects/api';
	import CreateApiTokenModal from './CreateApiTokenModal.svelte';
	import EditApiTokenModal from './EditApiTokenModal.svelte';
	import McpConnectionCard from './McpConnectionCard.svelte';

	const toast = useKumoToastManager();

	let loading = $state(true);
	let tokens = $state<APIToken[]>([]);
	let projects = $state<{ id: string; name: string }[]>([]);
	let errorMsg = $state('');

	let createOpen = $state(false);
	let editingToken = $state<APIToken | null>(null);
	let targetToken = $state<APIToken | null>(null);
	let targetHardDelete = $state(false);
	let revoking = $state(false);
	let updatingId = $state<string | null>(null);

	const origin = $derived(
		typeof window !== 'undefined' ? window.location.origin : 'https://your-gopod-host'
	);
	const allowedPresets = $derived(
		ROLE_PRESET_ORDER.filter((p) => presetAllowedFor(p, authStore.effectivePermissions))
	);

	function formatRelative(iso?: string): string {
		if (!iso) return 'Never';
		const d = new Date(iso);
		if (Number.isNaN(d.getTime())) return '—';
		const diffSec = Math.floor((Date.now() - d.getTime()) / 1000);
		if (diffSec < 60) return 'Just now';
		if (diffSec < 3600) return `${Math.floor(diffSec / 60)}m ago`;
		if (diffSec < 86400) return `${Math.floor(diffSec / 3600)}h ago`;
		return `${Math.floor(diffSec / 86400)}d ago`;
	}

	function formatDate(iso?: string): string {
		if (!iso) return 'Never';
		const d = new Date(iso);
		if (Number.isNaN(d.getTime())) return '—';
		return d.toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric' });
	}

	function presetBadgeVariant(preset: TokenPreset): 'secondary' | 'warning' | 'error' {
		if (preset === 'sysadmin') return 'error';
		if (preset === 'operator') return 'warning';
		return 'secondary';
	}

	async function loadData() {
		loading = true;
		errorMsg = '';
		try {
			const [tokList, projList] = await Promise.all([
				tokensApi.list(),
				projectsApi.list().catch(() => []),
				authStore.checkStatus().catch(() => null)
			]);
			tokens = tokList;
			projects = projList.map((p) => ({ id: p.id, name: p.name }));
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'Failed to load API tokens';
		} finally {
			loading = false;
		}
	}

	async function handleLivePresetChange(tok: APIToken, nextPreset: TokenPreset) {
		if (tok.preset === nextPreset || tok.isRevoked) return;
		updatingId = tok.id;
		try {
			const updated = await tokensApi.update(tok.id, { preset: nextPreset });
			tokens = tokens.map((item) => (item.id === tok.id ? updated : item));
			toast.add({
				title: 'Token mode updated',
				description: `${tok.name} switched to ${nextPreset}. Takes effect on the next request.`,
				variant: 'success'
			});
		} catch (e) {
			toast.add({
				title: 'Failed to update token mode',
				description: e instanceof Error ? e.message : 'Unknown error',
				variant: 'error'
			});
		} finally {
			updatingId = null;
		}
	}

	async function confirmRevoke() {
		if (!targetToken) return;
		revoking = true;
		const id = targetToken.id;
		const name = targetToken.name;
		const hard = targetHardDelete;
		try {
			await tokensApi.revoke(id, hard);
			if (hard) {
				tokens = tokens.filter((t) => t.id !== id);
				toast.add({
					title: 'Token deleted',
					description: `${name} was permanently removed.`,
					variant: 'success'
				});
			} else {
				tokens = tokens.map((t) =>
					t.id === id ? { ...t, isRevoked: true, revokedAt: new Date().toISOString() } : t
				);
				toast.add({
					title: 'Token revoked',
					description: `${name} can no longer authenticate.`,
					variant: 'success'
				});
			}
			targetToken = null;
		} catch (e) {
			toast.add({
				title: hard ? 'Failed to delete token' : 'Failed to revoke token',
				description: e instanceof Error ? e.message : 'Unknown error',
				variant: 'error'
			});
		} finally {
			revoking = false;
		}
	}

	onMount(() => {
		void loadData();
	});
</script>

<div class="flex flex-col gap-6">
	<SectionCard
		title="API Tokens"
		description="Scoped bearer tokens for CLI automation and MCP clients. Switch modes live without rotating the token."
	>
		{#snippet headerActions()}
			<Button variant="primary" size="sm" onclick={() => (createOpen = true)}>
				<Plus size={14} weight="bold" />
				<span>Create Token</span>
			</Button>
		{/snippet}

		{#if errorMsg}
			<Banner variant="error" size="sm" class="mb-4">{errorMsg}</Banner>
		{/if}

		{#if loading}
			<div class="py-8 text-center text-[13px] text-[var(--text-tertiary)]">
				Loading API tokens...
			</div>
		{:else if tokens.length === 0}
			<Empty
				title="No API tokens yet"
				description="Create a scoped token to connect the gopod CLI or an AI client over MCP."
			>
				{#snippet contents()}
					<Button variant="secondary" size="sm" onclick={() => (createOpen = true)}>
						<Key size={14} />
						<span>Create your first token</span>
					</Button>
				{/snippet}
			</Empty>
		{:else}
			<div class="overflow-x-auto md:overflow-x-visible">
				<Table class="w-full">
					<TableHeader>
						<TableRow class="border-b border-[var(--border)] bg-[var(--bg-table-header)]">
							<TableHead
								class="sticky top-0 z-20 bg-[var(--bg-table-header)] text-[12px] font-medium"
							>
								Token
							</TableHead>
							<TableHead
								class="sticky top-0 z-20 bg-[var(--bg-table-header)] text-[12px] font-medium"
							>
								Mode
							</TableHead>
							<TableHead
								class="sticky top-0 z-20 bg-[var(--bg-table-header)] text-[12px] font-medium"
							>
								Scope
							</TableHead>
							<TableHead
								class="sticky top-0 z-20 bg-[var(--bg-table-header)] text-[12px] font-medium"
							>
								Client / App
							</TableHead>
							<TableHead
								class="sticky top-0 z-20 bg-[var(--bg-table-header)] text-[12px] font-medium"
							>
								Last IP
							</TableHead>
							<TableHead
								class="sticky top-0 z-20 bg-[var(--bg-table-header)] text-[12px] font-medium"
							>
								Last Active
							</TableHead>
							<TableHead
								class="sticky top-0 z-20 bg-[var(--bg-table-header)] text-[12px] font-medium"
							>
								Calls & Last Tool
							</TableHead>
							<TableHead
								class="sticky top-0 z-20 bg-[var(--bg-table-header)] text-right text-[12px] font-medium"
							>
								Actions
							</TableHead>
						</TableRow>
					</TableHeader>
					<TableBody>
						{#each tokens as tok, i (tok.id)}
							<TableRow
								class="{i % 2 === 0
									? 'bg-[var(--bg-table-row)]'
									: 'bg-[var(--bg-table-row-alt)]'} border-b border-[var(--border-subtle)] text-[13px]"
							>
								<TableCell class="py-3">
									<div class="flex flex-col gap-0.5">
										<div class="flex items-center gap-2">
											<span class="font-medium text-[var(--text-primary)]">{tok.name}</span>
											{#if tok.isRevoked}
												<Badge variant="error">Revoked</Badge>
											{:else if tok.isExpired}
												<Badge variant="secondary">Expired</Badge>
											{:else}
												<Badge variant="success">Active</Badge>
											{/if}
										</div>
										<div class="flex items-center gap-2 text-xs text-[var(--text-tertiary)]">
											<code class="font-mono">{tok.prefix}…</code>
											<span>Expires {formatDate(tok.expiresAt)}</span>
										</div>
									</div>
								</TableCell>
								<TableCell class="py-3">
									{#if tok.isRevoked || tok.isExpired}
										<Badge variant={presetBadgeVariant(tok.preset)}>{tok.preset}</Badge>
									{:else}
										<div class="w-32">
											<Select
												required={true}
												size="sm"
												value={tok.preset}
												disabled={updatingId === tok.id}
												onValueChange={(v: unknown) => {
													if (v === 'observer' || v === 'operator' || v === 'sysadmin') {
														void handleLivePresetChange(tok, v);
													}
												}}
												options={[
													...allowedPresets.map((p) => ({ label: PRESET_META[p].label, value: p })),
													...(!allowedPresets.includes(
														tok.preset as (typeof ROLE_PRESET_ORDER)[number]
													)
														? [
																{
																	label:
																		tok.preset === 'custom'
																			? 'Custom'
																			: PRESET_META[
																					tok.preset as (typeof ROLE_PRESET_ORDER)[number]
																				]?.label || tok.preset,
																	value: tok.preset
																}
															]
														: [])
												]}
											/>
										</div>
									{/if}
								</TableCell>
								<TableCell class="py-3 text-[var(--text-secondary)]">
									{#if tok.projectScope}
										<code class="rounded bg-[var(--bg-panel)] px-1.5 py-0.5 text-xs">
											{tok.projectScope}
										</code>
									{:else}
										<span class="text-xs text-[var(--text-tertiary)]">All projects</span>
									{/if}
								</TableCell>
								<TableCell class="py-3 text-[var(--text-secondary)]">
									<span class="text-xs">{tok.lastClient || '—'}</span>
								</TableCell>
								<TableCell class="py-3 font-mono text-xs text-[var(--text-secondary)]">
									{tok.lastIp || '—'}
								</TableCell>
								<TableCell class="py-3 text-xs text-[var(--text-secondary)]">
									{formatRelative(tok.lastUsedAt)}
								</TableCell>
								<TableCell class="py-3">
									<div class="flex flex-col gap-0.5">
										<span class="text-xs font-medium text-[var(--text-primary)]">
											{tok.callCount} calls
										</span>
										<span class="font-mono text-[11px] text-[var(--text-tertiary)]">
											{tok.lastTool || '—'}
										</span>
									</div>
								</TableCell>
								<TableCell class="py-3 text-right">
									<div class="flex items-center justify-end gap-1.5">
										{#if tok.isRevoked}
											<Button
												variant="ghost"
												size="sm"
												class="min-h-[28px] min-w-[28px] p-1.5 text-[var(--status-red)]"
												title="Delete token permanently"
												onclick={() => {
													targetToken = tok;
													targetHardDelete = true;
												}}
											>
												<Trash size={14} />
											</Button>
										{:else}
											{#if !tok.isExpired}
												<Button
													variant="ghost"
													size="sm"
													class="min-h-[28px] min-w-[28px] p-1.5 text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
													title="Edit token"
													aria-label={`Edit ${tok.name}`}
													onclick={() => (editingToken = tok)}
												>
													<PencilSimple size={14} />
												</Button>
											{/if}
											<Button
												variant="secondary"
												size="sm"
												class="min-h-[28px] px-2.5 text-[12px] text-[var(--status-red)]"
												onclick={() => {
													targetToken = tok;
													targetHardDelete = false;
												}}
											>
												Revoke
											</Button>
										{/if}
									</div>
								</TableCell>
							</TableRow>
						{/each}
					</TableBody>
				</Table>
			</div>
		{/if}
	</SectionCard>

	<McpConnectionCard {origin} />
</div>

<CreateApiTokenModal
	open={createOpen}
	{projects}
	{origin}
	onclose={() => (createOpen = false)}
	oncreated={(created) => {
		tokens = [created, ...tokens];
	}}
/>

<EditApiTokenModal
	token={editingToken}
	{projects}
	onclose={() => (editingToken = null)}
	onupdated={(updated) => {
		tokens = tokens.map((item) => (item.id === updated.id ? updated : item));
	}}
/>

<ConfirmDialog
	open={targetToken !== null}
	title={targetHardDelete ? 'Delete API Token?' : 'Revoke API Token?'}
	description={targetHardDelete
		? `Permanently delete "${targetToken?.name}" from the token list.`
		: `Revoking "${targetToken?.name}" immediately blocks all CLI and MCP requests using it.`}
	confirmText={targetHardDelete ? 'Delete Token' : 'Revoke Token'}
	variant="danger"
	isConfirming={revoking}
	onconfirm={confirmRevoke}
	oncancel={() => (targetToken = null)}
/>
