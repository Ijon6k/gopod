<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { Button, LayerCard } from '$lib/components/ui';
	import { ArrowCounterClockwise, House } from 'phosphor-svelte';

	let status = $derived(page.status || 500);
	let message = $derived(page.error?.message || 'An unexpected error occurred.');
</script>

<svelte:head>
	<title>{status} — GOPOD</title>
</svelte:head>

<div class="flex min-h-[60vh] w-full items-center justify-center p-6">
	<LayerCard class="flex w-full max-w-md flex-col gap-4 p-6">
		<div class="flex flex-col gap-1">
			<span class="font-mono text-xs font-medium text-[var(--text-tertiary)]">
				HTTP {status}
			</span>
			<h1 class="m-0 text-lg font-semibold text-[var(--text-primary)]">
				{status === 404 ? 'Page not found' : 'Something went wrong'}
			</h1>
			<p class="m-0 mt-1 text-[13px] leading-relaxed text-[var(--text-secondary)]">
				{message}
			</p>
		</div>
		<div class="flex flex-wrap items-center gap-2 pt-1">
			<Button variant="primary" size="sm" onclick={() => window.location.reload()}>
				<ArrowCounterClockwise size={14} /> Reload page
			</Button>
			<Button variant="secondary" size="sm" onclick={() => goto('/')}>
				<House size={14} /> Back to Overview
			</Button>
		</div>
	</LayerCard>
</div>
