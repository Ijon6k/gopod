<script lang="ts">
	import { cn } from '$lib/utils/cn';
	import type { TimeSeriesPoint } from '$lib/types';
	import { buildSparkline } from './home-helpers';

	interface Props {
		points: TimeSeriesPoint[];
		tone?: 'accent' | 'green' | 'amber' | 'red';
		class?: string;
	}

	let { points, tone = 'accent', class: className = '' }: Props = $props();

	const strokeMap: Record<NonNullable<Props['tone']>, string> = {
		accent: 'var(--accent)',
		green: 'var(--status-green)',
		amber: 'var(--status-amber)',
		red: 'var(--status-red)'
	};

	let geom = $derived(buildSparkline(points, 88, 24, 24));
	let stroke = $derived(strokeMap[tone]);
</script>

<svg
	viewBox="0 0 88 24"
	preserveAspectRatio="none"
	class={cn('h-6 w-[88px] shrink-0 overflow-visible', className)}
	aria-hidden="true"
>
	{#if geom.hasSeries && geom.areaPath}
		<path d={geom.areaPath} fill={stroke} fill-opacity="0.12" />
	{/if}
	<path
		d={geom.linePath}
		fill="none"
		{stroke}
		stroke-width="1.5"
		stroke-linecap="round"
		stroke-linejoin="round"
		stroke-opacity={geom.hasSeries ? '0.9' : '0.28'}
	/>
</svg>
