<script lang="ts">
	import { api } from '$lib/api';
	import type { TemplateItem } from '$lib/api/templates/api';
	import { Badge, Banner, Button, Modal } from '$lib/components/ui';
	import { ArrowCounterClockwise, Trash } from 'phosphor-svelte';

	interface Props {
		open: boolean;
		templates: TemplateItem[];
		isAdmin: boolean;
		canDelete: boolean;
		onClose: () => void;
		onChanged: () => Promise<void>;
	}

	let { open, templates, isAdmin, canDelete, onClose, onChanged }: Props = $props();

	let busy = $state(false);
	let error = $state<string | null>(null);
	let notice = $state<string | null>(null);
	let confirmAction = $state<
		{ type: 'clear_builtins' } | { type: 'delete_origin'; origin: string; count: number } | null
	>(null);

	let builtinCount = $derived(templates.filter((t) => t.source === 'builtin').length);
	let originStats = $derived.by(() => {
		const map = new Map<string, { origin: string; count: number; hasBuiltin: boolean }>();
		for (const t of templates) {
			const key = t.origin || (t.source === 'builtin' ? 'GOPOD Catalog' : 'Custom');
			const cur = map.get(key) ?? { origin: key, count: 0, hasBuiltin: false };
			cur.count += 1;
			if (t.source === 'builtin') cur.hasBuiltin = true;
			map.set(key, cur);
		}
		return Array.from(map.values()).sort((a, b) => a.origin.localeCompare(b.origin));
	});

	async function runRestore() {
		busy = true;
		error = null;
		notice = null;
		try {
			const res = await api.templates.restoreBuiltins();
			notice =
				res.restored > 0
					? `Restored ${res.restored} built-in template${res.restored === 1 ? '' : 's'}.`
					: 'All built-in templates are already present.';
			await onChanged();
		} catch (err: unknown) {
			error = (err as { message?: string })?.message || 'Failed to restore built-in catalog';
		} finally {
			busy = false;
		}
	}

	async function executeConfirmed() {
		if (!confirmAction) return;
		busy = true;
		error = null;
		notice = null;
		try {
			if (confirmAction.type === 'clear_builtins') {
				const res = await api.templates.clearBuiltins();
				notice = `Removed ${res.deleted} built-in template${res.deleted === 1 ? '' : 's'}. Custom collections were kept intact.`;
			} else {
				const res = await api.templates.deleteByOrigin(confirmAction.origin);
				notice = `Deleted ${res.deleted} template${res.deleted === 1 ? '' : 's'} from "${confirmAction.origin}".`;
			}
			confirmAction = null;
			await onChanged();
		} catch (err: unknown) {
			error = (err as { message?: string })?.message || 'Operation failed';
		} finally {
			busy = false;
		}
	}
</script>

{#if open}
	<Modal
		open={true}
		onclose={onClose}
		title="Manage Template Sources"
		subtitle="Control optional built-in templates and imported collections side-by-side."
		size="md"
	>
		<div class="flex flex-col gap-4">
			{#if error}
				<Banner variant="error" size="sm"><div class="text-[13px]">{error}</div></Banner>
			{/if}
			{#if notice}
				<Banner variant="default" size="sm"><div class="text-[13px]">{notice}</div></Banner>
			{/if}

			<div
				class="flex flex-col gap-3 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-surface)] p-4"
			>
				<div class="flex flex-wrap items-center justify-between gap-2">
					<div>
						<div class="text-[14px] font-medium text-[var(--text-primary)]">
							Built-in GOPOD Catalog
						</div>
						<div class="text-[13px] text-[var(--text-tertiary)]">
							{builtinCount} built-in template{builtinCount === 1 ? '' : 's'} currently installed.
						</div>
					</div>
					{#if isAdmin}
						<div class="flex items-center gap-2">
							<Button variant="secondary" size="sm" disabled={busy} onclick={runRestore}>
								<ArrowCounterClockwise size={14} /> Restore built-ins
							</Button>
							{#if builtinCount > 0}
								<Button
									variant="destructive"
									size="sm"
									disabled={busy}
									onclick={() => (confirmAction = { type: 'clear_builtins' })}
								>
									<Trash size={14} /> Clear
								</Button>
							{/if}
						</div>
					{/if}
				</div>
				{#if !isAdmin}
					<p class="m-0 text-xs text-[var(--text-tertiary)]">
						Administrator permissions are required to clear or restore the built-in catalog.
					</p>
				{/if}
			</div>

			<div class="flex flex-col gap-2">
				<span class="text-[13px] font-medium text-[var(--text-primary)]">Active Collections</span>
				{#if originStats.length === 0}
					<p class="m-0 text-[13px] text-[var(--text-tertiary)]">No templates installed.</p>
				{:else}
					<div
						class="divide-y divide-[var(--border)] overflow-hidden rounded-[var(--radius-card)] border border-[var(--border)]"
					>
						{#each originStats as item (item.origin)}
							<div
								class="flex items-center justify-between gap-3 bg-[var(--bg-table-row)] px-3.5 py-2.5"
							>
								<div class="flex min-w-0 items-center gap-2">
									<span class="truncate text-[13px] font-medium text-[var(--text-primary)]">
										{item.origin}
									</span>
									<Badge variant={item.hasBuiltin ? 'info' : 'neutral'} class="text-[11px]">
										{item.count}
									</Badge>
								</div>
								{#if item.hasBuiltin ? isAdmin : canDelete}
									<Button
										variant="ghost"
										size="sm"
										disabled={busy}
										onclick={() =>
											(confirmAction = {
												type: 'delete_origin',
												origin: item.origin,
												count: item.count
											})}
										aria-label={`Delete collection ${item.origin}`}
									>
										<Trash size={14} /> Remove
									</Button>
								{/if}
							</div>
						{/each}
					</div>
				{/if}
			</div>
		</div>

		{#snippet footer()}
			<Button variant="ghost" size="sm" onclick={onClose}>Close</Button>
		{/snippet}
	</Modal>
{/if}

{#if confirmAction}
	<Modal
		open={true}
		onclose={() => (confirmAction = null)}
		title={confirmAction.type === 'clear_builtins'
			? 'Clear built-in catalog'
			: `Remove "${confirmAction.origin}"`}
		subtitle={confirmAction.type === 'clear_builtins'
			? 'Built-in templates stay cleared across restarts and can be restored anytime.'
			: 'Removes all templates imported under this origin label.'}
		size="sm"
	>
		<p class="m-0 text-[13px] text-[var(--text-secondary)]">
			{#if confirmAction.type === 'clear_builtins'}
				Remove all <strong>{builtinCount}</strong> built-in templates? Your custom and imported collections
				will not be affected.
			{:else}
				Remove <strong>{confirmAction.count}</strong> template{confirmAction.count === 1 ? '' : 's'}
				from <strong>{confirmAction.origin}</strong>?
			{/if}
		</p>
		{#snippet footer()}
			<Button variant="ghost" size="sm" onclick={() => (confirmAction = null)}>Cancel</Button>
			<Button variant="destructive" size="sm" disabled={busy} onclick={executeConfirmed}>
				{busy ? 'Removing…' : 'Confirm remove'}
			</Button>
		{/snippet}
	</Modal>
{/if}
