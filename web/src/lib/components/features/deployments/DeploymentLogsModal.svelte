<script lang="ts">
	import type { Deployment } from '$lib/types';
	import { untrack } from 'svelte';
	import { Button } from '$lib/components/ui';
	import { SearchInput } from '$lib/components/ui';
	import { DeploymentPipelineStepper } from '$lib/components/features/deployments';
	import { LayerDialog, Badge, Switch } from 'kumo-svelte';
	import { api } from '$lib/api';
	import { createPoller } from '$lib/utils/poller';
	import { getDeploymentSteps, getDeploymentLogs } from '$lib/utils/deploymentLogs';
	import { copyToClipboard } from '$lib/utils/clipboard';
	import { collapseProgressLines, parseLogLine, extractDiagnostics } from '$lib/utils/logParser';
	import { dataStore } from '$lib/stores/data.svelte';
	import {
		Copy,
		Check,
		DownloadSimple,
		CaretDown,
		XCircle,
		Warning,
		CheckCircle,
		ArrowRight,
		Lightbulb,
		Info
	} from 'phosphor-svelte';

	interface Props {
		deployment: Deployment | null;
		open: boolean;
		onclose: () => void;
	}

	let { deployment, open = $bindable(false), onclose }: Props = $props();

	let searchQuery = $state('');
	let levelFilter = $state<'all' | 'error' | 'warn'>('all');
	let autoScroll = $state(true);
	let copiedLogs = $state(false);
	let logContainer = $state<HTMLDivElement | null>(null);

	let fetchedLogs = $state<string[]>([]);
	let isLogsLoading = $state(false);

	// In-memory ring bound for a live session: very long builds keep only the
	// newest MAX_LOG_LINES lines so streaming never grows without limit.
	const MAX_LOG_LINES = 5000;
	// Bounded tail of recently streamed lines; the only true duplicate source
	// in the SSE feed is an immediate re-delivery of one event.
	const STREAM_DEDUPE_TAIL = 50;

	let activeDep = $derived.by(() => {
		if (!deployment) return null;
		const fromStore = dataStore
			.getServiceDeployments(deployment.serviceId)
			.find((d) => d.id === deployment.id);
		return fromStore || deployment;
	});

	function sanitizeLogLine(raw: string): string {
		const trimmed = raw.trim();
		if (trimmed.startsWith('{') && trimmed.endsWith('}')) {
			try {
				const parsed = JSON.parse(trimmed);
				if (parsed && typeof parsed.line === 'string') {
					return parsed.line;
				}
			} catch {
				// plain text fallback
			}
		}
		return raw;
	}

	let steps = $derived(activeDep ? getDeploymentSteps(activeDep) : []);
	let completedSteps = $derived(steps.filter((s) => s.status === 'success').length);
	let showPipelineMobile = $state(false);
	let logs = $derived.by(() => {
		const source =
			fetchedLogs.length > 0
				? fetchedLogs
				: activeDep?.logs && activeDep.logs.length > 0
					? activeDep.logs
					: activeDep
						? getDeploymentLogs(activeDep)
						: [];
		return source.map(sanitizeLogLine);
	});

	let parsedLogs = $derived(collapseProgressLines(logs.map(parseLogLine)));

	let errorCount = $derived(parsedLogs.filter((l) => l.level === 'error').length);
	let warnCount = $derived(parsedLogs.filter((l) => l.level === 'warn').length);

	let diagnostics = $derived(
		activeDep ? extractDiagnostics(logs, activeDep.status === 'failed') : []
	);

	let filteredLogs = $derived.by(() => {
		const q = searchQuery.toLowerCase().trim();
		return parsedLogs.filter((entry) => {
			if (levelFilter === 'error' && entry.level !== 'error') return false;
			if (levelFilter === 'warn' && entry.level !== 'warn') return false;
			if (q && !entry.raw.toLowerCase().includes(q) && !entry.message.toLowerCase().includes(q)) {
				return false;
			}
			return true;
		});
	});

	// A content-keyed dedup against the stored log was wrong: the backend
	// streams plain text lines with no sequence ids and never replays lines on
	// reconnect (a fresh subscriber channel per connection, see
	// internal/services/log_manager.go Subscribe/PipeReader), so
	// identical lines are legitimate distinct events (health retries,
	// repeated build steps). The stream guard is therefore limited to an
	// immediate re-delivery of one SSE event via the bounded tail below —
	// O(1) membership checks, then the oldest entry evicts from the queue.
	let recentStreamed = new Set<string>();
	let recentStreamedQueue: string[] = [];

	let depId = $derived(deployment?.id ?? '');
	let isLive = $derived(activeDep?.status === 'building' || activeDep?.status === 'deploying');

	let now = $state(Date.now());
	$effect(() => {
		if (!open || !isLive) return;
		const timer = setInterval(() => {
			now = Date.now();
		}, 1000);
		return () => clearInterval(timer);
	});

	let liveDuration = $derived.by(() => {
		if (!activeDep) return '—';
		if (isLive && activeDep.startedAt) {
			const start = new Date(activeDep.startedAt).getTime();
			if (!isNaN(start) && start > 0) {
				const diff = Math.max(0, Math.floor((now - start) / 1000));
				const m = Math.floor(diff / 60);
				const s = diff % 60;
				return m > 0 ? `${m}m ${s}s` : `${s}s`;
			}
			return 'Running…';
		}
		return activeDep.duration || '—';
	});

	// Fingerprint of the last store write. Identical poll responses are skipped
	// so the store keeps stable identities and nothing downstream re-subscribes.
	let lastSyncedFingerprint = '';

	$effect(() => {
		const id = depId;
		if (!open || !id) {
			untrack(() => {
				if (fetchedLogs.length > 0) fetchedLogs = [];
			});
			return;
		}

		let isSubscribed = true;
		isLogsLoading = true;
		// Reset per effect run so a reopen always syncs.
		lastSyncedFingerprint = '';
		recentStreamed = new Set<string>();
		recentStreamedQueue = [];

		const syncStatus = async () => {
			try {
				const latest = await api.services.getDeployment(id);
				if (!latest || !isSubscribed) return null;
				const fingerprint = JSON.stringify(latest);
				if (fingerprint !== lastSyncedFingerprint) {
					lastSyncedFingerprint = fingerprint;
					dataStore.upsertDeployment(latest);
				}
				return latest;
			} catch (_) {
				return null;
			}
		};

		// Read the stored log file from the server.
		const loadStoredLogs = () =>
			api.services.deploymentLogs(id).then((res) => {
				if (!isSubscribed || !res?.logs) return false;
				// Stored lines load as-is; they must NOT seed the stream guard,
				// or identical later SSE lines would be silently dropped.
				fetchedLogs = res.logs
					.split('\n')
					.map(sanitizeLogLine)
					.filter((line: string) => line.length > 0);
				return true;
			});

		loadStoredLogs()
			.then(() => syncStatus())
			.catch((err) => {
				console.warn('Could not load stored deployment logs:', err);
			})
			.finally(() => {
				if (isSubscribed) isLogsLoading = false;
			});

		if (isLive) {
			// Poll and stream only while the build is in flight. The effect keys on
			// depId + isLive, so per-tick progress updates never rebuild either.
			// createPoller latches ticks so a slow sync can never overlap itself.
			const statusPoller = createPoller(1200, async () => {
				const latest = await syncStatus();
				if (latest && isSubscribed && (latest.status === 'success' || latest.status === 'failed')) {
					statusPoller.stop();
				}
			});
			statusPoller.start();

			// If active building/deploying, subscribe to SSE stream via centralized API
			let unsubscribeStream: (() => void) | null = null;
			try {
				unsubscribeStream = api.services.streamDeploymentLogs(
					id,
					(raw) => {
						if (!isSubscribed) return;
						const clean = sanitizeLogLine(raw);
						// Only an immediate re-delivery of the same streamed line is
						// suppressed; identical repeats further apart still render.
						if (recentStreamed.has(clean)) return;
						recentStreamed.add(clean);
						recentStreamedQueue.push(clean);
						if (recentStreamedQueue.length > STREAM_DEDUPE_TAIL) {
							const evicted = recentStreamedQueue.shift() as string;
							recentStreamed.delete(evicted);
						}
						// Ring bound: keep the newest MAX_LOG_LINES lines in memory.
						fetchedLogs =
							fetchedLogs.length + 1 > MAX_LOG_LINES
								? [...fetchedLogs.slice(-(MAX_LOG_LINES - 1)), clean]
								: [...fetchedLogs, clean];
					},
					() => {
						unsubscribeStream?.();
						// A dropped stream must not end live log updates: recover from
						// the stored log file when nothing was streamed yet, and the
						// status poller keeps converging the rest.
						if (fetchedLogs.length === 0) {
							loadStoredLogs().catch(() => {});
						}
						syncStatus();
					}
				);
			} catch (e) {
				console.warn('SSE stream error:', e);
			}

			return () => {
				isSubscribed = false;
				statusPoller.stop();
				unsubscribeStream?.();
			};
		}

		return () => {
			isSubscribed = false;
		};
	});

	$effect(() => {
		if (open && autoScroll && logContainer) {
			requestAnimationFrame(() => {
				if (logContainer) {
					logContainer.scrollTop = logContainer.scrollHeight;
				}
			});
		}
	});

	async function copyAllLogs() {
		if (!logs.length) return;
		const ok = await copyToClipboard(logs.join('\n'));
		if (!ok) {
			console.error('Failed to copy logs');
			return;
		}
		copiedLogs = true;
		setTimeout(() => {
			copiedLogs = false;
		}, 1800);
	}

	function downloadLogFile() {
		if (!activeDep || !logs.length) return;
		const blob = new Blob([logs.join('\n')], { type: 'text/plain;charset=utf-8' });
		const url = URL.createObjectURL(blob);
		const a = document.createElement('a');
		a.href = url;
		a.download = `gopod-deployment-${activeDep.id}-${activeDep.number}.log`;
		document.body.appendChild(a);
		a.click();
		document.body.removeChild(a);
		URL.revokeObjectURL(url);
	}
</script>

{#if open && activeDep}
	<LayerDialog.Root
		open={true}
		onOpenChange={(isOpen) => {
			if (!isOpen) onclose();
		}}
	>
		<LayerDialog.Content
			size="xl"
			class="inset-0! flex h-dvh! max-h-dvh! min-h-0! w-full! max-w-none! flex-col overflow-hidden rounded-none! p-0! sm:inset-auto! sm:h-[88vh]! sm:max-h-[920px]! sm:min-h-[560px]! sm:w-[92vw]! sm:max-w-6xl! sm:rounded-xl! sm:p-1.5! [&>div]:h-full [&>div]:min-h-0 [&>div]:flex-1 [&>div]:rounded-none sm:[&>div]:rounded-lg [&>div>[aria-hidden]]:hidden"
		>
			{#if activeDep}
				<!-- Top Modal Header (Padding-right reserved for Kumo's close X button) -->
				<div
					class="flex shrink-0 items-center justify-between border-b border-kumo-hairline bg-kumo-base px-4 py-3 pr-16 sm:px-5 sm:py-3.5 sm:pr-20"
				>
					<div class="flex min-w-0 items-center gap-2 sm:gap-3">
						<div class="flex items-center gap-1.5 sm:gap-2">
							<span class="font-mono text-sm font-semibold text-kumo-default">
								#{activeDep.number}
							</span>
							<Badge
								variant={activeDep.status === 'success' ||
								activeDep.status === 'running' ||
								activeDep.status === 'healthy'
									? 'success'
									: activeDep.status === 'failed'
										? 'error'
										: activeDep.status === 'building' || activeDep.status === 'deploying'
											? 'warning'
											: 'neutral'}
								appearance="dot"
							>
								{activeDep.status === 'success' ||
								activeDep.status === 'running' ||
								activeDep.status === 'healthy'
									? 'Success'
									: activeDep.status === 'building' || activeDep.status === 'deploying'
										? 'Building'
										: activeDep.status === 'failed'
											? 'Failed'
											: activeDep.status}
							</Badge>
						</div>

						<span class="hidden text-kumo-hairline sm:inline">•</span>

						<div class="flex min-w-0 items-center gap-1.5 sm:gap-2">
							<span
								class="max-w-[130px] truncate text-xs font-medium text-kumo-default sm:max-w-[320px] sm:text-sm"
								title={activeDep.commitMessage}
							>
								{activeDep.commitMessage}
							</span>
							{#if activeDep.commit && activeDep.commit !== '—'}
								<span
									class="rounded bg-kumo-recessed px-1.5 py-0.5 font-mono text-[11px] text-kumo-subtle ring ring-kumo-hairline/60 sm:text-xs"
								>
									{activeDep.commit.substring(0, 7)}
								</span>
							{/if}
						</div>
					</div>

					<div
						class="mr-2 hidden shrink-0 items-center gap-2 text-xs text-kumo-subtle tabular-nums sm:flex"
					>
						<span>Duration: {liveDuration}</span>
					</div>
				</div>

				<!-- Minimalist Pipeline Stages Stepper (Collapsible on mobile) -->
				<div class="shrink-0 border-b border-kumo-hairline bg-kumo-base px-4 py-2 sm:px-5 sm:py-3">
					<div class="flex flex-col gap-1.5">
						<button
							type="button"
							class="flex w-full cursor-pointer items-center justify-between text-left sm:cursor-default"
							onclick={() => (showPipelineMobile = !showPipelineMobile)}
						>
							<div class="flex items-center gap-1.5">
								<span class="text-xs font-medium text-kumo-subtle">Pipeline stages</span>
								<span class="text-[11px] text-kumo-subtle/80 sm:hidden">
									({completedSteps}/{steps.length} completed)
								</span>
								<CaretDown
									size={12}
									class="text-kumo-subtle transition-transform sm:hidden {showPipelineMobile
										? 'rotate-180'
										: ''}"
								/>
							</div>
							<span class="font-mono text-xs text-kumo-subtle tabular-nums sm:hidden">
								Duration: {liveDuration}
							</span>
						</button>
						<div class="{showPipelineMobile ? 'block' : 'hidden sm:block'} pt-1 sm:pt-0">
							<DeploymentPipelineStepper {steps} />
						</div>
					</div>
				</div>

				<!-- Terminal Logs Toolbar -->
				<div
					class="flex shrink-0 flex-col gap-2 border-b border-kumo-hairline bg-kumo-base px-4 py-2 sm:flex-row sm:flex-nowrap sm:items-center sm:gap-2.5 sm:px-5"
				>
					<!-- Search Filter -->
					<div class="min-w-0 flex-1">
						<SearchInput
							bind:value={searchQuery}
							placeholder="Search deployment logs…"
							class="w-full text-xs"
						/>
					</div>

					<!-- Level Filter Chips -->
					<div
						class="flex shrink-0 items-center self-start rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-surface)] p-0.5 text-[11px] sm:self-auto"
					>
						<button
							type="button"
							onclick={() => (levelFilter = 'all')}
							class="cursor-pointer rounded px-2 py-1 leading-none font-medium whitespace-nowrap transition-colors {levelFilter ===
							'all'
								? 'bg-[var(--bg-panel)] text-[var(--text-primary)] shadow-xs'
								: 'text-[var(--text-tertiary)] hover:text-[var(--text-secondary)]'}"
						>
							All
						</button>
						<button
							type="button"
							onclick={() => (levelFilter = 'error')}
							class="cursor-pointer rounded px-2 py-1 leading-none font-medium whitespace-nowrap transition-colors {levelFilter ===
							'error'
								? 'bg-[var(--status-red-muted)] text-[var(--status-red)]'
								: 'text-[var(--text-tertiary)] hover:text-[var(--text-secondary)]'}"
						>
							Errors{errorCount > 0 ? ` (${errorCount})` : ''}
						</button>
						<button
							type="button"
							onclick={() => (levelFilter = 'warn')}
							class="cursor-pointer rounded px-2 py-1 leading-none font-medium whitespace-nowrap transition-colors {levelFilter ===
							'warn'
								? 'bg-[var(--status-amber-muted)] text-[var(--status-amber)]'
								: 'text-[var(--text-tertiary)] hover:text-[var(--text-secondary)]'}"
						>
							Warnings{warnCount > 0 ? ` (${warnCount})` : ''}
						</button>
					</div>

					<div class="hidden h-4 w-px shrink-0 bg-kumo-hairline sm:block"></div>

					<!-- Actions: AutoScroll, Copy, Download -->
					<div class="flex shrink-0 items-center justify-between gap-2 sm:justify-end sm:gap-2">
						<Switch size="sm" bind:checked={autoScroll} label="Auto-scroll" />

						<div class="h-3.5 w-px bg-kumo-hairline"></div>

						<div class="flex items-center gap-1">
							<Button
								variant="ghost"
								size="sm"
								onclick={copyAllLogs}
								class="h-7 px-2 text-xs whitespace-nowrap text-kumo-default"
								aria-label={copiedLogs ? 'Copied' : 'Copy logs'}
							>
								{#if copiedLogs}
									<Check size={13} class="text-kumo-success" />
									<span class="font-medium text-kumo-success">Copied</span>
								{:else}
									<Copy size={13} />
									<span class="xs:inline hidden sm:inline">Copy logs</span>
								{/if}
							</Button>

							<Button
								variant="ghost"
								size="sm"
								onclick={downloadLogFile}
								class="h-7 px-2 text-xs whitespace-nowrap text-kumo-default"
								aria-label="Download logs"
							>
								<DownloadSimple size={13} />
								<span class="xs:inline hidden sm:inline">Download</span>
							</Button>
						</div>
					</div>
				</div>

				<!-- Troubleshooting Diagnostics Banner (Failed deployments only) -->
				{#if activeDep.status === 'failed' && diagnostics.length > 0}
					<div
						class="shrink-0 border-b border-[var(--border)] bg-[var(--bg-surface)] px-4 py-2.5 sm:px-5"
					>
						<div class="flex flex-col gap-2">
							{#each diagnostics as diag (diag.title + diag.summary)}
								<div
									class="flex items-start gap-2.5 rounded-[var(--radius-sm)] border border-[var(--status-amber)]/30 bg-[var(--status-amber-muted)] px-3 py-2 text-xs"
								>
									<Lightbulb
										size={15}
										weight="duotone"
										class="mt-0.5 shrink-0 text-[var(--status-amber)]"
									/>
									<div class="flex min-w-0 flex-1 flex-col gap-0.5">
										<span class="font-semibold text-[var(--text-primary)]">
											<span class="text-[var(--status-amber)]">Troubleshooting Tip ·</span>
											{' '}{diag.title}
										</span>
										<span class="leading-relaxed text-[var(--text-secondary)]">
											{diag.summary}{#if diag.action}{' '}{diag.action}{/if}
										</span>
									</div>
								</div>
							{/each}
						</div>
					</div>
				{/if}

				<!-- Terminal Logs Canvas -->
				<div
					bind:this={logContainer}
					class="min-h-0 flex-1 overflow-x-auto overflow-y-auto bg-[var(--bg-terminal)] p-3 font-[var(--font-mono)] text-xs leading-5 select-text selection:bg-[var(--accent)]/30 sm:p-4 sm:text-[12.5px]"
				>
					{#if filteredLogs.length === 0}
						<div class="py-14 text-center font-sans text-sm text-kumo-subtle">
							{#if searchQuery.trim()}
								No log lines matching "{searchQuery}".
							{:else if levelFilter !== 'all'}
								No {levelFilter === 'error' ? 'error' : 'warning'} log lines in this deployment.
							{:else}
								No log lines captured yet.
							{/if}
						</div>
					{:else}
						<div class="flex flex-col">
							{#each filteredLogs as entry, idx}
								{@const rowTint =
									entry.level === 'error'
										? 'bg-[var(--status-red-muted)]/40 hover:bg-[var(--status-red-muted)]/60'
										: entry.level === 'warn'
											? 'bg-[var(--status-amber-muted)]/35 hover:bg-[var(--status-amber-muted)]/55'
											: entry.level === 'hint'
												? 'bg-[var(--accent-muted)]/40 hover:bg-[var(--accent-muted)]/60'
												: 'hover:bg-[var(--bg-hover)]/40'}
								{@const textColor =
									entry.level === 'error'
										? 'text-[var(--status-red)]'
										: entry.level === 'warn'
											? 'text-[var(--status-amber)]'
											: entry.level === 'ok'
												? 'text-[var(--status-green)]'
												: entry.level === 'step'
													? 'text-[var(--accent-text)]'
													: entry.level === 'hint'
														? 'text-[var(--text-primary)]'
														: 'text-[var(--text-secondary)]'}
								<div
									class="group flex items-start gap-2 rounded px-1.5 py-0.5 transition-colors {rowTint}"
								>
									<span
										class="h-5 min-w-[28px] shrink-0 text-right text-[11px] leading-5 text-[var(--text-muted)] tabular-nums select-none group-hover:text-[var(--text-tertiary)] sm:min-w-[32px]"
									>
										{idx + 1}
									</span>
									{#if entry.timestamp}
										<span
											class="h-5 shrink-0 text-[11px] leading-5 text-[var(--text-muted)] tabular-nums select-none"
										>
											{entry.timestamp}
										</span>
									{/if}
									<span
										class="flex h-5 w-4 shrink-0 items-center justify-center"
										aria-hidden="true"
									>
										{#if entry.level === 'error'}
											<XCircle size={13} weight="fill" class="text-[var(--status-red)]" />
										{:else if entry.level === 'warn'}
											<Warning size={13} weight="fill" class="text-[var(--status-amber)]" />
										{:else if entry.level === 'ok'}
											<CheckCircle size={13} weight="fill" class="text-[var(--status-green)]" />
										{:else if entry.level === 'step'}
											<ArrowRight size={13} weight="bold" class="text-[var(--accent-text)]" />
										{:else if entry.level === 'hint'}
											<Lightbulb size={13} weight="fill" class="text-[var(--status-amber)]" />
										{:else}
											<Info size={13} class="text-[var(--text-muted)]" />
										{/if}
									</span>
									<span class="min-w-0 flex-1 leading-5 break-words whitespace-pre-wrap {textColor}">
										{entry.message}
									</span>
								</div>
							{/each}
						</div>
					{/if}
				</div>

				<!-- Modal Footer -->
				<div
					class="flex shrink-0 items-center justify-between border-t border-kumo-hairline bg-kumo-base px-4 py-2 text-xs text-kumo-subtle sm:px-5 sm:py-2.5"
				>
					<div class="flex min-w-0 items-center gap-2">
						<span
							class="size-1.5 shrink-0 rounded-full {activeDep.status === 'running' ||
							activeDep.status === 'healthy' ||
							activeDep.status === 'success'
								? 'bg-kumo-success'
								: activeDep.status === 'failed'
									? 'bg-kumo-danger'
									: 'bg-[var(--accent)]'}"
						></span>
						<span class="truncate">
							{activeDep.status === 'building' || activeDep.status === 'deploying'
								? 'Streaming live'
								: 'Completed'} • {logs.length} lines captured
						</span>
					</div>

					<Button variant="secondary" size="sm" onclick={onclose}>Close</Button>
				</div>
			{/if}
		</LayerDialog.Content>
	</LayerDialog.Root>
{/if}
