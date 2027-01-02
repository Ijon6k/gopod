<script lang="ts">
	import { onMount } from 'svelte';
	import {
		Banner,
		Badge,
		Button,
		Empty,
		LayerCard,
		SearchInput,
		Select,
		Table,
		TableBody,
		TableCell,
		TableHead,
		TableHeader,
		TableRow
	} from '$lib/components/ui';
	import { api } from '$lib/api';
	import type { AuditLog } from '$lib/api/audit/types';
	import { ArrowClockwise, TerminalWindow, X } from 'phosphor-svelte';
	import type { Project, Service } from '$lib/types';
	import {
		activityStatusVariant,
		formatTime,
		isNotFound,
		openEntity,
		resolveProjectName,
		resolveServiceName,
		timeAgo
	} from './audit-helpers';

	interface Props {
		projects: Project[];
		services: Service[];
		onTraceRequest?: (requestId: string) => void;
	}

	let { projects, services, onTraceRequest }: Props = $props();

	function outcomeDotClass(outcome: string): string {
		const s = (outcome || '').toLowerCase();
		if (s === 'success') return 'bg-[var(--status-green)]';
		if (s === 'failed' || s === 'failure' || s === 'error') return 'bg-[var(--status-red)]';
		if (s === 'denied' || s === 'cancelled') return 'bg-[var(--status-amber)]';
		return 'bg-[var(--text-tertiary)]';
	}

	let items = $state<AuditLog[]>([]);
	let nextCursor = $state('');
	let hasMore = $state(false);
	let loading = $state(true);
	let loadingMore = $state(false);
	let refreshing = $state(false);
	let error = $state<string | null>(null);
	let notAvailable = $state(false);
	let selected = $state<AuditLog | null>(null);

	let selectedProjectId = $state('all');
	let selectedServiceId = $state('all');
	let selectedOutcome = $state('all');
	let selectedSource = $state('all');
	let query = $state('');
	let debouncedQuery = $state('');
	let sentinel: HTMLDivElement | undefined = $state();
	let requestSeq = 0;

	let filteredServices = $derived(
		selectedProjectId === 'all'
			? services
			: services.filter((s) => s.projectId === selectedProjectId)
	);

	function filterParams() {
		return {
			q: debouncedQuery.trim() || undefined,
			projectId: selectedProjectId !== 'all' ? selectedProjectId : undefined,
			serviceId: selectedServiceId !== 'all' ? selectedServiceId : undefined,
			status: selectedOutcome !== 'all' ? selectedOutcome : undefined,
			source: selectedSource !== 'all' ? selectedSource : undefined,
			limit: 50
		};
	}

	async function reload() {
		const seq = ++requestSeq;
		loading = true;
		error = null;
		selected = null;
		try {
			const res = await api.audit.listCursor(filterParams());
			if (seq !== requestSeq) return;
			items = res.items;
			nextCursor = res.nextCursor;
			hasMore = res.hasMore;
		} catch (err) {
			if (seq !== requestSeq) return;
			if (isNotFound(err)) {
				notAvailable = true;
				items = [];
				hasMore = false;
			} else {
				error = err instanceof Error ? err.message : 'Failed to load audit log.';
			}
		} finally {
			if (seq === requestSeq) {
				loading = false;
				refreshing = false;
			}
		}
	}

	async function loadMore() {
		if (loading || loadingMore || !hasMore || !nextCursor) return;
		const seq = requestSeq;
		loadingMore = true;
		try {
			const res = await api.audit.listCursor({ ...filterParams(), cursor: nextCursor });
			if (seq !== requestSeq) return;
			const seen = new Set(items.map((i) => i.id));
			items = [...items, ...res.items.filter((i) => !seen.has(i.id))];
			nextCursor = res.nextCursor;
			hasMore = res.hasMore;
		} catch (err) {
			if (seq === requestSeq) {
				error = err instanceof Error ? err.message : 'Failed to load more events.';
			}
		} finally {
			loadingMore = false;
		}
	}

	function handleRefresh() {
		refreshing = true;
		void reload();
	}

	$effect(() => {
		const q = query;
		const t = setTimeout(() => {
			if (q !== debouncedQuery) debouncedQuery = q;
		}, 350);
		return () => clearTimeout(t);
	});

	$effect(() => {
		void debouncedQuery;
		void selectedProjectId;
		void selectedServiceId;
		void selectedOutcome;
		void selectedSource;
		void reload();
	});

	$effect(() => {
		if (!sentinel || !hasMore || loading) return;
		const observer = new IntersectionObserver(
			(entries) => {
				if (entries.some((e) => e.isIntersecting)) void loadMore();
			},
			{ root: null, rootMargin: '200px 0px' }
		);
		observer.observe(sentinel);
		return () => observer.disconnect();
	});

	function actorPrimary(item: AuditLog): string {
		return item.actorName || item.actorEmail || item.actor || 'System';
	}

	function actorSubline(item: AuditLog): string[] {
		const parts: string[] = [];
		if (item.actorEmail && item.actorEmail !== actorPrimary(item)) parts.push(item.actorEmail);
		if (item.tokenName) {
			const prefix = item.tokenPrefix ? ` · ${item.tokenPrefix}` : '';
			const preset = item.tokenPreset ? ` · ${item.tokenPreset}` : '';
			parts.push(`token ${item.tokenName}${prefix}${preset}`);
		}
		if (item.clientLabel && item.clientLabel !== item.userAgent) parts.push(item.clientLabel);
		return parts;
	}

	function sourceLabel(item: AuditLog): string {
		const source = (item.source || 'system').toLowerCase();
		switch (source) {
			case 'web':
				return 'Web';
			case 'mcp':
				return 'MCP';
			case 'cli':
				return 'CLI';
			case 'api':
				return 'API';
			case 'webhook':
				return 'Webhook';
			case 'legacy':
				return 'Legacy';
			case 'system':
				return 'System';
			default:
				return source.toUpperCase();
		}
	}

	function sourceVariant(item: AuditLog): 'info' | 'secondary' | 'warning' | 'neutral' {
		const s = (item.source || '').toLowerCase();
		if (s === 'mcp') return 'info';
		if (s === 'cli') return 'secondary';
		if (s === 'webhook') return 'warning';
		return 'neutral';
	}

	function targetLabel(item: AuditLog): string {
		if (item.serviceId) return `Service: ${resolveServiceName(item.serviceId, services)}`;
		if (item.projectId) return `Project: ${resolveProjectName(item.projectId, projects)}`;
		if (item.targetLabel) return item.targetLabel;
		if (item.targetType && item.targetId) return `${item.targetType}: ${item.targetId}`;
		return item.target || '-';
	}

	function linkedEntity(item: AuditLog): boolean {
		return Boolean(item.serviceId || item.projectId);
	}

	function openLinked(item: AuditLog) {
		openEntity(
			{
				id: item.id,
				ts: item.createdAt,
				actor: item.actor,
				action: item.action,
				entity: item.targetType || '',
				entityId: item.targetId,
				projectId: item.projectId,
				serviceId: item.serviceId,
				status: item.outcome || item.status
			},
			services
		);
	}

	function prettyDetail(item: AuditLog): string {
		if (!item.detail) return '';
		try {
			return JSON.stringify(JSON.parse(item.detail), null, 2);
		} catch {
			return item.detail;
		}
	}

	onMount(() => {
		void reload();
	});
</script>

<div class="flex flex-col items-stretch justify-between gap-3 sm:flex-row sm:items-start">
	<div class="flex flex-1 flex-wrap items-center gap-2.5">
		<div class="w-full sm:w-64">
			<SearchInput bind:value={query} placeholder="Search action, actor, target..." />
		</div>
		<div class="w-40">
			<Select
				value={selectedProjectId}
				onValueChange={(val) => {
					if (typeof val === 'string') {
						selectedProjectId = val;
						selectedServiceId = 'all';
					}
				}}
				options={[
					{ label: 'All projects', value: 'all' },
					...projects.map((p) => ({ label: p.name, value: p.id }))
				]}
				size="sm"
			/>
		</div>
		<div class="w-40">
			<Select
				value={selectedServiceId}
				onValueChange={(val) => {
					if (typeof val === 'string') selectedServiceId = val;
				}}
				options={[
					{ label: 'All services', value: 'all' },
					...filteredServices.map((s) => ({ label: s.name, value: s.id }))
				]}
				size="sm"
			/>
		</div>
		<div class="w-32">
			<Select
				value={selectedOutcome}
				onValueChange={(val) => {
					if (typeof val === 'string') selectedOutcome = val;
				}}
				options={[
					{ label: 'All outcomes', value: 'all' },
					{ label: 'Success', value: 'success' },
					{ label: 'Failed', value: 'failed' },
					{ label: 'Denied', value: 'denied' },
					{ label: 'Cancelled', value: 'cancelled' }
				]}
				size="sm"
			/>
		</div>
		<div class="w-32">
			<Select
				value={selectedSource}
				onValueChange={(val) => {
					if (typeof val === 'string') selectedSource = val;
				}}
				options={[
					{ label: 'All sources', value: 'all' },
					{ label: 'Web', value: 'web' },
					{ label: 'MCP', value: 'mcp' },
					{ label: 'CLI', value: 'cli' },
					{ label: 'API', value: 'api' },
					{ label: 'Webhook', value: 'webhook' },
					{ label: 'System', value: 'system' }
				]}
				size="sm"
			/>
		</div>
	</div>
	<div class="flex shrink-0 items-center gap-2">
		<Button variant="secondary" size="sm" onclick={handleRefresh} disabled={refreshing}>
			<ArrowClockwise size={13} class={refreshing ? 'animate-spin' : ''} />
			<span>{refreshing ? 'Refreshing...' : 'Refresh'}</span>
		</Button>
	</div>
</div>

{#if notAvailable}
	<Empty
		size="base"
		title="Audit endpoint unavailable"
		description="The audit trail endpoint is not available on this server yet."
	/>
{:else if error && items.length === 0}
	<Banner variant="error" size="sm">
		<div class="text-xs">
			<span class="font-medium">Failed to load audit log: </span>
			<span>{error}</span>
		</div>
	</Banner>
{:else}
	{#if error}
		<Banner variant="error" size="sm">
			<div class="text-xs">{error}</div>
		</Banner>
	{/if}
	<LayerCard class="overflow-hidden p-0">
		<div class="w-full overflow-x-auto md:overflow-x-visible">
			<Table class="w-full text-left">
				<TableHeader
					class="sticky top-0 z-20 border-b border-[var(--border)] bg-[var(--bg-table-header)]"
				>
					<TableRow>
						<TableHead
							class="px-3.5 py-2.5 text-[13px] font-semibold text-[var(--text-secondary)] normal-case"
						>
							Actor &amp; Credential
						</TableHead>
						<TableHead
							class="px-3 py-2.5 text-[13px] font-semibold text-[var(--text-secondary)] normal-case"
						>
							Action &amp; Outcome
						</TableHead>
						<TableHead
							class="px-3 py-2.5 text-[13px] font-semibold text-[var(--text-secondary)] normal-case"
						>
							Target
						</TableHead>
						<TableHead
							class="px-3.5 py-2.5 text-right text-[13px] font-semibold text-[var(--text-secondary)] normal-case"
						>
							Time
						</TableHead>
					</TableRow>
				</TableHeader>
				<TableBody class="divide-y divide-[var(--border-subtle)]">
					{#if loading && items.length === 0}
						<TableRow>
							<TableCell
								colspan={4}
								class="py-12 text-center text-[13px] text-[var(--text-tertiary)]"
							>
								Loading audit events...
							</TableCell>
						</TableRow>
					{:else if items.length === 0}
						<TableRow>
							<TableCell colspan={4} class="py-12 text-center">
								<div class="mx-auto flex max-w-md flex-col items-center gap-2 text-center">
									<p class="m-0 text-[13px] font-medium text-[var(--text-primary)]">
										No audit events found
									</p>
									<p class="m-0 text-xs leading-relaxed text-[var(--text-tertiary)]">
										No events match the current filters. Try clearing the search or selecting a
										different project, service, source, or outcome.
									</p>
								</div>
							</TableCell>
						</TableRow>
					{:else}
						{#each items as item, idx (item.id)}
							<TableRow
								onclick={() => (selected = item)}
								class="cursor-pointer {idx % 2 === 1
									? 'bg-[var(--bg-table-row-alt)] hover:bg-[var(--bg-table-row-hover)]'
									: 'bg-[var(--bg-table-row)] hover:bg-[var(--bg-table-row-hover)]'}"
							>
								<TableCell class="px-3.5 py-3 align-top">
									<div class="flex min-w-[200px] flex-col gap-0.5">
										<div class="flex flex-wrap items-center gap-1.5">
											<span class="text-[13px] font-medium text-[var(--text-primary)]">
												{actorPrimary(item)}
											</span>
											<Badge variant={sourceVariant(item)} size="sm">
												{sourceLabel(item)}
											</Badge>
											{#if item.tokenName}
												<Badge variant="outline" size="sm" class="font-mono text-[11px]">
													{item.tokenName}
												</Badge>
											{/if}
										</div>
										<span class="max-w-[280px] truncate text-[11.5px] text-[var(--text-tertiary)]">
											{[
												item.actorEmail && item.actorEmail !== actorPrimary(item)
													? item.actorEmail
													: '',
												item.ip || ''
											]
												.filter(Boolean)
												.join(' · ') || '—'}
										</span>
									</div>
								</TableCell>
								<TableCell class="min-w-[240px] px-3 py-3 align-top">
									<div class="flex flex-col gap-0.5">
										<div class="flex items-center gap-2">
											<span
												class="h-2 w-2 shrink-0 rounded-full {outcomeDotClass(
													item.outcome || item.status
												)}"
												title={item.outcome || item.status || 'success'}
											></span>
											<span class="font-mono text-[13px] font-medium text-[var(--text-primary)]">
												{item.action || '-'}
											</span>
										</div>
										{#if item.summary}
											<span class="max-w-[380px] truncate pl-4 text-xs text-[var(--text-tertiary)]">
												{item.summary}
											</span>
										{/if}
									</div>
								</TableCell>
								<TableCell class="px-3 py-3 align-top text-[13px] whitespace-nowrap">
									{#if linkedEntity(item)}
										<button
											type="button"
											onclick={(e) => {
												e.stopPropagation();
												openLinked(item);
											}}
											class="cursor-pointer border-0 bg-transparent p-0 text-left text-[13px] font-medium text-[var(--accent)] hover:underline"
										>
											{targetLabel(item)}
										</button>
									{:else}
										<span class="text-[var(--text-secondary)]">{targetLabel(item)}</span>
									{/if}
								</TableCell>
								<TableCell
									class="px-3.5 py-3 text-right align-top text-[13px] whitespace-nowrap text-[var(--text-tertiary)]"
									title={formatTime(item.createdAt)}
								>
									{timeAgo(item.createdAt)}
								</TableCell>
							</TableRow>
						{/each}
					{/if}
				</TableBody>
			</Table>
		</div>
		{#if items.length > 0}
			<div
				bind:this={sentinel}
				class="flex items-center justify-center py-4 text-xs text-[var(--text-tertiary)]"
			>
				{#if loadingMore}
					Loading more events...
				{:else if hasMore}
					Scroll to load more
				{:else}
					End of audit trail
				{/if}
			</div>
		{/if}
	</LayerCard>
{/if}

{#if selected}
	<div class="fixed inset-0 z-50 flex justify-end">
		<button
			type="button"
			aria-label="Close audit event detail"
			class="absolute inset-0 border-0 bg-black/50"
			onclick={() => (selected = null)}
		></button>
		<aside
			class="relative flex h-full w-full max-w-[480px] flex-col border-l border-[var(--border)] bg-[var(--bg-panel)] shadow-xl"
		>
			<div class="flex items-start justify-between gap-3 border-b border-[var(--border)] px-5 py-4">
				<div class="flex min-w-0 flex-col gap-1">
					<span class="font-mono text-sm font-semibold break-all text-[var(--text-primary)]">
						{selected.action}
					</span>
					<span class="text-xs text-[var(--text-tertiary)]">
						{formatTime(selected.createdAt)}
					</span>
				</div>
				<Button variant="ghost" size="sm" onclick={() => (selected = null)}>
					<X size={14} />
				</Button>
			</div>
			<div class="flex flex-1 flex-col gap-4 overflow-y-auto p-5 text-[13px]">
				<dl class="m-0 grid grid-cols-[120px_1fr] gap-x-3 gap-y-2">
					<dt class="text-[var(--text-tertiary)]">Actor</dt>
					<dd class="m-0 text-[var(--text-primary)]">
						{actorPrimary(selected)}
						{#if selected.actorEmail && selected.actorEmail !== actorPrimary(selected)}
							<span class="block text-xs text-[var(--text-tertiary)]">{selected.actorEmail}</span>
						{/if}
					</dd>
					<dt class="text-[var(--text-tertiary)]">Source</dt>
					<dd class="m-0 text-[var(--text-primary)]">
						{sourceLabel(selected)}
						{#if selected.clientLabel}
							<span class="block text-xs text-[var(--text-tertiary)]">{selected.clientLabel}</span>
						{/if}
					</dd>
					{#if selected.authMethod}
						<dt class="text-[var(--text-tertiary)]">Auth</dt>
						<dd class="m-0 text-[var(--text-primary)]">{selected.authMethod}</dd>
					{/if}
					{#if selected.tokenName || selected.tokenPrefix}
						<dt class="text-[var(--text-tertiary)]">Token</dt>
						<dd class="m-0 text-[var(--text-primary)]">
							{selected.tokenName || '-'}
							{#if selected.tokenPrefix}
								<span class="font-mono text-xs text-[var(--text-tertiary)]">
									({selected.tokenPrefix})
								</span>
							{/if}
							{#if selected.tokenPreset}
								<span class="block text-xs text-[var(--text-tertiary)]">
									preset {selected.tokenPreset}
								</span>
							{/if}
						</dd>
					{/if}
					<dt class="text-[var(--text-tertiary)]">Target</dt>
					<dd class="m-0 break-all text-[var(--text-primary)]">{targetLabel(selected)}</dd>
					<dt class="text-[var(--text-tertiary)]">Outcome</dt>
					<dd class="m-0">
						<Badge variant={activityStatusVariant(selected.outcome || selected.status)} size="sm">
							{selected.outcome || selected.status}
						</Badge>
					</dd>
					<dt class="text-[var(--text-tertiary)]">Source IP</dt>
					<dd class="m-0 font-mono text-xs text-[var(--text-primary)]">
						{selected.ip || '-'}
					</dd>
					{#if selected.requestId}
						<dt class="text-[var(--text-tertiary)]">Request ID</dt>
						<dd
							class="m-0 flex flex-wrap items-center gap-2 font-mono text-xs text-[var(--text-primary)]"
						>
							<span>{selected.requestId}</span>
							{#if onTraceRequest}
								<Button
									variant="secondary"
									size="sm"
									onclick={() => {
										const reqId = selected?.requestId;
										selected = null;
										if (reqId) onTraceRequest(reqId);
									}}
								>
									<TerminalWindow size={13} /> Trace in Console
								</Button>
							{/if}
						</dd>
					{/if}
					{#if selected.userAgent}
						<dt class="text-[var(--text-tertiary)]">User agent</dt>
						<dd class="m-0 text-xs break-all text-[var(--text-primary)]">
							{selected.userAgent}
						</dd>
					{/if}
					{#if selected.legacy}
						<dt class="text-[var(--text-tertiary)]">Record</dt>
						<dd class="m-0 text-xs text-[var(--text-secondary)]">Imported legacy event</dd>
					{/if}
				</dl>
				{#if selected.summary}
					<div class="flex flex-col gap-1">
						<span class="text-xs font-medium text-[var(--text-secondary)]">Summary</span>
						<p class="m-0 text-[var(--text-primary)]">{selected.summary}</p>
					</div>
				{/if}
				{#if selected.error}
					<div class="flex flex-col gap-1">
						<span class="text-xs font-medium text-[var(--status-red)]">Error</span>
						<pre
							class="m-0 overflow-x-auto rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-3 font-mono text-xs whitespace-pre-wrap text-[var(--text-primary)]">{selected.error}</pre>
					</div>
				{/if}
				{#if prettyDetail(selected)}
					<div class="flex flex-col gap-1">
						<span class="text-xs font-medium text-[var(--text-secondary)]">Detail</span>
						<pre
							class="m-0 overflow-x-auto rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-3 font-mono text-xs whitespace-pre-wrap text-[var(--text-primary)]">{prettyDetail(
								selected
							)}</pre>
					</div>
				{/if}
			</div>
		</aside>
	</div>
{/if}
