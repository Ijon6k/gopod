<script lang="ts">
	import { untrack } from 'svelte';
	import {
		Badge,
		Banner,
		Button,
		CopyButton,
		Empty,
		LayerCard,
		SearchInput,
		Select,
		Tabs
	} from '$lib/components/ui';
	import { api } from '$lib/api';
	import { createPoller } from '$lib/utils/poller';
	import { CaretDown, CaretRight, Pause, Play, Trash, X } from 'phosphor-svelte';
	import type { EngineEvent, Service } from '$lib/types';
	import {
		formatTime,
		isNotFound,
		levelVariant,
		resolveServiceName,
		type LevelFilter
	} from './audit-helpers';

	interface Props {
		services: Service[];
		requestIdFilter?: string;
	}

	let { services, requestIdFilter = $bindable('') }: Props = $props();

	const tailPoller = createPoller(
		3000,
		() => {
			if (tailing && !notAvailable) return fetchEngine(true);
		},
		{ pauseWhenHidden: true }
	);

	const levelTabs = [
		{ id: 'all', label: 'All' },
		{ id: 'info', label: 'Info' },
		{ id: 'warn', label: 'Warn' },
		{ id: 'error', label: 'Error' },
		{ id: 'debug', label: 'Debug' }
	];

	const subsystemOptions = [
		{ label: 'All subsystems', value: 'all' },
		{ label: 'Deploy', value: 'deploy' },
		{ label: 'Ingress', value: 'ingress' },
		{ label: 'Runtime', value: 'runtime' },
		{ label: 'MCP', value: 'mcp' },
		{ label: 'Auth', value: 'auth' },
		{ label: 'Backup', value: 'backup' },
		{ label: 'Notifications', value: 'notifications' },
		{ label: 'Templates', value: 'templates' },
		{ label: 'GC', value: 'gc' },
		{ label: 'System', value: 'system' }
	];

	let items = $state<EngineEvent[]>([]);
	let loading = $state(true);
	let error = $state<string | null>(null);
	let notAvailable = $state(false);
	let levelFilter = $state<LevelFilter>('all');
	let subsystemFilter = $state('all');
	let consoleServiceId = $state('all');
	let query = $state('');
	let debouncedQuery = $state('');
	let tailing = $state(true);
	let expanded = $state<Record<string, boolean>>({});

	$effect(() => {
		const raw = query;
		const timer = setTimeout(() => {
			debouncedQuery = raw;
		}, 200);
		return () => clearTimeout(timer);
	});

	function formatEventData(data: EngineEvent['data']): string {
		if (!data) return '';
		if (typeof data === 'string') {
			try {
				return JSON.stringify(JSON.parse(data), null, 2);
			} catch {
				return data;
			}
		}
		return JSON.stringify(data, null, 2);
	}

	async function fetchEngine(poll = false) {
		if (notAvailable) {
			loading = false;
			return;
		}
		if (!poll) loading = true;
		error = null;
		try {
			const latest = untrack(() => items[0]?.ts);
			const res = await api.engineEvents.list({
				level: levelFilter !== 'all' ? levelFilter : undefined,
				subsystem: subsystemFilter !== 'all' ? subsystemFilter : undefined,
				serviceId: consoleServiceId !== 'all' ? consoleServiceId : undefined,
				requestId: requestIdFilter.trim() || undefined,
				q: debouncedQuery.trim() || undefined,
				since: poll && latest ? latest : undefined,
				limit: 150
			});
			const incoming = res.items ?? [];
			if (poll && latest) {
				const known = new Set(items.map((e) => e.id));
				const fresh = incoming.filter((e) => !known.has(e.id));
				items = [...fresh, ...items].slice(0, 500);
			} else {
				items = incoming.slice(0, 500);
			}
		} catch (err) {
			if (isNotFound(err)) {
				notAvailable = true;
				items = [];
			} else if (!poll) {
				error = err instanceof Error ? err.message : 'Failed to load engine events.';
			}
		} finally {
			loading = false;
		}
	}

	function toggleTail() {
		tailing = !tailing;
		if (tailing) void fetchEngine(false);
	}

	function clearConsoleView() {
		items = [];
		expanded = {};
	}

	function toggleExpanded(id: string) {
		expanded = { ...expanded, [id]: !expanded[id] };
	}

	function eventCopyText(evt: EngineEvent): string {
		const parts = [
			`[${evt.ts}] [${(evt.level || 'info').toUpperCase()}] [${evt.subsystem || evt.scope || 'system'}]`,
			evt.action || '',
			evt.requestId ? `(req=${evt.requestId})` : '',
			evt.message || ''
		].filter(Boolean);
		const data = formatEventData(evt.data);
		if (data) parts.push(data);
		return parts.join(' ');
	}

	$effect(() => {
		void levelFilter;
		void subsystemFilter;
		void consoleServiceId;
		void requestIdFilter;
		void debouncedQuery;
		void fetchEngine(false);
	});

	$effect(() => {
		void tailing;
		void notAvailable;
		if (tailing && !notAvailable) {
			tailPoller.start();
		} else {
			tailPoller.stop();
		}
		return () => tailPoller.stop();
	});
</script>

<!-- Controls -->
<div class="flex flex-col items-stretch justify-between gap-3 lg:flex-row lg:items-center">
	<div class="flex flex-1 flex-wrap items-center gap-2">
		<Tabs variant="segmented" size="sm" tabs={levelTabs} bind:active={levelFilter} />
		<div class="w-40">
			<Select
				value={subsystemFilter}
				onValueChange={(val) => {
					if (typeof val === 'string') subsystemFilter = val;
				}}
				options={subsystemOptions}
				size="sm"
			/>
		</div>
		<div class="w-40">
			<Select
				value={consoleServiceId}
				onValueChange={(val) => {
					if (typeof val === 'string') consoleServiceId = val;
				}}
				options={[
					{ label: 'All services', value: 'all' },
					...services.map((s) => ({ label: s.name, value: s.id }))
				]}
				size="sm"
			/>
		</div>
		<div class="min-w-[200px] flex-1 sm:max-w-xs">
			<SearchInput bind:value={query} placeholder="Search message, action, actor..." />
		</div>
		{#if requestIdFilter.trim()}
			<button
				type="button"
				onclick={() => (requestIdFilter = '')}
				class="inline-flex h-7 cursor-pointer items-center gap-1 rounded-[var(--radius-sm)] border border-[var(--accent)] bg-[var(--accent-muted)] px-2 font-mono text-xs text-[var(--text-primary)]"
				title="Clear request trace filter"
			>
				<span>Request: {requestIdFilter}</span>
				<X size={12} />
			</button>
		{/if}
	</div>
	<div class="flex shrink-0 items-center gap-2">
		<span class="font-mono text-[11px] text-[var(--text-tertiary)]">
			{tailing ? 'Live tail (3s)' : 'Paused'}
		</span>
		<Button variant="secondary" size="sm" onclick={toggleTail}>
			{#if tailing}
				<Pause size={13} />
				<span>Pause</span>
			{:else}
				<Play size={13} />
				<span>Resume</span>
			{/if}
		</Button>
		<Button variant="ghost" size="sm" onclick={clearConsoleView}>
			<Trash size={13} />
			<span>Clear view</span>
		</Button>
	</div>
</div>

{#if notAvailable}
	<Empty
		size="base"
		title="Engine events endpoint unavailable"
		description="Backend has not deployed GET /api/engine/events yet (404). The engine console stream will appear here once the endpoint is available."
	/>
{:else if error}
	<Banner variant="error" size="sm">
		<div class="text-xs">
			<span class="font-medium">Failed to load engine events: </span>
			<span>{error}</span>
		</div>
	</Banner>
{:else}
	<LayerCard class="overflow-hidden p-0">
		<div
			class="flex items-center justify-between border-b border-[var(--border)] bg-[var(--bg-table-header)] px-4 py-2.5"
		>
			<span class="text-[13px] font-semibold text-[var(--text-secondary)]">Engine console</span>
			<span class="font-mono text-[11px] text-[var(--text-tertiary)]">
				{items.length} events in view
			</span>
		</div>
		{#if loading && items.length === 0}
			<div class="p-8 text-center text-[13px] text-[var(--text-tertiary)]">
				Loading engine events...
			</div>
		{:else if items.length === 0}
			<div class="p-4">
				<Empty
					size="sm"
					title="No engine events"
					description="No engine operations match the current filters. Try clearing your search or selecting a different subsystem or level."
				/>
			</div>
		{:else}
			<div class="flex flex-col divide-y divide-[var(--border-subtle)]">
				{#each items as evt (evt.id)}
					<div class="flex flex-col gap-1.5 px-4 py-2.5 text-[13px]">
						<div class="flex flex-wrap items-center gap-2">
							<span class="font-mono text-xs whitespace-nowrap text-[var(--text-tertiary)]">
								{formatTime(evt.ts)}
							</span>
							<Badge variant={levelVariant(evt.level)} size="sm" class="font-mono uppercase">
								{evt.level || 'info'}
							</Badge>
							{#if evt.subsystem}
								<Badge variant="outline" size="sm" class="font-mono text-[11px]">
									{evt.subsystem}
								</Badge>
							{:else if evt.scope}
								<span class="font-mono text-xs text-[var(--text-secondary)]">{evt.scope}</span>
							{/if}
							{#if evt.serviceId}
								<span class="font-mono text-xs text-[var(--text-tertiary)]">
									{resolveServiceName(evt.serviceId, services)}
								</span>
							{/if}
							{#if evt.requestId}
								<button
									type="button"
									onclick={() => (requestIdFilter = evt.requestId || '')}
									class="cursor-pointer border-0 bg-transparent p-0 font-mono text-[11px] text-[var(--text-tertiary)] hover:text-[var(--accent)] hover:underline"
									title="Filter by this request ID"
								>
									{evt.requestId}
								</button>
							{/if}
							{#if evt.data}
								<button
									type="button"
									onclick={() => toggleExpanded(evt.id)}
									class="flex cursor-pointer items-center gap-1 border-0 bg-transparent p-0 font-mono text-[11px] text-[var(--accent)] hover:underline"
									aria-label={expanded[evt.id] ? 'Collapse event data' : 'Expand event data'}
								>
									{#if expanded[evt.id]}
										<CaretDown size={12} />
										<span>Hide data</span>
									{:else}
										<CaretRight size={12} />
										<span>Show data</span>
									{/if}
								</button>
							{/if}
							<div class="ml-auto">
								<CopyButton text={eventCopyText(evt)} variant="icon" size={14} />
							</div>
						</div>
						<p
							class="m-0 font-mono text-[13px] leading-relaxed break-words text-[var(--text-primary)]"
						>
							{evt.message || evt.action || '-'}
						</p>
						{#if evt.data && expanded[evt.id]}
							<pre
								class="m-0 overflow-x-auto rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-surface)] p-3 font-mono text-xs leading-relaxed break-words whitespace-pre-wrap text-[var(--text-secondary)]">{formatEventData(
									evt.data
								)}</pre>
						{/if}
					</div>
				{/each}
			</div>
		{/if}
	</LayerCard>
{/if}
