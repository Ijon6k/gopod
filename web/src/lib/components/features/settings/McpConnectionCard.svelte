<script lang="ts">
	import { onMount } from 'svelte';
	import { Warning, PlugsConnected } from 'phosphor-svelte';
	import { tokensApi, type ToolCountsResponse } from '$lib/api/tokens';
	import { Badge, Banner, CopyButton, SectionCard } from '$lib/components/ui';

	interface Props {
		origin: string;
	}

	let { origin }: Props = $props();

	let mcpClientTab = $state<'claude' | 'cursor' | 'antigravity'>('claude');
	let toolCounts = $state<ToolCountsResponse | null>(null);

	onMount(() => {
		tokensApi
			.toolCounts()
			.then((counts) => (toolCounts = counts))
			.catch(() => {
				// Counts are cosmetic; keep the card usable if the endpoint is unavailable.
			});
	});

	const mcpEndpoint = $derived(`${origin}/api/mcp`);
	const isInsecureRemoteHttp = $derived.by(() => {
		if (typeof window === 'undefined') return false;
		const proto = window.location.protocol;
		const host = window.location.hostname;
		const isLocal = host === 'localhost' || host === '127.0.0.1' || host === '::1';
		return proto === 'http:' && !isLocal;
	});

	const mcpSnippet = $derived.by(() => {
		const tokenPlaceholder = 'gp_YOUR_SCOPED_TOKEN';
		if (mcpClientTab === 'claude') {
			return JSON.stringify(
				{
					mcpServers: {
						gopod: {
							type: 'http',
							url: mcpEndpoint,
							headers: {
								Authorization: `Bearer ${tokenPlaceholder}`
							}
						}
					}
				},
				null,
				2
			);
		}
		if (mcpClientTab === 'cursor') {
			return JSON.stringify(
				{
					mcpServers: {
						gopod: {
							url: mcpEndpoint,
							headers: {
								Authorization: `Bearer ${tokenPlaceholder}`
							}
						}
					}
				},
				null,
				2
			);
		}
		return JSON.stringify(
			{
				mcpServers: {
					gopod: {
						serverUrl: mcpEndpoint,
						headers: {
							Authorization: `Bearer ${tokenPlaceholder}`
						}
					}
				}
			},
			null,
			2
		);
	});

	const presetSummary = $derived.by(() => {
		const obs = toolCounts?.presets.observer;
		const op = toolCounts?.presets.operator;
		const sys = toolCounts?.presets.sysadmin;
		const reveal = toolCounts?.presets.sysadminWithSecretReveal;
		const reloading = 'Loading tools…';
		return [
			{
				preset: 'Observer',
				count: obs ? `${obs.enabled} read-only tools` : reloading,
				desc: 'List projects, services, deployments, domains, runtime inventory, redacted logs, metrics, credentials metadata, audit logs, and service diagnostics.'
			},
			{
				preset: 'Operator',
				count: op ? `${op.enabled} tools` : reloading,
				desc: 'Observer plus deploy/start/stop/restart/rollback, env updates, quadlet/pod lifecycle, domain routing, runtime control, backups, notification tests, and GC. No project/service delete, secret reveal, or container exec.'
			},
			{
				preset: 'Sysadmin',
				count: sys
					? `${sys.enabled} tools${reveal && reveal.enabled > sys.enabled ? ` (${reveal.enabled} with Secret Reveal)` : ''}`
					: reloading,
				desc: `Full management including project/service creation and deletion. Secret reveal and container exec stay OFF by default until enabled explicitly in Custom permissions.`
			}
		];
	});
</script>

<SectionCard
	title="MCP Connection"
	description="Connect AI assistants and IDE agents to GOPOD over Streamable HTTP using any scoped Bearer token."
>
	<div class="flex flex-col gap-5">
		{#if isInsecureRemoteHttp}
			<Banner variant="alert" size="sm">
				<div class="flex items-start gap-2">
					<Warning size={16} class="mt-0.5 shrink-0" />
					<span class="text-[13px] leading-relaxed">
						This instance is currently accessed over plain HTTP on a non-localhost address. Bearer
						tokens are sent in clear text over HTTP—place GOPOD behind HTTPS (Caddy automatic TLS,
						Cloudflare Tunnel, or Tailscale) before connecting remote MCP clients.
					</span>
				</div>
			</Banner>
		{/if}

		<div class="flex flex-col gap-2">
			<span class="text-xs font-medium text-[var(--text-secondary)]">MCP Endpoint URL</span>
			<div
				class="flex items-center justify-between gap-3 rounded-lg border border-[var(--border)] bg-[var(--bg-panel)] px-3 py-2"
			>
				<code class="truncate font-mono text-[13px] text-[var(--text-primary)]">{mcpEndpoint}</code>
				<CopyButton text={mcpEndpoint} variant="chip" label="Copy URL" />
			</div>
		</div>

		<div class="flex flex-col gap-2">
			<div class="flex flex-wrap items-center justify-between gap-2">
				<div class="flex items-center gap-1.5">
					<PlugsConnected size={15} class="text-[var(--text-secondary)]" />
					<span class="text-xs font-medium text-[var(--text-secondary)]">Client Configuration</span>
				</div>
				<div
					class="flex items-center gap-1 rounded-md border border-[var(--border)] bg-[var(--bg-panel)] p-0.5"
				>
					{#each [{ id: 'claude', label: 'Claude Code' }, { id: 'cursor', label: 'Cursor' }, { id: 'antigravity', label: 'Antigravity' }] as client (client.id)}
						<button
							type="button"
							class="min-h-[28px] rounded px-2.5 text-xs font-medium transition-colors {mcpClientTab ===
							client.id
								? 'bg-[var(--bg-surface)] text-[var(--text-primary)]'
								: 'text-[var(--text-tertiary)] hover:text-[var(--text-primary)]'}"
							onclick={() => (mcpClientTab = client.id as 'claude' | 'cursor' | 'antigravity')}
						>
							{client.label}
						</button>
					{/each}
				</div>
			</div>
			<div class="relative rounded-lg border border-[var(--border)] bg-[var(--bg-panel)] p-3">
				<div class="absolute top-2 right-2">
					<CopyButton text={mcpSnippet} variant="chip" label="Copy JSON" />
				</div>
				<pre
					class="overflow-x-auto pr-24 font-mono text-[12px] leading-relaxed text-[var(--text-primary)]">{mcpSnippet}</pre>
			</div>
		</div>

		<div class="grid gap-3 md:grid-cols-3">
			{#each presetSummary as item (item.preset)}
				<div
					class="flex flex-col gap-1 rounded-lg border border-[var(--border)] bg-[var(--bg-panel)] p-3"
				>
					<div class="flex items-center justify-between gap-2">
						<span class="text-[13px] font-medium text-[var(--text-primary)]">{item.preset}</span>
						<Badge variant="secondary">{item.count}</Badge>
					</div>
					<p class="text-xs leading-relaxed text-[var(--text-tertiary)]">{item.desc}</p>
				</div>
			{/each}
		</div>
	</div>
</SectionCard>
