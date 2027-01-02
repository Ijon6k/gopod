<script lang="ts">
	import { CopyButton } from '$lib/components/ui';
	import type { Domain, Server } from '$lib/types';
	import {
		LayerCard,
		Badge,
		Table,
		TableHeader,
		TableHead,
		TableBody,
		TableRow,
		TableCell,
		useKumoToastManager
	} from 'kumo-svelte';
	import { errorToastOptions } from '$lib/utils/toast';
	import { getDomainUrl as buildDomainUrl } from '$lib/utils/domain';
	import {
		Globe,
		Lock,
		LockOpen,
		CheckCircle,
		CloudCheck,
		Warning,
		ArrowSquareOut,
		PencilSimple,
		Trash,
		Copy,
		Check,
		ArrowsClockwise
	} from 'phosphor-svelte';
	import { dataStore, projects, services } from '$lib/data';

	interface Props {
		server: Server;
		caddyHttpPort: number;
		caddyHttpsPort: number;
		onEditDomain: (domain: Domain) => void;
		onDeleteDomain: (id: string) => void;
	}

	let { server, caddyHttpPort, caddyHttpsPort, onEditDomain, onDeleteDomain }: Props = $props();

	const toast = useKumoToastManager();
	let revalidatingIds = $state<Set<string>>(new Set());

	let projectNameById = $derived(new Map(projects.map((p) => [p.id, p.name])));
	let serviceNameById = $derived(new Map(services.map((s) => [s.id, s.name])));

	function resolveServiceName(d: Domain): string {
		return d.serviceName?.trim() || serviceNameById.get(d.serviceId) || '';
	}

	function resolveProjectName(d: Domain): string {
		return d.projectName?.trim() || projectNameById.get(d.projectId) || d.projectId;
	}

	function getDomainUrl(d: Domain): string {
		return buildDomainUrl(d, caddyHttpPort, caddyHttpsPort, true);
	}

	async function handleRevalidate(domainId: string) {
		const next = new Set(revalidatingIds);
		next.add(domainId);
		revalidatingIds = next;
		try {
			const updated = await dataStore.revalidateDomain(domainId);
			const isLoopback =
				updated.hostname.endsWith('.localhost') ||
				updated.hostname.endsWith('.local') ||
				updated.hostname.includes('127.0.0.1') ||
				updated.hostname === 'localhost';
			toast.add({
				title: 'DNS Verified',
				description:
					updated.dnsCheck?.message ||
					(isLoopback
						? `${updated.hostname} verified as local loopback.`
						: updated.behindCloudflare
							? `${updated.hostname} is behind Cloudflare proxy.`
							: updated.dnsStatus === 'valid'
								? `${updated.hostname} DNS record verified.`
								: `${updated.hostname} DNS record not pointing to this server yet.`),
				variant: updated.dnsStatus === 'valid' || isLoopback ? 'success' : 'warning'
			});
		} catch (err: any) {
			toast.add(
				errorToastOptions('Verification Failed', err?.message || 'Failed to revalidate DNS record.')
			);
		} finally {
			const done = new Set(revalidatingIds);
			done.delete(domainId);
			revalidatingIds = done;
		}
	}
</script>

<div class="flex flex-col gap-4">
	<!-- DNS Configuration Banner -->
	<div
		class="flex flex-col justify-between gap-3 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-shell)] p-4 sm:flex-row sm:items-center"
	>
		<div class="flex items-start gap-3">
			<div
				class="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-[var(--accent-muted)] text-[var(--accent)]"
			>
				<Globe size={18} />
			</div>
			<div class="flex flex-col gap-0.5">
				<span class="text-xs font-semibold text-[var(--text-primary)]">
					{server.ipIsPublic ? 'Server Public IP for DNS Records' : 'Host / Container Network IP'}
				</span>
				<span class="text-xs leading-relaxed text-[var(--text-tertiary)]">
					{#if server.ipIsPublic}
						Create an <strong class="text-[var(--text-secondary)]">A record</strong> in your DNS registrar
						pointing to this server IP (or proxy through Cloudflare). Caddy provisions Let's Encrypt automatically.
					{:else}
						Auto-detected a private container/interface IP. Point public DNS A records to your host
						VPS public IP (or set <span class="font-medium text-[var(--text-secondary)]">
							PUBLIC_IP
						</span>).
					{/if}
				</span>
			</div>
		</div>

		<div
			class="flex shrink-0 items-center gap-2 self-start rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-panel)] px-3 py-1.5 sm:self-auto"
		>
			<span class="text-xs font-medium text-[var(--text-primary)] tabular-nums">{server.ip}</span>
			<CopyButton
				text={server.ip}
				variant="icon"
				size={14}
				title="Copy IP Address"
				class="h-6 w-6 p-0"
			/>
		</div>
	</div>

	<!-- Domains Table -->
	<LayerCard class="overflow-hidden p-0">
		<div class="w-full overflow-x-auto md:overflow-x-visible">
			<Table class="w-full text-left text-xs">
				<TableHeader
					class="sticky top-0 z-20 border-b border-[var(--border)] bg-[var(--bg-table-header)]"
				>
					<TableRow>
						<TableHead
							class="px-3.5 py-2.5 text-[13px] font-semibold text-[var(--text-secondary)] normal-case"
						>
							Domain
						</TableHead>
						<TableHead
							class="px-3 py-2.5 text-[13px] font-semibold text-[var(--text-secondary)] normal-case"
						>
							Upstream service
						</TableHead>
						<TableHead
							class="px-3 py-2.5 text-[13px] font-semibold text-[var(--text-secondary)] normal-case"
						>
							DNS status
						</TableHead>
						<TableHead
							class="px-3 py-2.5 text-[13px] font-semibold text-[var(--text-secondary)] normal-case"
						>
							TLS certificate
						</TableHead>
						<TableHead
							class="px-3 py-2.5 text-[13px] font-semibold text-[var(--text-secondary)] normal-case"
						>
							Features
						</TableHead>
						<TableHead
							class="px-3.5 py-2.5 text-right text-[13px] font-semibold text-[var(--text-secondary)] normal-case"
						>
							Actions
						</TableHead>
					</TableRow>
				</TableHeader>
				<TableBody class="divide-y divide-[var(--border-subtle)]">
					{#if dataStore.domains.length === 0}
						<TableRow>
							<TableCell colspan={6} class="py-12 text-center text-xs text-[var(--text-tertiary)]">
								No domain routes configured yet. Click "Add Domain" to create your first Caddy
								route.
							</TableCell>
						</TableRow>
					{:else}
						{#each dataStore.domains as domain, idx (domain.id)}
							<TableRow
								class={idx % 2 === 1
									? 'bg-[var(--bg-table-row-alt)] hover:bg-[var(--bg-table-row-hover)]'
									: 'bg-[var(--bg-table-row)] hover:bg-[var(--bg-table-row-hover)]'}
							>
								<!-- Domain Hostname -->
								<TableCell class="px-3.5 py-3 whitespace-nowrap">
									<div class="flex items-center gap-2">
										<span class="font-mono text-xs font-medium text-[var(--text-primary)]">
											{domain.hostname}
										</span>
										{#if domain.pathPrefix && domain.pathPrefix !== '/'}
											<span
												class="rounded border border-[var(--border-subtle)] bg-[var(--bg-panel)] px-1.5 py-0.5 font-mono text-[11px] text-[var(--text-tertiary)]"
											>
												{domain.pathPrefix}
											</span>
										{/if}
										{#if domain.maintenanceEnabled}
											<Badge variant="warning" class="text-[10px]">Maintenance</Badge>
										{/if}
										<a
											href={getDomainUrl(domain)}
											target="_blank"
											rel="noopener noreferrer"
											class="text-[var(--text-tertiary)] hover:text-[var(--accent)]"
											title="Open in new tab"
										>
											<ArrowSquareOut size={13} />
										</a>
									</div>
								</TableCell>

								<!-- Upstream Service & Container Port (2-line hierarchy) -->
								<TableCell class="px-3 py-3 whitespace-nowrap">
									{@const svcName = resolveServiceName(domain)}
									{@const projName = resolveProjectName(domain)}
									{@const port = domain.containerPort ?? domain.targetPort ?? domain.proxyPort}
									{@const showTarget = domain.targetContainer && domain.targetContainer !== svcName}
									<div class="flex flex-col gap-0.5">
										<div class="flex items-center gap-1 text-[13px]">
											{#if svcName}
												<a
													href="/projects/{domain.projectId}/services/{domain.serviceId}"
													class="font-medium text-[var(--text-primary)] hover:text-[var(--accent)] hover:underline"
												>
													{svcName}
												</a>
												{#if showTarget}
													<span class="text-[var(--text-tertiary)]">
														/ {domain.targetContainer}
													</span>
												{/if}
											{:else}
												<span class="font-mono text-[var(--text-tertiary)]">
													{domain.serviceId}
												</span>
												<Badge variant="warning" class="ml-1 text-[10px]">Missing</Badge>
											{/if}
											{#if port}
												<span class="font-mono text-xs text-[var(--text-secondary)]">:{port}</span>
											{/if}
										</div>
										<a
											href="/projects/{domain.projectId}"
											class="w-fit text-[11.5px] text-[var(--text-tertiary)] hover:text-[var(--text-secondary)] hover:underline"
										>
											{projName}
										</a>
									</div>
								</TableCell>

								<!-- DNS Status -->
								<TableCell class="px-3 py-3 whitespace-nowrap">
									<div class="flex flex-wrap items-center gap-1.5">
										{#if domain.hostname.endsWith('.localhost') || domain.hostname.endsWith('.local') || domain.hostname.includes('127.0.0.1') || domain.hostname === 'localhost'}
											<Badge variant="success" class="gap-1 text-xs">
												<CheckCircle size={12} /> Local loopback
											</Badge>
										{:else if domain.behindCloudflare}
											<Badge variant="success" class="gap-1 text-xs">
												<CloudCheck size={12} /> Behind Cloudflare
											</Badge>
										{:else if domain.dnsStatus === 'valid'}
											<Badge variant="success" class="gap-1 text-xs">
												<CheckCircle size={12} /> Resolves ({domain.resolvedIp || server.ip})
											</Badge>
										{:else if domain.dnsStatus === 'mismatch'}
											<Badge variant="warning" class="gap-1 text-xs">
												<Warning size={12} /> IP mismatch
											</Badge>
										{:else}
											<Badge variant="warning" class="gap-1 text-xs">
												<Warning size={12} /> Pending DNS
											</Badge>
										{/if}
										{#if domain.uptime?.status === 'up'}
											<Badge variant="success" class="text-[11px] tabular-nums">
												Up{domain.uptime.latencyMs ? ` · ${domain.uptime.latencyMs}ms` : ''}
											</Badge>
										{:else if domain.uptime?.status === 'down'}
											<Badge variant="error" class="text-[11px]">Down</Badge>
										{/if}
									</div>
								</TableCell>

								<!-- TLS Certificate -->
								<TableCell class="px-3 py-3 whitespace-nowrap">
									{#if domain.tls}
										<span
											class="inline-flex items-center gap-1.5 text-xs text-[var(--status-green)]"
										>
											<Lock size={13} /> Let's Encrypt ACME
										</span>
									{:else}
										<span
											class="inline-flex items-center gap-1.5 text-xs text-[var(--text-tertiary)]"
										>
											<LockOpen size={13} /> Plain HTTP
										</span>
									{/if}
								</TableCell>

								<!-- Ingress Features Pills -->
								<TableCell class="px-3 py-3">
									<div class="flex flex-wrap items-center gap-1">
										{#if domain.cors}
											<Badge variant="neutral" class="font-mono text-[10.5px]">CORS</Badge>
										{/if}
										{#if domain.hsts}
											<Badge variant="neutral" class="font-mono text-[10.5px]">HSTS</Badge>
										{/if}
										{#if domain.basicAuth && domain.hasBasicAuth}
											<Badge variant="warning" class="font-mono text-[10.5px]">Basic auth</Badge>
										{/if}
										{#if !domain.cors && !(domain.basicAuth && domain.hasBasicAuth) && !domain.hsts}
											<span class="text-[11px] text-[var(--text-tertiary)]">Standard</span>
										{/if}
									</div>
								</TableCell>

								<!-- Actions -->
								<TableCell class="px-3.5 py-3 text-right whitespace-nowrap">
									<div class="inline-flex items-center gap-1">
										<button
											type="button"
											onclick={() => handleRevalidate(domain.id)}
											disabled={revalidatingIds.has(domain.id)}
											class="flex h-7 min-h-[28px] w-7 min-w-[28px] cursor-pointer items-center justify-center rounded border-0 bg-transparent p-1.5 text-[var(--text-tertiary)] transition-colors hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)] disabled:opacity-50"
											title="Revalidate DNS Record"
											aria-label="Revalidate DNS Record"
										>
											<ArrowsClockwise
												size={14}
												class={revalidatingIds.has(domain.id) ? 'animate-spin' : ''}
											/>
										</button>
										<button
											type="button"
											onclick={() => onEditDomain(domain)}
											class="flex h-7 min-h-[28px] w-7 min-w-[28px] cursor-pointer items-center justify-center rounded border-0 bg-transparent p-1.5 text-[var(--text-tertiary)] transition-colors hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]"
											title="Edit Domain Settings"
											aria-label="Edit Domain Settings"
										>
											<PencilSimple size={14} />
										</button>
										<button
											type="button"
											onclick={() => onDeleteDomain(domain.id)}
											class="flex h-7 min-h-[28px] w-7 min-w-[28px] cursor-pointer items-center justify-center rounded border-0 bg-transparent p-1.5 text-[var(--text-tertiary)] transition-colors hover:bg-[var(--bg-hover)] hover:text-[var(--status-red)]"
											title="Remove Domain"
											aria-label="Remove Domain"
										>
											<Trash size={14} />
										</button>
									</div>
								</TableCell>
							</TableRow>
						{/each}
					{/if}
				</TableBody>
			</Table>
		</div>

		<!-- Footer -->
		<div
			class="flex items-center justify-between border-t border-[var(--border)] bg-[var(--bg-table-header)] px-4 py-2.5 text-xs text-[var(--text-tertiary)]"
		>
			<span>{dataStore.domains.length} active domain routing configurations</span>
			<span class="font-mono text-[11px]">Engine: Caddy (Rootless Ingress)</span>
		</div>
	</LayerCard>
</div>
