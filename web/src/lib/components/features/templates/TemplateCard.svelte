<script lang="ts">
	import type { TemplateItem } from '$lib/api/templates/api';
	import { Badge } from '$lib/components/ui';
	import { Trash } from 'phosphor-svelte';
	import TemplateIcon from './TemplateIcon.svelte';

	interface Props {
		template: TemplateItem;
		canDelete?: boolean;
		onSelect: (t: TemplateItem) => void;
		onDelete: (t: TemplateItem) => void;
	}

	let { template: t, canDelete = false, onSelect, onDelete }: Props = $props();

	let originLabel = $derived(t.origin || (t.source === 'builtin' ? 'GOPOD Catalog' : 'Custom'));
</script>

<div
	role="button"
	tabindex="0"
	onclick={() => onSelect(t)}
	onkeydown={(e: KeyboardEvent) => {
		if (e.key === 'Enter' || e.key === ' ') {
			e.preventDefault();
			onSelect(t);
		}
	}}
	class="group flex h-full cursor-pointer flex-col gap-3 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)] p-4 text-left transition-colors hover:border-[var(--border-hover)] hover:bg-[var(--bg-hover)]"
>
	<div class="flex items-start gap-3">
		<TemplateIcon iconUrl={t.iconUrl} size={40} />
		<div class="min-w-0 flex-1">
			<div class="flex items-start justify-between gap-2">
				<span class="truncate text-[14px] font-medium text-[var(--text-primary)]">
					{t.name}
				</span>
				{#if canDelete}
					<button
						type="button"
						title="Delete template"
						aria-label={`Delete ${t.name}`}
						class="-mt-1 -mr-1 flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center rounded-[var(--radius-sm)] text-[var(--text-tertiary)] opacity-70 transition-colors group-hover:opacity-100 hover:bg-[var(--bg-surface)] hover:text-[var(--status-red)]"
						onclick={(e) => {
							e.stopPropagation();
							onDelete(t);
						}}
					>
						<Trash size={14} />
					</button>
				{/if}
			</div>
			<div class="mt-1.5 flex flex-wrap items-center gap-1.5">
				<Badge
					variant={t.source === 'builtin' ? 'info' : 'neutral'}
					class="max-w-[160px] truncate text-[11px]"
					title={originLabel}
				>
					{originLabel}
				</Badge>
				<Badge variant="outline" class="text-[11px]">{t.category}</Badge>
			</div>
		</div>
	</div>
	<p class="m-0 line-clamp-2 text-[13px] leading-relaxed text-[var(--text-secondary)]">
		{t.description || 'Deployable Compose blueprint normalized for rootless Podman.'}
	</p>
</div>
