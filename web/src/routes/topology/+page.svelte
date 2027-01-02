<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import {
		projects,
		services,
		containers,
		pods,
		domains,
		volumes,
		networks,
		server
	} from '$lib/data';
	import {
		TopologyCanvas,
		TopologyInspector,
		computeTopologyGraph,
		computeTopologyStructureKey,
		type SelectedItem
	} from '$lib/components/features/topology';
	import {
		ShareNetwork,
		Globe,
		Minus,
		Plus,
		CornersOut,
		Database,
		ShieldCheck,
		FileText,
		Cube,
		HardDrive,
		Plugs,
		CaretDown,
		CaretLeft
	} from 'phosphor-svelte';
	import { onMount, untrack } from 'svelte';
	import { Badge, DropdownMenu } from 'kumo-svelte';
	import Button from '$lib/components/ui/Button.svelte';

	// Query param support (e.g., /topology?project=aerochat)
	let initialProject = page.url.searchParams.get('project');
	let userSelectedView = $state(false);
	let viewMode = $state(
		initialProject && projects.some((p) => p.id === initialProject) ? initialProject : 'global'
	);

	// Sync ?project=<id> after hard refresh once projects store finishes loading asynchronously
	$effect(() => {
		if (!initialProject || userSelectedView) return;
		if (viewMode !== initialProject && projects.some((p) => p.id === initialProject)) {
			viewMode = initialProject;
		}
	});

	let selectedItem: SelectedItem = $state(null);
	let zoomPercent = $state(100);

	// Track structural fingerprint so telemetry ticks (CPU/RAM) don't rebuild nodes
	let topologyStructureKey = $derived(
		computeTopologyStructureKey({
			projects,
			services,
			containers,
			pods,
			domains,
			volumes,
			server,
			viewMode
		})
	);

	let graph = $derived.by(() => {
		void topologyStructureKey;
		return untrack(() =>
			computeTopologyGraph({
				projects,
				services,
				containers,
				pods,
				domains,
				volumes,
				networks,
				server,
				viewMode
			})
		);
	});

	let currentProject = $derived(projects.find((p) => p.id === viewMode));

	function setViewMode(mode: string) {
		userSelectedView = true;
		viewMode = mode;
		selectedItem = null;
		if (mode === 'global') {
			goto('/topology', { replace: true, reset: false });
		} else {
			goto(`/topology?project=${mode}`, { replace: true, reset: false });
		}
	}

	let canvasRef = $state<TopologyCanvas | null>(null);

	function handleZoomIn() {
		canvasRef?.zoomIn();
	}

	function handleZoomOut() {
		canvasRef?.zoomOut();
	}

	function handleResetZoom() {
		canvasRef?.resetZoom();
	}

	function handleFitView() {
		canvasRef?.fitView();
	}

	function handleKeyDown(e: KeyboardEvent) {
		if (e.key === 'Escape' && selectedItem) {
			selectedItem = null;
		}
	}

	onMount(() => {
		window.addEventListener('keydown', handleKeyDown);
		return () => {
			window.removeEventListener('keydown', handleKeyDown);
		};
	});
</script>

<svelte:head>
	<title>Canvas — GOPOD</title>
</svelte:head>

<div class="relative flex h-full w-full flex-1 overflow-hidden bg-[var(--bg-canvas)] select-none">
	<TopologyCanvas
		bind:this={canvasRef}
		{graph}
		{selectedItem}
		onselect={(item) => (selectedItem = item)}
		onzoomchange={(z) => (zoomPercent = z)}
	/>

	<!-- Floating HUD Header & Scope Selector (Top-Left) -->
	<div
		class="pointer-events-auto absolute top-3.5 left-3.5 z-20 flex w-auto max-w-none flex-col items-start gap-2"
	>
		<div
			class="flex items-center gap-2.5 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)]/95 p-1.5 pl-3 whitespace-nowrap shadow-lg backdrop-blur-md"
		>
			<div class="flex shrink-0 items-center gap-2">
				<ShareNetwork size={16} class="shrink-0 text-[var(--accent)]" />
				<span class="text-xs font-semibold text-[var(--text-primary)]">Canvas</span>
			</div>

			<div class="h-4 w-px shrink-0 bg-[var(--border)]"></div>

			<DropdownMenu>
				<DropdownMenu.Trigger
					class="flex cursor-pointer items-center gap-1.5 rounded-[var(--radius-sm)] border-0 bg-transparent px-1.5 py-0.5 text-xs font-[var(--font-sans)] font-medium text-[var(--text-primary)] outline-none hover:bg-[var(--bg-hover)]"
				>
					<span class="max-w-[180px] truncate sm:max-w-[240px]">
						{#if viewMode === 'global'}
							Global Infrastructure (Overview)
						{:else}
							{currentProject?.name ?? viewMode} (Project)
						{/if}
					</span>
					<CaretDown size={11} class="shrink-0 text-[var(--text-tertiary)]" />
				</DropdownMenu.Trigger>
				<DropdownMenu.Content class="w-60" align="start">
					<DropdownMenu.Item selected={viewMode === 'global'} onclick={() => setViewMode('global')}>
						<span class="text-xs">Global Infrastructure (Overview)</span>
					</DropdownMenu.Item>
					<DropdownMenu.Separator />
					<div class="px-2 py-1 text-[11px] font-medium text-[var(--text-muted)]">Projects</div>
					{#each projects as proj (proj.id)}
						<DropdownMenu.Item selected={viewMode === proj.id} onclick={() => setViewMode(proj.id)}>
							<span class="truncate text-xs">{proj.name} (Project)</span>
						</DropdownMenu.Item>
					{/each}
				</DropdownMenu.Content>
			</DropdownMenu>

			{#if viewMode !== 'global'}
				<button
					type="button"
					onclick={() => setViewMode('global')}
					class="ml-1 inline-flex h-6 shrink-0 cursor-pointer items-center gap-1 rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-surface)] px-2 text-xs font-medium whitespace-nowrap text-[var(--text-secondary)] transition-colors hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]"
					title="Back to Global Infrastructure Overview"
				>
					<CaretLeft size={11} class="shrink-0" />
					<span>Overview</span>
				</button>
			{/if}
		</div>

		<Badge
			variant="secondary"
			class="gap-1.5 px-3 py-1 text-xs font-normal shadow-xs backdrop-blur-xs select-none"
		>
			<span class="h-1.5 w-1.5 shrink-0 rounded-full bg-[var(--status-green)]"></span>
			<span>{graph.nodes.length} nodes · {graph.edges.length} connections</span>
			{#if currentProject}
				<span class="opacity-40">·</span>
				<span class="font-medium text-[var(--text-primary)]">{currentProject.name}</span>
			{/if}
		</Badge>
	</div>

	<!-- Floating HUD Zoom Controls (Bottom-Right on mobile, Top-Right on desktop) -->
	<div
		class="pointer-events-auto absolute right-3.5 bottom-3.5 z-20 flex items-center gap-2 pb-[env(safe-area-inset-bottom)] sm:top-3.5 sm:bottom-auto sm:pb-0"
	>
		<div
			class="flex items-center gap-1 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)]/95 p-1 shadow-lg backdrop-blur-md"
		>
			<Button
				variant="ghost"
				size="xs"
				shape="square"
				onclick={handleZoomOut}
				title="Zoom out"
				aria-label="Zoom out"
			>
				<Minus size={13} />
			</Button>

			<Button
				variant="ghost"
				size="xs"
				onclick={handleResetZoom}
				title="Reset zoom to 100%"
				class="!min-w-[46px] !px-2 font-mono text-xs text-[var(--text-secondary)]"
			>
				{zoomPercent}%
			</Button>

			<Button
				variant="ghost"
				size="xs"
				shape="square"
				onclick={handleZoomIn}
				title="Zoom in"
				aria-label="Zoom in"
			>
				<Plus size={13} />
			</Button>

			<div class="mx-0.5 h-3.5 w-px bg-[var(--border)]"></div>

			<Button
				variant="ghost"
				size="xs"
				shape="square"
				onclick={handleFitView}
				title="Fit view"
				aria-label="Fit view"
			>
				<CornersOut size={13} />
			</Button>
		</div>
	</div>

	<!-- Context-Aware Floating Legend & Navigation Hint (Bottom-Left) -->
	<div
		class="pointer-events-none absolute bottom-3.5 left-3.5 z-10 hidden items-center gap-2.5 select-none lg:flex"
	>
		<div
			class="flex items-center gap-1.5 rounded-full border border-[var(--border)] bg-[var(--bg-panel)]/90 px-3 py-1.5 shadow-xs backdrop-blur-xs"
		>
			{#if graph.viewKind === 'global'}
				<Badge variant="outline" class="gap-1.5 text-xs font-normal">
					<Globe size={12} class="text-[var(--accent)]" /> WAN
				</Badge>
				<Badge variant="outline" class="gap-1.5 text-xs font-normal">
					<ShieldCheck size={12} class="text-[var(--status-green)]" /> Caddy
				</Badge>
				<Badge variant="outline" class="gap-1.5 text-xs font-normal">
					<Database size={12} class="text-[var(--status-amber)]" /> Database
				</Badge>
				<Badge variant="outline" class="gap-1.5 text-xs font-normal">
					<FileText size={12} class="text-[var(--accent)]" /> Quadlet
				</Badge>
				<Badge variant="outline" class="gap-1.5 text-xs font-normal">
					<Plugs size={12} class="text-[var(--status-amber)]" /> Direct port
				</Badge>
			{:else}
				<Badge variant="outline" class="gap-1.5 text-xs font-normal">
					<Globe size={12} class="text-[var(--accent)]" /> Domain
				</Badge>
				<Badge variant="outline" class="gap-1.5 text-xs font-normal">
					<ShieldCheck size={12} class="text-[var(--status-green)]" /> Caddy
				</Badge>
				<Badge variant="outline" class="gap-1.5 text-xs font-normal">
					<Plugs size={12} class="text-[var(--status-amber)]" /> Port
				</Badge>
				<Badge variant="outline" class="gap-1.5 text-xs font-normal">
					<Cube size={12} /> Container
				</Badge>
				<Badge variant="outline" class="gap-1.5 text-xs font-normal">
					<HardDrive size={12} class="text-[var(--text-tertiary)]" /> Volume
				</Badge>
			{/if}
		</div>

		<div
			class="rounded-full border border-[var(--border)] bg-[var(--bg-panel)]/80 px-2.5 py-1 text-xs text-[var(--text-tertiary)]"
		>
			Drag to pan · Scroll to zoom · Click node to inspect
		</div>
	</div>

	<!-- Slide-Over Right Inspector Drawer -->
	{#if selectedItem}
		<button
			type="button"
			class="backdrop-blur-2xs fixed inset-0 z-25 cursor-pointer border-0 bg-[var(--bg-canvas)]/75 p-0 transition-opacity sm:hidden"
			onclick={() => (selectedItem = null)}
			aria-label="Close drawer overlay"
		></button>

		<div
			class="animate-in slide-in-from-right pointer-events-auto absolute top-0 right-0 bottom-0 z-30 flex h-full w-full max-w-[400px] flex-col shadow-2xl duration-200"
		>
			<TopologyInspector
				selected={selectedItem}
				onclose={() => (selectedItem = null)}
				onFocusProject={(projId) => setViewMode(projId)}
			/>
		</div>
	{/if}
</div>
