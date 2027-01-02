<script lang="ts">
	import {
		CheckCircle,
		WarningCircle,
		Warning,
		Package,
		HardDrives,
		CaretDown,
		CaretUp,
		SquaresFour,
		FileCode
	} from 'phosphor-svelte';
	import { Badge } from 'kumo-svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import CodeEditor from '$lib/components/ui/CodeEditor.svelte';
	import type { ManifestParseResult } from '$lib/parsers/manifest-engine';

	interface Props {
		parseResult: ManifestParseResult;
		expanded?: boolean;
		rawYaml?: string;
		sourceFilename?: string;
		onToggleExpand?: () => void;
	}

	let {
		parseResult,
		expanded = $bindable(false),
		rawYaml,
		sourceFilename = 'compose.yaml',
		onToggleExpand
	}: Props = $props();

	let viewMode = $state<'cards' | 'yaml'>('cards');

	function handleToggle() {
		expanded = !expanded;
		onToggleExpand?.();
	}

	function selectView(next: 'cards' | 'yaml') {
		viewMode = next;
		if (!expanded) {
			expanded = true;
			onToggleExpand?.();
		}
	}
</script>

<div
	class="flex flex-col overflow-hidden rounded-md border border-[var(--border)] bg-[var(--bg-card)] shadow-2xs"
>
	<!-- Compact Summary Bar (Always Visible, Placed Directly Above Editor) -->
	<div
		class="flex flex-wrap items-center justify-between gap-2.5 px-3.5 py-2.5 text-xs text-[var(--text-secondary)]"
	>
		<!-- Left: Status Indicator -->
		<div class="flex min-w-0 items-center gap-2">
			{#if parseResult.valid}
				<span
					class="inline-flex shrink-0 items-center gap-1 rounded bg-[var(--status-green-muted)] px-2 py-0.5 text-[11.5px] font-medium text-[var(--status-green)] ring-1 ring-[var(--status-green-muted)]"
				>
					<CheckCircle size={13} weight="fill" />
					<span>Valid {parseResult.type === 'kubernetes' ? 'Pod manifest' : 'Compose stack'}</span>
				</span>
			{:else}
				<span
					class="inline-flex shrink-0 items-center gap-1 rounded bg-[var(--status-red-muted)] px-2 py-0.5 text-[11.5px] font-medium text-[var(--status-red)] ring-1 ring-[var(--status-red-muted)]"
				>
					<WarningCircle size={13} weight="fill" />
					<span>Syntax error</span>
				</span>
			{/if}

			<!-- Workload & Volume Chips -->
			{#if parseResult.valid && parseResult.workloads.length > 0}
				<div class="hidden items-center gap-1.5 sm:flex">
					<span
						class="inline-flex items-center gap-1 rounded bg-[var(--bg-table-row-alt)] px-2 py-0.5 font-mono text-[11px] text-[var(--text-secondary)]"
					>
						<Package size={12} class="text-[var(--accent)]" />
						<span>
							{parseResult.workloads.length}
							{parseResult.workloads.length === 1 ? 'container' : 'containers'}
						</span>
					</span>

					{#if parseResult.volumes.length > 0}
						<span
							class="inline-flex items-center gap-1 rounded bg-[var(--bg-table-row-alt)] px-2 py-0.5 font-mono text-[11px] text-[var(--text-secondary)]"
						>
							<HardDrives size={12} />
							<span>
								{parseResult.volumes.length}
								{parseResult.volumes.length === 1 ? 'volume' : 'volumes'}
							</span>
						</span>
					{/if}
				</div>
			{/if}

			<!-- Inline Error / Warning snippet -->
			{#if !parseResult.valid && parseResult.errors.length > 0}
				<span class="truncate font-mono text-[11px] text-[var(--status-red)]">
					{parseResult.errors[0]}
				</span>
			{:else if parseResult.warnings.length > 0}
				<span
					class="inline-flex max-w-[340px] items-center gap-1 truncate rounded bg-[var(--status-amber-muted)] px-1.5 py-0.5 text-[11px] font-medium text-[var(--status-amber)] ring-1 ring-[var(--status-amber-muted)]"
					title={parseResult.warnings.join(' • ')}
				>
					<Warning size={12} weight="fill" />
					<span class="truncate">{parseResult.warnings[0]}</span>
				</span>
			{/if}
		</div>

		<!-- Right: View Switcher (Cards / Read-only YAML) + Collapse Toggle -->
		{#if parseResult.valid && parseResult.workloads.length > 0}
			<div class="flex items-center gap-2">
				{#if rawYaml && rawYaml.trim().length > 0}
					<div
						class="inline-flex items-center rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-surface)] p-0.5 text-[11px]"
					>
						<button
							type="button"
							onclick={() => selectView('cards')}
							class="inline-flex cursor-pointer items-center gap-1 rounded px-2 py-1 leading-none font-medium whitespace-nowrap transition-colors {expanded &&
							viewMode === 'cards'
								? 'bg-[var(--bg-panel)] text-[var(--text-primary)] shadow-xs'
								: 'text-[var(--text-tertiary)] hover:text-[var(--text-secondary)]'}"
						>
							<SquaresFour size={12} />
							<span>Stack overview</span>
						</button>
						<button
							type="button"
							onclick={() => selectView('yaml')}
							class="inline-flex cursor-pointer items-center gap-1 rounded px-2 py-1 leading-none font-medium whitespace-nowrap transition-colors {expanded &&
							viewMode === 'yaml'
								? 'bg-[var(--bg-panel)] text-[var(--text-primary)] shadow-xs'
								: 'text-[var(--text-tertiary)] hover:text-[var(--text-secondary)]'}"
						>
							<FileCode size={12} />
							<span>View YAML</span>
						</button>
					</div>
				{/if}

				<Button
					variant="ghost"
					size="sm"
					onclick={handleToggle}
					class="h-7 gap-1 px-2 text-[11.5px] font-medium text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
				>
					<span>{expanded ? 'Hide preview' : 'Inspect workloads'}</span>
					<span
						class="py-0.2 rounded bg-[var(--bg-table-row-alt)] px-1.5 font-mono text-[10px] text-[var(--accent)]"
					>
						{parseResult.workloads.length}
					</span>
					{#if expanded}
						<CaretUp size={12} />
					{:else}
						<CaretDown size={12} />
					{/if}
				</Button>
			</div>
		{/if}
	</div>

	<!-- Collapsible Workload Inspection / Read-only YAML Drawer -->
	{#if expanded && parseResult.valid && parseResult.workloads.length > 0}
		<div class="border-t border-[var(--border)] bg-[var(--bg-table-row-alt)] p-3">
			{#if viewMode === 'yaml' && rawYaml && rawYaml.trim().length > 0}
				<div class="overflow-hidden rounded-[var(--radius-sm)] border border-[var(--border)]">
					<CodeEditor
						value={rawYaml}
						language="yaml"
						readOnly={true}
						title={`${sourceFilename} (read-only)`}
						height="360px"
					/>
				</div>
			{:else}
				<div class="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-3">
					{#each parseResult.workloads as w}
						<div
							class="flex min-w-0 flex-col gap-1.5 rounded border border-[var(--border)] bg-[var(--bg-card)] p-2.5 shadow-2xs"
						>
							<!-- Workload Name & Role -->
							<div class="flex items-center justify-between gap-1.5">
								<span
									class="truncate font-mono text-[12.5px] font-semibold text-[var(--text-primary)]"
								>
									{w.name}
								</span>
								<Badge
									variant={w.role === 'main'
										? 'primary'
										: w.role === 'sidecar'
											? 'neutral'
											: 'neutral'}
									class="text-[10px] font-semibold tracking-wider uppercase"
								>
									{w.role}
								</Badge>
							</div>

							<!-- Image -->
							<div class="truncate text-[11px] text-[var(--text-tertiary)]" title={w.image}>
								<span class="text-[var(--text-muted)]">Image:</span>
								<span class="font-mono text-[var(--text-secondary)]">{w.image || '(none)'}</span>
							</div>

							<!-- Ports -->
							{#if w.ports.length > 0}
								<div class="flex flex-wrap items-center gap-1 pt-0.5">
									{#each w.ports as p}
										<span
											class="rounded border border-[var(--border-subtle)] bg-[var(--bg-table-row)] px-1.5 py-0.5 font-mono text-[10.5px] text-[var(--accent)]"
										>
											{p.raw}
										</span>
									{/each}
								</div>
							{/if}

							<!-- Volume Mounts -->
							{#if w.volumeMounts && w.volumeMounts.length > 0}
								<div
									class="truncate text-[10.5px] text-[var(--text-tertiary)]"
									title={w.volumeMounts.join(', ')}
								>
									<span class="text-[var(--text-muted)]">Mounts:</span>
									<span class="font-mono text-[var(--text-secondary)]">{w.volumeMounts[0]}</span>
								</div>
							{/if}
						</div>
					{/each}
				</div>
			{/if}

			<!-- Warnings list if any -->
			{#if parseResult.warnings.length > 0}
				<div
					class="mt-2.5 flex flex-col gap-1 rounded bg-[var(--status-amber-muted)] p-2 text-[11.5px] text-[var(--status-amber)] ring-1 ring-[var(--status-amber-muted)]"
				>
					{#each parseResult.warnings as warn}
						<div class="flex items-start gap-1.5">
							<Warning size={13} weight="fill" class="mt-0.5 shrink-0 text-[var(--status-amber)]" />
							<span>{warn}</span>
						</div>
					{/each}
				</div>
			{/if}
		</div>
	{/if}
</div>
