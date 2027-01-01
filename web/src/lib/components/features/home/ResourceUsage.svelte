<script lang="ts">
	import { cn } from '$lib/utils/cn';
	import { Tabs, Chart } from '$lib/components/ui';
	import { LayerCard } from 'kumo-svelte';
	import { echarts } from '$lib/utils/echarts-lite';
	import { timeseriesTimeTick, toTimeseriesTuples } from '$lib/utils/timeseries';
	import { ui } from '$lib/stores/ui.svelte';
	import type { TimeSeriesPoint } from '$lib/types';

	interface Props {
		data: Record<string, TimeSeriesPoint[]>;
		chartMeta: Record<string, { current: string }>;
		class?: string;
	}

	let { data, chartMeta, class: className = '' }: Props = $props();

	const tabs = [
		{ id: 'cpu', label: 'CPU' },
		{ id: 'memory', label: 'Memory' },
		{ id: 'storage', label: 'Storage' }
	];

	let activeTab = $state('cpu');
	let currentData = $derived(data[activeTab] ?? []);
	let tuples = $derived(toTimeseriesTuples(currentData));
	let unit = $derived(activeTab === 'cpu' ? '%' : 'GB');
	let seriesName = $derived(tabs.find((t) => t.id === activeTab)?.label ?? 'Usage');
	let isDark = $derived(ui.theme === 'dark');

	const chartOptions = $derived.by(() => {
		const textColor = isDark ? '#a1a1aa' : '#52525b';
		const splitLineColor = isDark ? '#27272a' : '#f0f1f4';
		const tooltipBg = isDark ? '#18181b' : '#ffffff';
		const tooltipBorder = isDark ? '#27272a' : '#e4e4e7';
		const tooltipText = isDark ? '#f4f4f5' : '#18181b';

		return {
			animation: false,
			grid: { left: 0, right: 4, top: 12, bottom: 0, containLabel: true },
			tooltip: {
				trigger: 'axis' as const,
				confine: true,
				backgroundColor: tooltipBg,
				borderColor: tooltipBorder,
				borderWidth: 1,
				textStyle: { color: tooltipText, fontSize: 12 },
				valueFormatter: (value: unknown) => `${Number(value).toFixed(2)} ${unit}`
			},
			xAxis: {
				type: 'time' as const,
				splitNumber: 4,
				axisLine: { show: false },
				axisTick: { show: false },
				axisLabel: {
					color: textColor,
					fontSize: 10,
					hideOverlap: true,
					formatter: (value: number) => timeseriesTimeTick(value)
				},
				splitLine: { show: false }
			},
			yAxis: {
				type: 'value' as const,
				splitNumber: 3,
				axisLine: { show: false },
				axisTick: { show: false },
				axisLabel: {
					color: textColor,
					fontSize: 10,
					formatter: (value: number) => (unit === '%' ? `${value}%` : `${value}`)
				},
				splitLine: {
					lineStyle: { color: splitLineColor, type: 'dashed' as const }
				}
			},
			series: [
				{
					name: seriesName,
					type: 'line' as const,
					data: tuples,
					showSymbol: false,
					smooth: false,
					lineStyle: { color: '#4290F0', width: 2 },
					itemStyle: { color: '#4290F0' },
					areaStyle: {
						color: {
							type: 'linear' as const,
							x: 0,
							y: 0,
							x2: 0,
							y2: 1,
							colorStops: [
								{ offset: 0, color: 'rgba(66, 144, 240, 0.35)' },
								{ offset: 1, color: 'rgba(66, 144, 240, 0)' }
							]
						}
					}
				}
			]
		};
	});

	// Timeliness stamp computed from the actual samples, never invented:
	// when the engine stops reporting, the stamp holds its breath.
	let stamp = $derived.by(() => {
		if (tuples.length < 2) return '';
		const first = tuples[0][0];
		const last = tuples[tuples.length - 1][0];
		const mins = Math.max(1, Math.round((last - first) / 60000));
		const d = new Date(last);
		const clock = `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}:${String(d.getSeconds()).padStart(2, '0')}`;
		return `as of ${clock} · last ${mins}m`;
	});
</script>

<LayerCard class={cn('flex flex-col p-4 sm:p-5', className)}>
	<div class="mb-4 flex min-h-[26px] flex-wrap items-center justify-between gap-2">
		<h2 class="m-0 text-base font-semibold text-[var(--text-primary)]">Resource usage</h2>
		<Tabs {tabs} bind:active={activeTab} size="sm" />
	</div>
	<div class="mb-2 flex min-w-0 flex-wrap items-baseline justify-between gap-x-2.5 gap-y-1">
		<strong
			class="min-w-0 text-xl font-semibold break-words text-[var(--text-primary)] tabular-nums sm:text-2xl"
		>
			{chartMeta[activeTab]?.current ?? '—'}
		</strong>
		{#if stamp}
			<small class="text-xs text-[var(--text-tertiary)]">{stamp}</small>
		{/if}
	</div>
	<div class="mt-auto">
		{#if tuples.length === 0}
			<div class="flex h-[184px] items-center justify-center text-xs text-[var(--text-tertiary)]">
				Waiting for resource samples…
			</div>
		{:else}
			<!--
				Live tail: the feed pushes a sample every ~2s. Render each push
				instantly with animation disabled so the line slides smoothly.
			-->
			<Chart {echarts} options={chartOptions} isDarkMode={isDark} height={184} class="w-full" />
		{/if}
	</div>
</LayerCard>
