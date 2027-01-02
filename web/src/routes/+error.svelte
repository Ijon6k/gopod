<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { Badge, Button, LayerCard } from '$lib/components/ui';
	import { resolveErrorPageMeta } from '$lib/utils/error-page';
	import { ArrowCounterClockwise, ArrowLeft, House, SignIn, WarningCircle } from 'phosphor-svelte';

	let meta = $derived(resolveErrorPageMeta(page.status || 500, page.error?.message));
	let currentPath = $derived(page.url?.pathname || '/');

	function goBack() {
		if (typeof window !== 'undefined' && window.history.length > 1) {
			window.history.back();
		} else {
			void goto('/');
		}
	}
</script>

<svelte:head>
	<title>{meta.code} {meta.title} — GOPOD</title>
</svelte:head>

<div class="flex min-h-[65vh] w-full items-center justify-center p-6">
	<LayerCard class="flex w-full max-w-lg flex-col gap-5 p-6">
		<div class="flex items-start gap-3">
			<span
				class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-surface)] text-[var(--text-secondary)]"
				aria-hidden="true"
			>
				<WarningCircle size={18} />
			</span>
			<div class="min-w-0 flex-1">
				<div class="flex flex-wrap items-center gap-2">
					<span class="font-mono text-xs font-semibold text-[var(--text-primary)] tabular-nums">
						HTTP {meta.code}
					</span>
					<Badge variant={meta.badgeVariant} class="text-[11px]">{meta.badge}</Badge>
					<span
						class="max-w-[220px] truncate rounded-[var(--radius-sm)] bg-[var(--bg-hover)] px-1.5 py-0.5 font-mono text-[11px] text-[var(--text-tertiary)]"
						title={currentPath}
					>
						{currentPath}
					</span>
				</div>
				<h1 class="m-0 mt-2 text-lg font-semibold text-[var(--text-primary)]">{meta.title}</h1>
				<p class="m-0 mt-1 text-[13px] leading-relaxed text-[var(--text-secondary)]">
					{meta.description}
				</p>
			</div>
		</div>

		{#if meta.detail}
			<div
				class="rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2 font-mono text-xs break-words text-[var(--text-tertiary)]"
			>
				{meta.detail}
			</div>
		{/if}

		<div class="flex flex-wrap items-center gap-2 border-t border-[var(--border-subtle)] pt-4">
			{#if meta.primaryAction === 'login'}
				<Button variant="primary" size="sm" class="min-h-[28px]" onclick={() => goto('/login')}>
					<SignIn size={14} /> Sign in
				</Button>
				<Button
					variant="secondary"
					size="sm"
					class="min-h-[28px]"
					onclick={() => window.location.reload()}
				>
					<ArrowCounterClockwise size={14} /> Reload page
				</Button>
			{:else if meta.primaryAction === 'overview'}
				<Button variant="primary" size="sm" class="min-h-[28px]" onclick={() => goto('/')}>
					<House size={14} /> Back to Overview
				</Button>
				<Button variant="secondary" size="sm" class="min-h-[28px]" onclick={goBack}>
					<ArrowLeft size={14} /> Go back
				</Button>
			{:else}
				<Button
					variant="primary"
					size="sm"
					class="min-h-[28px]"
					onclick={() => window.location.reload()}
				>
					<ArrowCounterClockwise size={14} /> Reload page
				</Button>
				<Button variant="secondary" size="sm" class="min-h-[28px]" onclick={() => goto('/')}>
					<House size={14} /> Back to Overview
				</Button>
				<Button variant="ghost" size="sm" class="min-h-[28px]" onclick={goBack}>
					<ArrowLeft size={14} /> Go back
				</Button>
			{/if}
		</div>
	</LayerCard>
</div>
