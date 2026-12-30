<script lang="ts">
	import { BaseEdge, EdgeLabel, getSmoothStepPath, Position, type EdgeProps } from '@xyflow/svelte';

	let {
		id,
		sourceX,
		sourceY,
		targetX,
		targetY,
		sourcePosition = Position.Right,
		targetPosition = Position.Left,
		label,
		selected,
		markerEnd,
		style,
		data
	}: EdgeProps = $props();

	let pathData = $derived.by(() => {
		if (
			typeof sourceX !== 'number' ||
			typeof sourceY !== 'number' ||
			typeof targetX !== 'number' ||
			typeof targetY !== 'number' ||
			isNaN(sourceX) ||
			isNaN(sourceY) ||
			isNaN(targetX) ||
			isNaN(targetY)
		) {
			return { path: '', labelX: 0, labelY: 0 };
		}
		try {
			const [p, lx, ly] = getSmoothStepPath({
				sourceX,
				sourceY,
				targetX,
				targetY,
				sourcePosition: sourcePosition || Position.Right,
				targetPosition: targetPosition || Position.Left,
				borderRadius: 12
			});
			const fallbackPath = `M ${sourceX} ${sourceY} L ${targetX} ${targetY}`;
			return {
				path: p || fallbackPath,
				labelX: lx || (sourceX + targetX) / 2,
				labelY: ly || (sourceY + targetY) / 2
			};
		} catch {
			const fallbackPath = `M ${sourceX} ${sourceY} L ${targetX} ${targetY}`;
			return {
				path: fallbackPath,
				labelX: (sourceX + targetX) / 2,
				labelY: (sourceY + targetY) / 2
			};
		}
	});

	let path = $derived(pathData.path);
	let labelX = $derived(pathData.labelX);
	let labelY = $derived(pathData.labelY);

	let kind = $derived((data as any)?.kind || 'workload');
	let isDashed = $derived(
		(data as any)?.dashed || kind === 'localhost-port' || kind === 'localhost' || false
	);
	let isStopped = $derived((data as any)?.isStopped || false);
	let dimmed = $derived(Boolean((data as any)?.dimmed));
	let highlighted = $derived(Boolean((data as any)?.highlighted));

	let strokeColor = $derived.by(() => {
		if (selected || highlighted) return 'var(--accent)';
		if (isStopped) return 'var(--text-tertiary)';
		if (kind === 'localhost-port' || kind === 'localhost') return 'var(--status-blue)';
		if (kind === 'direct-port') return 'var(--status-amber)';
		if (kind === 'storage') return 'var(--status-amber)';
		if (kind === 'ingress') return 'var(--accent)';
		return 'var(--accent)';
	});

	let dotClass = $derived.by(() => {
		if (isStopped) return 'bg-[var(--text-tertiary)]';
		if (kind === 'localhost-port' || kind === 'localhost') return 'bg-[var(--status-blue)]';
		if (kind === 'direct-port' || kind === 'storage') return 'bg-[var(--status-amber)]';
		return 'bg-[var(--accent)]';
	});

	let strokeWidth = $derived(selected || highlighted ? 2.2 : 1.5);
</script>

<g class="transition-opacity duration-150" style={dimmed ? 'opacity: 0.16;' : undefined}>
	{#if !isStopped}
		<path
			d={path}
			fill="none"
			stroke={strokeColor}
			stroke-width={strokeWidth + 2.5}
			stroke-opacity={selected ? 0.35 : 0.14}
			class="pointer-events-none"
		/>
	{/if}

	<!-- Interactive Hover Hit Area -->
	<path
		d={path}
		fill="none"
		stroke="transparent"
		stroke-width={14}
		class="pointer-events-auto cursor-pointer"
	/>

	<BaseEdge
		{id}
		{path}
		{markerEnd}
		style="stroke: {strokeColor}; stroke-width: {strokeWidth}px; {isDashed
			? 'stroke-dasharray: 5 4; stroke-opacity: 0.65;'
			: ''} {style || ''}"
		class="transition-colors"
	/>

	{#if label}
		<EdgeLabel x={labelX} y={labelY} selectEdgeOnClick transparent>
			<div
				class="inline-flex max-w-[200px] items-center gap-1.5 rounded-[var(--radius-sm)] border border-[var(--color-kumo-line)] bg-[var(--color-kumo-base)] px-2 py-0.5 font-mono text-[10px] font-medium text-[var(--text-secondary)] shadow-xs select-none"
				title={String(label)}
			>
				<span class="h-1.5 w-1.5 shrink-0 rounded-full {dotClass}"></span>
				<span class="truncate">{label}</span>
			</div>
		</EdgeLabel>
	{/if}
</g>
