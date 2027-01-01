<script lang="ts">
	import { cn } from '$lib/utils/cn';
	import { goto } from '$app/navigation';
	import { Button } from '$lib/components/ui';
	import { formatTimeAgo, pluralize } from '$lib/utils/format';
	import type { Deployment } from '$lib/types';

	interface Props {
		failed: Deployment[];
		/** Container names whose engine reports (unhealthy). */
		unhealthy: string[];
		/** Container names the engine reports as restarting. */
		restarting: string[];
		class?: string;
	}

	let { failed, unhealthy, restarting, class: className = '' }: Props = $props();
	let dismissedFailedSig = $state<string | null>(null);

	let failedSig = $derived(failed.map((d) => d.id).join(','));
	let visibleFailed = $derived(failedSig && dismissedFailedSig === failedSig ? [] : failed);
	let totalIssues = $derived(visibleFailed.length + unhealthy.length + restarting.length);

	/** Attachment list that names at most three and elides the rest. */
	function names(names: string[]): string {
		return names.length <= 3
			? names.join(', ')
			: `${names.slice(0, 3).join(', ')} + ${names.length - 3} more`;
	}

	function failedLabel(): string {
		if (failed.length === 1) {
			const d = failed[0];
			return `${d.serviceName || d.projectName || 'Service'} deployment failed`;
		}
		return `${failed.length} deployments failed`;
	}

	function failedDetail(): string {
		if (failed.length === 1) {
			const d = failed[0];
			// Live-derives so a long-open dashboard does not freeze the "when"
			// on the value stamped at fetch time.
			const when = d.startedAt ? formatTimeAgo(d.startedAt) : d.timeAgo || '';
			return (
				[when, d.version || d.commitHash?.slice(0, 7)].filter(Boolean).join(' · ') ||
				'Open it for build logs'
			);
		}
		return names(failed.map((d) => d.serviceName || d.projectName || d.serviceId));
	}

	// Single failure lands straight on its service; many failures fall back to
	// the plain deployments list so the user keeps the overview.
	function failedAction() {
		if (failed.length === 1 && failed[0]?.projectId && failed[0]?.serviceId) {
			const d = failed[0];
			goto(`/projects/${d.projectId}/services/${d.serviceId}`);
			return;
		}
		goto('/deployments');
	}
</script>

{#if totalIssues > 0}
	<section class={cn('flex flex-col gap-2', className)} aria-labelledby="needs-attention-title">
		<div class="mb-1 flex items-center justify-between gap-4">
			<h2 id="needs-attention-title" class="m-0 text-base font-semibold text-[var(--text-primary)]">
				Needs attention
			</h2>
			<span class="text-[13px] whitespace-nowrap text-[var(--text-tertiary)]">
				{totalIssues}
				{pluralize(totalIssues, 'issue')}
			</span>
		</div>

		{#if visibleFailed.length > 0}
			<div
				class="flex flex-col gap-3 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--status-red-muted)] p-3.5 sm:flex-row sm:items-center sm:justify-between"
			>
				<div class="min-w-0 flex-1">
					<div class="text-[13px] leading-snug font-semibold text-[var(--status-red)]">
						{failedLabel()}
					</div>
					<div class="mt-1 text-xs leading-relaxed text-[var(--text-secondary)]">
						{failedDetail()}
					</div>
				</div>
				<div class="flex flex-wrap items-center gap-2 sm:shrink-0">
					<Button variant="primary" size="sm" class="min-h-[28px]" onclick={failedAction}>
						View deployment
					</Button>
					<Button
						variant="secondary"
						size="sm"
						class="min-h-[28px]"
						onclick={() => (dismissedFailedSig = failedSig)}
					>
						Dismiss
					</Button>
				</div>
			</div>
		{/if}

		{#if unhealthy.length > 0}
			<div
				class="flex flex-col gap-3 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--status-red-muted)] p-3.5 sm:flex-row sm:items-center sm:justify-between"
			>
				<div class="min-w-0 flex-1">
					<div class="text-[13px] leading-snug font-semibold text-[var(--status-red)]">
						{pluralize(unhealthy.length, 'container', 'containers')} unhealthy
					</div>
					<div class="mt-1 text-xs leading-relaxed text-[var(--text-secondary)]">
						{names(unhealthy)}
					</div>
				</div>
				<div class="flex flex-wrap items-center gap-2 sm:shrink-0">
					<Button
						variant="primary"
						size="sm"
						class="min-h-[28px]"
						onclick={() => goto('/runtime/containers')}
					>
						Inspect containers
					</Button>
				</div>
			</div>
		{/if}

		{#if restarting.length > 0}
			<div
				class="flex flex-col gap-3 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--status-amber-muted)] p-3.5 sm:flex-row sm:items-center sm:justify-between"
			>
				<div class="min-w-0 flex-1">
					<div class="text-[13px] leading-snug font-semibold text-[var(--status-amber)]">
						{pluralize(restarting.length, 'container', 'containers')} restarting
					</div>
					<div class="mt-1 text-xs leading-relaxed text-[var(--text-secondary)]">
						{names(restarting)}
					</div>
				</div>
				<div class="flex flex-wrap items-center gap-2 sm:shrink-0">
					<Button
						variant="secondary"
						size="sm"
						class="min-h-[28px]"
						onclick={() => goto('/runtime/containers')}
					>
						Inspect containers
					</Button>
				</div>
			</div>
		{/if}
	</section>
{/if}
