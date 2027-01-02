<script lang="ts">
	import type { Service, Domain } from '$lib/types';
	import {
		Button,
		CopyButton,
		Table,
		TableHeader,
		TableHead,
		TableBody,
		TableRow,
		TableCell,
		Badge,
		LayerCard
	} from '$lib/components/ui';
	import { useKumoToastManager } from 'kumo-svelte';
	import { errorToastOptions } from '$lib/utils/toast';
	import { getDomainUrl as buildDomainUrl } from '$lib/utils/domain';
	import { dataStore, server } from '$lib/data';
	import { api } from '$lib/api';
	import {
		Globe,
		Plus,
		Trash,
		ShieldCheck,
		ArrowSquareOut,
		PencilSimple,
		LockOpen,
		CheckCircle,
		CloudCheck,
		Warning,
		HardDrive,
		ArrowsClockwise,
		ArrowRight,
		ShareNetwork
	} from 'phosphor-svelte';
	import { DomainFormCard } from '../networking';

	interface Props {
		service: Service;
	}

	let { service }: Props = $props();

	const toast = useKumoToastManager();

	let caddyHttpPort = $state(80);
	let caddyHttpsPort = $state(443);
	let revalidatingIds = $state<Set<string>>(new Set());

	$effect(() => {
		api.domains
			.getCaddyfile()
			.then((res) => {
				if (res.httpPort) caddyHttpPort = res.httpPort;
				if (res.httpsPort) caddyHttpsPort = res.httpsPort;
			})
			.catch(() => {});
	});

	let serviceDomains = $derived(dataStore.domains.filter((d) => d.serviceId === service.id));
	let serviceContainers = $derived(
		dataStore.containers.filter(
			(c) => c.serviceId === service.id || c.labels?.['gopod.service'] === service.id
		)
	);
	let attachedNetworks = $derived.by(() => {
		const containerNames = new Set(serviceContainers.flatMap((c) => [c.name, c.id]));
		const matches = dataStore.networks.filter((n) => {
			if (Array.isArray(n.containers) && n.containers.some((id) => containerNames.has(id))) {
				return true;
			}
			return n.name === 'gopod-net';
		});
		if (matches.length > 0) return matches;
		return [
			{
				id: 'gopod-net',
				name: 'gopod-net',
				driver: 'bridge',
				projects: [],
				subnet: '',
				gateway: '',
				internal: false,
				dnsEnabled: true
			}
		];
	});
	let internalEndpoints = $derived.by(() => {
		const hostnames =
			serviceContainers.length > 0
				? [...new Set(serviceContainers.map((c) => c.name).filter(Boolean))]
				: [service.name.toLowerCase().replace(/[^a-z0-9-]+/g, '-')];
		const ports = [
			...new Set(
				[...serviceDomains.map((d) => d.containerPort), service.port].filter(
					(p): p is number => typeof p === 'number' && p > 0
				)
			)
		];
		if (ports.length === 0) {
			return hostnames.map((host) => ({ host, port: 0, address: host }));
		}
		const out: { host: string; port: number; address: string }[] = [];
		for (const host of hostnames.slice(0, 4)) {
			for (const port of ports.slice(0, 3)) {
				out.push({ host, port, address: `${host}:${port}` });
			}
		}
		return out.slice(0, 6);
	});

	let isAdding = $state(false);
	let isSaving = $state(false);
	let editingDomainId = $state<string | null>(null);
	let editingDomain = $derived(
		editingDomainId ? dataStore.domains.find((d) => d.id === editingDomainId) || null : null
	);

	let serverIp = $derived(server.ip || '127.0.0.1');

	function getDomainUrl(d: Domain): string {
		return buildDomainUrl(d, caddyHttpPort, caddyHttpsPort, false);
	}

	function openAddModal() {
		editingDomainId = null;
		isAdding = true;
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

	async function handleSaveDomain(domain: Domain) {
		if (isSaving) return;
		isSaving = true;
		try {
			if (editingDomainId) {
				await dataStore.updateDomain(domain);
				toast.add({
					title: 'Domain Updated',
					description: `${domain.hostname} routing configuration saved.`,
					variant: 'success'
				});
			} else {
				await dataStore.addDomain(domain);
				toast.add({
					title: 'Domain Added',
					description: `${domain.hostname} is now routed to port ${domain.containerPort}.`,
					variant: 'success'
				});
			}
			isAdding = false;
			editingDomainId = null;
		} catch (err: any) {
			toast.add(
				errorToastOptions(
					editingDomainId ? 'Failed to Update Domain' : 'Failed to Add Domain',
					err?.message || 'Could not save domain routing rule.'
				)
			);
		} finally {
			isSaving = false;
		}
	}

	async function handleDeleteDomain(domain: Domain) {
		try {
			await dataStore.deleteDomain(domain.id);
			toast.add({
				title: 'Domain Removed',
				description: `${domain.hostname} route has been removed.`,
				variant: 'success'
			});
		} catch (err: any) {
			toast.add(
				errorToastOptions(
					'Failed to Remove Domain',
					err?.message || 'Could not delete domain route.'
				)
			);
		}
	}
</script>

<div class="flex w-full flex-col gap-4">
	<!-- Header -->
	<div class="flex flex-col justify-between gap-3 sm:flex-row sm:items-center">
		<div class="flex flex-col gap-0.5">
			<h2 class="m-0 text-sm font-semibold text-[var(--text-primary)]">Public Domains & Routing</h2>
			<span class="text-xs text-[var(--text-tertiary)]">
				Reverse-proxy routing, automatic HTTPS (Let's Encrypt), and WebSocket upgrades via Caddy.
			</span>
		</div>

		<Button variant="primary" size="sm" onclick={openAddModal}>
			<Plus size={13} /> Add Domain
		</Button>
	</div>

	<!-- Compact DNS A-Record Guidance Strip -->
	<div
		class="flex flex-col justify-between gap-3 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-shell)] px-4 py-3 text-xs sm:flex-row sm:items-center"
	>
		<div class="flex min-w-0 items-center gap-2.5 text-[var(--text-secondary)]">
			<Globe size={16} class="shrink-0 text-[var(--accent)]" />
			<span class="leading-relaxed">
				{#if server.ipIsPublic}
					Point your domain's <strong class="text-[var(--text-primary)]">A record</strong> at your DNS
					provider to this server IP (or proxy via Cloudflare).
				{:else}
					Running inside container networking. Point external <strong
						class="text-[var(--text-primary)]"
					>
						A records
					</strong> to your host VPS public IP.
				{/if}
			</span>
		</div>

		<div class="flex shrink-0 items-center gap-2 self-start sm:self-auto">
			<code
				class="rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-panel)] px-2.5 py-1 text-xs font-[var(--font-mono)] font-medium text-[var(--text-primary)] tabular-nums"
			>
				{serverIp}
			</code>
			<CopyButton text={serverIp} label="Copy IP" variant="button" />
		</div>
	</div>

	<!-- Domain Routes Data Table -->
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
							Upstream Route
						</TableHead>
						<TableHead
							class="px-3 py-2.5 text-[13px] font-semibold text-[var(--text-secondary)] normal-case"
						>
							DNS Status
						</TableHead>
						<TableHead
							class="px-3 py-2.5 text-[13px] font-semibold text-[var(--text-secondary)] normal-case"
						>
							TLS Certificate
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
					{#if serviceDomains.length === 0}
						<TableRow>
							<TableCell colspan={6} class="py-14 text-center">
								<div class="mx-auto flex max-w-sm flex-col items-center gap-3">
									<div
										class="flex h-10 w-10 items-center justify-center rounded-full border border-[var(--border)] bg-[var(--bg-table-header)] text-[var(--text-tertiary)]"
									>
										<Globe size={18} />
									</div>
									<div class="flex flex-col gap-1">
										<span class="text-sm font-medium text-[var(--text-primary)]">
											No domain routes configured
										</span>
										<span class="text-xs text-[var(--text-tertiary)]">
											Expose this service publicly with automatic HTTPS and path routing via Caddy.
										</span>
									</div>
									<Button variant="primary" size="sm" onclick={openAddModal}>
										<Plus size={13} /> Add Domain
									</Button>
								</div>
							</TableCell>
						</TableRow>
					{:else}
						{#each serviceDomains as d, idx (d.id)}
							<TableRow
								class={idx % 2 === 1
									? 'bg-[var(--bg-table-row-alt)] hover:bg-[var(--bg-table-row-hover)]'
									: 'bg-[var(--bg-table-row)] hover:bg-[var(--bg-table-row-hover)]'}
							>
								<!-- Domain Hostname + Link -->
								<TableCell class="px-3.5 py-3 whitespace-nowrap">
									<div class="flex items-center gap-2">
										<Globe size={15} class="shrink-0 text-[var(--accent)]" />
										<a
											href={getDomainUrl(d)}
											target="_blank"
											rel="noreferrer"
											class="flex items-center gap-1 text-[13px] font-[var(--font-mono)] font-medium text-[var(--text-primary)] hover:underline"
										>
											{d.hostname}
											<ArrowSquareOut size={12} class="text-[var(--text-tertiary)]" />
										</a>
										{#if d.pathPrefix && d.pathPrefix !== '/'}
											<span
												class="rounded border border-[var(--border-subtle)] bg-[var(--bg-table-header)] px-1.5 py-0.5 text-[11px] font-[var(--font-mono)] text-[var(--text-tertiary)]"
											>
												{d.pathPrefix}{d.stripPathPrefix ? ' (stripped)' : ''}
											</span>
										{/if}
									</div>
								</TableCell>

								<!-- Upstream Route: Target Container / Service : Port -->
								<TableCell class="px-3 py-3 whitespace-nowrap">
									<div
										class="flex items-center gap-1.5 text-[13px] font-[var(--font-mono)] font-medium text-[var(--text-primary)]"
									>
										<HardDrive size={14} class="shrink-0 text-[var(--text-tertiary)]" />
										<span>{d.targetContainer || service.name}</span>
										<span class="text-[var(--text-tertiary)]">:</span>
										<span class="font-semibold text-[var(--accent)]">{d.containerPort}</span>
									</div>
								</TableCell>

								<!-- DNS Status -->
								<TableCell class="px-3 py-3 whitespace-nowrap">
									{#if d.hostname.endsWith('.localhost') || d.hostname.endsWith('.local') || d.hostname.includes('127.0.0.1') || d.hostname === 'localhost'}
										<Badge variant="success" class="gap-1 text-xs">
											<CheckCircle size={12} /> Local loopback
										</Badge>
									{:else if d.behindCloudflare}
										<Badge variant="success" class="gap-1 text-xs">
											<CloudCheck size={12} /> Behind Cloudflare
										</Badge>
									{:else if d.dnsStatus === 'valid'}
										<Badge variant="success" class="gap-1 text-xs">
											<CheckCircle size={12} /> Resolves ({d.resolvedIp || serverIp})
										</Badge>
									{:else if d.dnsStatus === 'mismatch'}
										<Badge variant="warning" class="gap-1 text-xs">
											<Warning size={12} /> IP mismatch
										</Badge>
									{:else}
										<Badge variant="warning" class="gap-1 text-xs">
											<Warning size={12} /> Pending DNS
										</Badge>
									{/if}
								</TableCell>

								<!-- TLS Certificate -->
								<TableCell class="px-3 py-3 whitespace-nowrap">
									{#if d.tls}
										<span
											class="inline-flex items-center gap-1.5 text-xs text-[var(--status-green)]"
										>
											<ShieldCheck size={14} /> SSL Active (ACME)
										</span>
									{:else}
										<span
											class="inline-flex items-center gap-1.5 text-xs text-[var(--text-tertiary)]"
										>
											<LockOpen size={14} /> Plain HTTP
										</span>
									{/if}
								</TableCell>

								<!-- Features -->
								<TableCell class="px-3 py-3">
									<div class="flex flex-wrap items-center gap-1">
										{#if d.cors}
											<span
												class="rounded border border-[var(--border-subtle)] bg-[var(--bg-table-header)] px-1.5 py-0.5 text-[10px] font-[var(--font-mono)] text-[var(--text-secondary)]"
											>
												CORS
											</span>
										{/if}
										{#if d.basicAuth && d.hasBasicAuth}
											<span
												class="rounded border border-[var(--border-subtle)] bg-[var(--bg-table-header)] px-1.5 py-0.5 text-[10px] font-[var(--font-mono)] text-[var(--status-amber)]"
											>
												Auth
											</span>
										{/if}
										{#if d.hsts}
											<span
												class="rounded border border-[var(--border-subtle)] bg-[var(--bg-table-header)] px-1.5 py-0.5 text-[10px] font-[var(--font-mono)] text-[var(--text-tertiary)]"
											>
												HSTS
											</span>
										{/if}
										{#if !d.cors && !(d.basicAuth && d.hasBasicAuth) && !d.hsts}
											<span class="text-[11px] text-[var(--text-muted)]">—</span>
										{/if}
									</div>
								</TableCell>

								<!-- Actions (Hit Target Sizing >= 28x28px) -->
								<TableCell class="px-3.5 py-3 text-right whitespace-nowrap">
									<div class="flex items-center justify-end gap-1">
										<button
											type="button"
											onclick={() => handleRevalidate(d.id)}
											disabled={revalidatingIds.has(d.id)}
											class="flex h-7 min-h-[28px] w-7 min-w-[28px] cursor-pointer items-center justify-center rounded-[var(--radius-sm)] border-0 bg-transparent p-1.5 text-[var(--text-tertiary)] transition-colors hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)] disabled:opacity-50"
											title="Revalidate DNS record"
											aria-label="Revalidate DNS record"
										>
											<ArrowsClockwise
												size={14}
												class={revalidatingIds.has(d.id) ? 'animate-spin' : ''}
											/>
										</button>

										<button
											type="button"
											onclick={() => {
												editingDomainId = d.id;
												isAdding = false;
											}}
											class="flex h-7 min-h-[28px] w-7 min-w-[28px] cursor-pointer items-center justify-center rounded-[var(--radius-sm)] border-0 bg-transparent p-1.5 text-[var(--text-tertiary)] transition-colors hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]"
											title="Edit domain route"
											aria-label="Edit domain route"
										>
											<PencilSimple size={14} />
										</button>

										<button
											type="button"
											onclick={() => handleDeleteDomain(d)}
											class="flex h-7 min-h-[28px] w-7 min-w-[28px] cursor-pointer items-center justify-center rounded-[var(--radius-sm)] border-0 bg-transparent p-1.5 text-[var(--text-tertiary)] transition-colors hover:bg-[var(--bg-hover)] hover:text-[var(--status-red)]"
											title="Remove domain route"
											aria-label="Remove domain route"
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
	</LayerCard>

	<!-- Internal Network & DNS Card -->
	<LayerCard class="flex flex-col overflow-hidden p-0">
		<div
			class="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--border)] bg-[var(--bg-table-header)] px-4 py-3"
		>
			<div class="flex items-center gap-2">
				<ShareNetwork size={15} class="text-[var(--accent)]" />
				<h3 class="m-0 text-sm font-semibold text-[var(--text-primary)]">Internal Network & DNS</h3>
			</div>
			<div class="flex flex-wrap items-center gap-1.5">
				{#each attachedNetworks as net (net.id || net.name)}
					<Badge variant="neutral" class="font-mono text-[11px]">
						{net.name} ({net.driver || 'bridge'})
					</Badge>
				{/each}
			</div>
		</div>
		<div class="flex flex-col gap-3 p-4 text-xs">
			<p class="m-0 text-[var(--text-secondary)]">
				Reachable by other services on the same network without exposing public ports.
			</p>
			<div class="flex flex-col divide-y divide-[var(--border-subtle)]">
				{#each internalEndpoints as ep (ep.address)}
					<div class="flex items-center justify-between gap-3 py-2 first:pt-0 last:pb-0">
						<div class="flex min-w-0 items-center gap-2">
							<span class="text-[var(--text-tertiary)]">Internal hostname</span>
							<code
								class="truncate rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-table-row)] px-2 py-0.5 text-xs font-[var(--font-mono)] font-medium text-[var(--text-primary)]"
							>
								{ep.address}
							</code>
						</div>
						<CopyButton text={ep.address} label="Copy" variant="button" />
					</div>
				{/each}
			</div>
			<div
				class="flex flex-wrap items-center justify-between gap-2 border-t border-[var(--border-subtle)] pt-3"
			>
				<span class="text-[var(--text-tertiary)]">
					Create or inspect custom bridge networks in Podman runtime settings.
				</span>
				<a
					href="/runtime/networks"
					class="inline-flex min-h-[28px] items-center gap-1 text-xs font-medium text-[var(--accent)] no-underline hover:underline"
				>
					Manage networks
					<ArrowRight size={13} />
				</a>
			</div>
		</div>
	</LayerCard>
</div>

<!-- Add / Edit Domain Route Modal -->
<DomainFormCard
	open={isAdding || Boolean(editingDomainId)}
	saving={isSaving}
	{service}
	{editingDomain}
	onSave={handleSaveDomain}
	onCancel={() => {
		isAdding = false;
		editingDomainId = null;
	}}
/>
