<script lang="ts">
	import { Cube } from 'phosphor-svelte';

	interface Props {
		iconUrl?: string;
		size?: number;
		class?: string;
	}

	let { iconUrl = '', size = 32, class: className = '' }: Props = $props();
	let failed = $state(false);
	$effect(() => {
		void iconUrl;
		failed = false;
	});
</script>

<span
	class="flex shrink-0 items-center justify-center overflow-hidden rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] text-[var(--text-secondary)] {className}"
	style="width: {size}px; height: {size}px"
	aria-hidden="true"
>
	{#if iconUrl && !failed}
		<img
			src={iconUrl}
			alt=""
			class="h-full w-full object-contain p-0.5"
			loading="lazy"
			onerror={() => (failed = true)}
		/>
	{:else}
		<Cube size={Math.round(size * 0.55)} />
	{/if}
</span>
