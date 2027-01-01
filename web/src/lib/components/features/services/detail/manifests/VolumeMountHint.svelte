<script lang="ts">
	import type { VolumeHintsSummary } from '$lib/parsers/volume-hints';
	import { Info, Warning, CaretDown } from 'phosphor-svelte';

	interface Props {
		hints: VolumeHintsSummary;
		showAlwaysInfoButton?: boolean;
	}

	let { hints, showAlwaysInfoButton = false }: Props = $props();

	let detailsOpen = $state(false);

	const hasRestricted = $derived(hints.restrictedPaths.length > 0);
	const hasSocket = $derived(hints.socketPaths.length > 0);
	const hasHostBind = $derived(hints.hostBindPaths.length > 0);
	const hasWarningOrNote = $derived(hasRestricted || hasSocket || hasHostBind);
</script>

{#if hasWarningOrNote || showAlwaysInfoButton}
	<div class="flex flex-col gap-2">
		{#if hasRestricted}
			<div
				class="flex flex-col gap-2 rounded-md border border-[var(--status-amber)]/50 bg-[var(--status-amber-muted)]/35 px-3 py-2 text-xs text-[var(--text-primary)]"
			>
				<div class="flex items-center justify-between gap-2">
					<div class="flex min-w-0 items-center gap-2">
						<Warning size={14} class="shrink-0 text-[var(--status-amber)]" />
						<span class="min-w-0 text-xs">
							Host path {hints.restrictedPaths[0]} is a system or sensitive path. Mounting it is allowed
							for trusted workloads; Podman may refuse it if the host path is unavailable or restricted.
						</span>
					</div>
					{@render detailsToggle()}
				</div>
				{#if detailsOpen}
					{@render guidelinesBody()}
				{/if}
			</div>
		{:else if hasSocket}
			<div
				class="flex flex-col gap-2 rounded-md border border-[var(--status-blue)]/50 bg-[var(--status-blue-muted)]/30 px-3 py-2 text-xs text-[var(--text-primary)]"
			>
				<div class="flex items-center justify-between gap-2">
					<div class="flex min-w-0 items-center gap-2">
						<Info size={14} class="shrink-0 text-[var(--status-blue)]" />
						<span class="min-w-0 text-xs">
							Runtime socket {hints.socketPaths[0]} grants this container access to the host Podman engine.
							Prefer a read-only filtered socket proxy; allowed for trusted workloads.
						</span>
					</div>
					{@render detailsToggle()}
				</div>
				{#if detailsOpen}
					{@render guidelinesBody()}
				{/if}
			</div>
		{:else if hasHostBind}
			<div
				class="flex flex-col gap-2 rounded-md border border-[var(--status-amber)]/50 bg-[var(--status-amber-muted)]/35 px-3 py-2 text-xs text-[var(--text-primary)]"
			>
				<div class="flex items-center justify-between gap-2">
					<div class="flex min-w-0 items-center gap-2">
						<Warning size={14} class="shrink-0 text-[var(--status-amber)]" />
						<span class="truncate">
							Host path {hints.hostBindPaths[0]} must already exist on the host before deploying.
						</span>
					</div>
					{@render detailsToggle()}
				</div>
				{#if detailsOpen}
					{@render guidelinesBody()}
				{/if}
			</div>
		{:else if showAlwaysInfoButton}
			<div class="flex flex-col gap-2">
				<button
					type="button"
					onclick={() => (detailsOpen = !detailsOpen)}
					aria-label="Volume mount guidelines"
					aria-expanded={detailsOpen}
					title="Volume mount guidelines"
					class="flex h-6 w-6 cursor-pointer items-center justify-center rounded border-0 bg-transparent text-[var(--text-tertiary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]"
				>
					<Info size={14} />
				</button>
				{#if detailsOpen}
					<div class="rounded-md border border-[var(--border)] bg-[var(--bg-panel)] p-3 text-xs">
						{@render guidelinesBody()}
					</div>
				{/if}
			</div>
		{/if}
	</div>
{/if}

{#snippet detailsToggle()}
	<button
		type="button"
		onclick={() => (detailsOpen = !detailsOpen)}
		aria-expanded={detailsOpen}
		class="inline-flex shrink-0 cursor-pointer items-center gap-1 rounded border-0 bg-transparent px-1.5 py-0.5 text-[11px] font-medium text-[var(--text-primary)] hover:bg-black/10"
	>
		<Info size={13} />
		<span>{detailsOpen ? 'Hide' : 'See more'}</span>
		<CaretDown
			size={11}
			class="transition-transform duration-150 {detailsOpen ? 'rotate-180' : ''}"
		/>
	</button>
{/snippet}

{#snippet guidelinesBody()}
	<div
		class="flex flex-col gap-1.5 border-t border-[var(--border-subtle)] pt-2 text-xs leading-relaxed text-[var(--text-secondary)]"
	>
		<div class="font-semibold text-[var(--text-primary)]">Volume mount guidelines</div>
		<p class="m-0">
			<strong class="font-medium text-[var(--text-primary)]">Automatic storage:</strong>
			Named volumes (such as app_data) and relative workspace paths (./data) are prepared automatically.
		</p>
		<p class="m-0">
			<strong class="font-medium text-[var(--text-primary)]">Host directories:</strong>
			Absolute paths like /mnt/media, /srv/apps, /opt/data, /data, or /home/&lt;user&gt; must already
			exist on the host—Podman will not auto-create them.
		</p>
		<p class="m-0">
			<strong class="font-medium text-[var(--text-primary)]">System paths:</strong>
			Paths such as /, /etc, /proc, /sys, /dev, /boot, /run, /var/run, and /root are allowed for trusted
			workloads, but expose sensitive host resources. Review before deploying.
		</p>
		<p class="m-0">
			<strong class="font-medium text-[var(--text-primary)]">Runtime sockets:</strong>
			Mounting docker.sock or podman.sock is allowed for trusted power users, but grants control over
			the host container engine—prefer a read-only filtered socket proxy.
		</p>
	</div>
{/snippet}
