<script lang="ts">
	import type { DNSCheckResult, Domain } from '$lib/types';
	import type { DNSProviderSummary } from '$lib/api/dns/types';
	import { api } from '$lib/api';
	import { services } from '$lib/data';
	import {
		Banner,
		Button,
		Field,
		Input,
		PasswordInput,
		Modal,
		Select,
		Switch
	} from '$lib/components/ui';
	import DomainDnsValidation from './DomainDnsValidation.svelte';
	import { parseComposeServices } from '$lib/parsers/compose';
	import { generateId } from '$lib/utils/id';
	import { cleanHostname, isLoopbackHost } from '$lib/utils/domain';
	import { Globe } from 'phosphor-svelte';

	interface Props {
		open: boolean;
		domain: Domain | null;
		saving?: boolean;
		onclose: () => void;
		onsave: (domain: Domain) => void | Promise<void>;
	}

	let { open = $bindable(false), domain, saving = false, onclose, onsave }: Props = $props();

	let hostname = $state('');
	let selectedServiceId = $state('');
	let targetContainer = $state('');
	let containerPort = $state(3000);
	let tls = $state(false);
	let pathPrefix = $state('/');
	let stripPathPrefix = $state(false);
	let cors = $state(false);
	let hsts = $state(true);
	let basicAuth = $state(false);
	let basicAuthUser = $state('admin');
	let basicAuthPass = $state('');
	let dnsProviders = $state<DNSProviderSummary[]>([]);
	let autoSyncDns = $state(false);
	let dnsProviderId = $state('');
	let dnsTargetIp = $state('');
	let dnsProxied = $state(false);
	let maintenanceEnabled = $state(false);
	let maintenanceHtml = $state('');

	const dnsProviderOptions = $derived([
		{ label: '— Select DNS provider —', value: '' },
		...dnsProviders.map((p) => ({ label: `${p.name} (${p.providerType})`, value: p.id }))
	]);
	const selectedDnsProvider = $derived(dnsProviders.find((p) => p.id === dnsProviderId) ?? null);

	let selectedService = $derived(services.find((s) => s.id === selectedServiceId));
	// Edited rules can reference a service that has since been deleted; the
	// Select then shows a stale entry while Save would silently do nothing.
	// Surfacing that state beats a dead button.
	let staleServiceSelected = $derived(selectedServiceId !== '' && !selectedService);
	// Basic auth is only meaningful with a username and a password. On edit, an
	// already stored hash allows leaving the password blank (empty = keep).
	let basicAuthIncomplete = $derived(
		basicAuth && (!basicAuthUser.trim() || (!domain?.hasBasicAuth && !basicAuthPass.trim()))
	);
	let detectedTargets = $derived.by(() => {
		if (!selectedService) return [];
		const list: { value: string; label: string; ports: number[] }[] = [];
		if (selectedService.composeYaml) {
			const csList = parseComposeServices(selectedService.composeYaml);
			for (const cs of csList) {
				let label = cs.name;
				if (cs.containerName && cs.containerName !== cs.name) {
					label = `${cs.name} (${cs.containerName})`;
				}
				if (cs.ports.length > 0) {
					label += ` (:${cs.ports.join(', :')})`;
				}
				list.push({
					value: cs.containerName || cs.name,
					label,
					ports: cs.ports
				});
			}
		}

		// Podman Pod: member services belonging to this Pod
		if (selectedService.type === 'pod') {
			const members = services.filter(
				(s) =>
					s.projectId === selectedService.projectId &&
					s.id !== selectedService.id &&
					(s.podId === selectedService.id ||
						s.podId === selectedService.name ||
						s.podId === `pod_${selectedService.name}` ||
						(s.inPod && s.type !== 'pod'))
			);
			for (const m of members) {
				list.push({
					value: m.name,
					label: `${m.name} (member container · :${m.port || 80})`,
					ports: m.port ? [m.port] : [80]
				});
			}
		}

		return list;
	});

	// Latest DNS check from DomainDnsValidation (when triggered in modal)
	let dnsCheckResult = $state<DNSCheckResult | null>(null);

	$effect(() => {
		if (domain) {
			hostname = domain.hostname;
			selectedServiceId = domain.serviceId;
			targetContainer = domain.targetContainer || '';
			containerPort = domain.containerPort || 3000;
			tls = domain.tls !== false;
			pathPrefix = domain.pathPrefix || '/';
			stripPathPrefix = !!domain.stripPathPrefix;
			cors = !!domain.cors;
			hsts = domain.hsts !== false;
			basicAuth = !!domain.basicAuth;
			basicAuthUser = domain.basicAuthUser || 'admin';
			basicAuthPass = '';
			dnsCheckResult = domain.dnsCheck || null;
			dnsProviderId = domain.dnsProviderId || '';
			dnsProxied = !!domain.dnsProxied;
			autoSyncDns = false;
			dnsTargetIp = '';
			maintenanceEnabled = !!domain.maintenanceEnabled;
			maintenanceHtml = domain.maintenanceHtml || '';
		} else {
			hostname = '';
			selectedServiceId = services[0]?.id || '';
			targetContainer = '';
			containerPort = services[0]?.port || 3000;
			tls = false;
			pathPrefix = '/';
			stripPathPrefix = false;
			cors = false;
			hsts = true;
			basicAuth = false;
			basicAuthUser = 'admin';
			basicAuthPass = '';
			dnsCheckResult = null;
			dnsProviderId = '';
			dnsProxied = false;
			autoSyncDns = false;
			dnsTargetIp = '';
			maintenanceEnabled = false;
			maintenanceHtml = '';
		}
		if (open) {
			api.dns
				.listSummaries()
				.then((list) => {
					dnsProviders = list;
				})
				.catch(() => {
					dnsProviders = [];
				});
		}
	});

	function updateServicePort(svcId: string) {
		const svc = services.find((s) => s.id === svcId);
		if (svc && svc.port) {
			containerPort = svc.port;
		}
		if (svc?.composeYaml) {
			const csList = parseComposeServices(svc.composeYaml);
			if (csList.length > 0) {
				targetContainer = csList[0].name;
				if (csList[0].ports.length > 0) {
					containerPort = csList[0].ports[0];
				}
			}
		}
	}

	function handleDnsValidated(res: DNSCheckResult) {
		dnsCheckResult = res;
	}

	function handleSave() {
		if (!hostname.trim() || !selectedServiceId || basicAuthIncomplete) return;
		const svc = services.find((s) => s.id === selectedServiceId);
		// A missing service means stale store data. Posting a rule anyway with a
		// fabricated project id ('aerochat' was a leftover from a foreign
		// template) would only fail the projects FK server-side. Bail out —
		// the caller just re-opens on refreshed data.
		if (!svc) return;

		const cleanHost = cleanHostname(hostname);
		const isLocal = isLoopbackHost(cleanHost);
		let dnsStatus: Domain['dnsStatus'] = isLocal ? 'valid' : domain?.dnsStatus || 'pending';
		if (!isLocal && dnsCheckResult && dnsCheckResult.hostname === cleanHost) {
			if (dnsCheckResult.valid) dnsStatus = 'valid';
			else if (dnsCheckResult.status === 'mismatch') dnsStatus = 'mismatch';
			else dnsStatus = 'pending';
		}

		const portNum = parseInt(String(containerPort), 10) || 3000;

		const updated: Domain = {
			id: domain?.id || generateId(),
			hostname: cleanHost,
			projectId: svc.projectId,
			serviceId: selectedServiceId,
			serviceName: svc.name,
			targetContainer: targetContainer.trim() || undefined,
			tls,
			status: 'active',
			proxyPort: domain?.proxyPort || 8300 + Math.floor(Math.random() * 90),
			containerPort: portNum,
			publishedPort: portNum,
			dnsStatus,
			resolvedIp: dnsCheckResult?.resolvedIp || domain?.resolvedIp,
			behindCloudflare: dnsCheckResult?.behindCloudflare ?? domain?.behindCloudflare,
			pathPrefix: pathPrefix.trim() || '/',
			stripPathPrefix,
			cors,
			hsts,
			basicAuth,
			basicAuthUser: basicAuth ? basicAuthUser : undefined,
			// Empty password on an existing domain keeps the stored hash (backend rule).
			basicAuthPass: basicAuth && basicAuthPass.trim() ? basicAuthPass : undefined,
			// Keep the optimistic UI state truthful until the next data refresh.
			hasBasicAuth: basicAuth ? domain?.hasBasicAuth || !!basicAuthPass.trim() : undefined,
			dnsProviderId: dnsProviderId || undefined,
			dnsRecordId: domain?.dnsRecordId,
			dnsProxied: selectedDnsProvider?.providerType === 'cloudflare' ? dnsProxied : false,
			autoSyncDns: autoSyncDns && !!dnsProviderId,
			dnsTargetIp: autoSyncDns && dnsTargetIp.trim() ? dnsTargetIp.trim() : undefined,
			maintenanceEnabled,
			maintenanceHtml: maintenanceHtml.trim() ? maintenanceHtml : ''
		};

		onsave(updated);
	}
</script>

<Modal
	{open}
	{onclose}
	size="lg"
	icon={Globe}
	title={domain ? 'Edit domain configuration' : 'Add domain route'}
	subtitle="Configure Caddy reverse proxy, TLS certificates, and path routing."
>
	<!-- 1. Hostname & Upstream Service -->
	<div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
		<div class="sm:col-span-2">
			<Field label="Domain name / hostname">
				<Input
					id="domain-hostname"
					bind:value={hostname}
					placeholder="e.g. app.yourdomain.com"
					class="text-xs"
				/>
			</Field>
		</div>

		<div>
			<Field label="Container port">
				<Input
					id="domain-port"
					type="number"
					bind:value={containerPort}
					placeholder="3000"
					class="text-xs tabular-nums"
				/>
			</Field>
		</div>
	</div>

	<Select
		id="domain-service"
		label="Target service workload"
		value={selectedServiceId}
		onValueChange={(val: any) => {
			if (typeof val === 'string') {
				selectedServiceId = val;
				updateServicePort(val);
			}
		}}
		options={services.map((svc) => ({
			label: `${svc.name} (${svc.type} · port ${svc.port || 3000}) — ${svc.projectId}`,
			value: svc.id
		}))}
		size="sm"
	/>

	{#if staleServiceSelected}
		<Banner variant="alert" size="sm">
			<div class="text-xs">
				<span class="font-medium">Target service no longer exists:</span>
				<span>refresh the services list and pick a workload before saving.</span>
			</div>
		</Banner>
	{/if}

	{#if detectedTargets.length > 0}
		<Select
			id="domain-target-container"
			label="Target container / upstream host"
			value={targetContainer || detectedTargets[0]?.value}
			onValueChange={(val: any) => {
				if (typeof val === 'string') {
					targetContainer = val;
					const matched = detectedTargets.find((t) => t.value === val);
					if (matched && matched.ports.length > 0) {
						containerPort = matched.ports[0];
					}
				}
			}}
			options={detectedTargets.map((t) => ({
				label: t.label,
				value: t.value
			}))}
			size="sm"
		/>
	{/if}

	<!-- 2. Minimalist DNS Validation (turns green when valid or behind Cloudflare) -->
	<DomainDnsValidation
		{hostname}
		domainId={domain?.id}
		initialDnsStatus={domain?.dnsStatus}
		onvalidated={handleDnsValidated}
	/>

	<!-- 3. TLS & Ingress Options -->
	<div class="flex flex-col gap-2">
		<span class="text-xs font-medium text-[var(--text-primary)]"> TLS &amp; routing options </span>

		<div class="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
			<div
				class="flex items-center justify-between rounded-lg border border-[var(--border)] bg-[var(--bg-panel)] px-3 py-2.5"
			>
				<div class="flex flex-col">
					<span class="text-xs font-medium text-[var(--text-primary)]">Automatic HTTPS</span>
					<span class="text-[11px] text-[var(--text-tertiary)]">Let's Encrypt / ZeroSSL ACME</span>
				</div>
				<Switch bind:checked={tls} size="sm" />
			</div>

			<div
				class="flex items-center justify-between rounded-lg border border-[var(--border)] bg-[var(--bg-panel)] px-3 py-2.5"
			>
				<div class="flex flex-col">
					<span class="text-xs font-medium text-[var(--text-primary)]">Enable CORS headers</span>
					<span class="text-[11px] text-[var(--text-tertiary)]">Allow cross-origin requests</span>
				</div>
				<Switch bind:checked={cors} size="sm" />
			</div>
		</div>
	</div>

	<!-- 4. Path Routing Prefix -->
	<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
		<Field label="Path routing prefix">
			<Input id="domain-path-prefix" bind:value={pathPrefix} placeholder="/" class="text-xs" />
		</Field>

		<div class="flex items-center pt-5">
			<Switch bind:checked={stripPathPrefix} size="sm" label="Strip path prefix before upstream" />
		</div>
	</div>

	<!-- 5. Basic Authentication (Staging Protection) -->
	<div
		class="flex flex-col gap-2.5 rounded-lg border border-[var(--border)] bg-[var(--bg-panel)] p-3"
	>
		<div class="flex items-center justify-between">
			<div class="flex flex-col">
				<span class="text-xs font-medium text-[var(--text-primary)]">
					Basic HTTP authentication
				</span>
				<span class="text-[11px] text-[var(--text-tertiary)]">
					Password protect staging or preview environments
				</span>
			</div>
			<Switch bind:checked={basicAuth} size="sm" />
		</div>

		{#if basicAuth}
			<div class="flex flex-col gap-1.5 border-t border-[var(--border-subtle)] pt-2.5">
				<div class="grid grid-cols-2 gap-2">
					<Input bind:value={basicAuthUser} placeholder="Username" class="text-xs" />
					<PasswordInput
						bind:value={basicAuthPass}
						size="sm"
						placeholder={domain?.hasBasicAuth ? 'Leave blank to keep current' : 'Password'}
						class="text-xs"
					/>
				</div>
				{#if basicAuthIncomplete}
					<span class="text-[11px] text-[var(--status-amber)]">
						Set a username and password to protect this route.
					</span>
				{/if}
			</div>
		{/if}
	</div>

	{#if dnsProviders.length > 0}
		<div
			class="flex flex-col gap-2.5 rounded-lg border border-[var(--border)] bg-[var(--bg-panel)] p-3"
		>
			<div class="flex items-center justify-between">
				<div class="flex flex-col">
					<span class="text-xs font-medium text-[var(--text-primary)]"> Auto-sync DNS record </span>
					<span class="text-[11px] text-[var(--text-tertiary)]">
						Create or update the DNS record at your configured provider on save
					</span>
				</div>
				<Switch bind:checked={autoSyncDns} size="sm" aria-label="Auto-sync DNS record" />
			</div>

			{#if autoSyncDns}
				<div
					class="grid grid-cols-1 gap-2 border-t border-[var(--border-subtle)] pt-2.5 sm:grid-cols-2"
				>
					<Field label="DNS provider">
						<Select bind:value={dnsProviderId} items={dnsProviderOptions} />
					</Field>
					<Field label="Target IP (optional)">
						<Input
							bind:value={dnsTargetIp}
							placeholder="Defaults to host public IP"
							class="font-mono text-xs"
						/>
					</Field>
				</div>
				{#if selectedDnsProvider?.providerType === 'cloudflare'}
					<div class="flex items-center justify-between pt-1">
						<span class="text-[11px] text-[var(--text-secondary)]">
							Cloudflare Proxy (orange cloud)
						</span>
						<Switch bind:checked={dnsProxied} size="sm" aria-label="Cloudflare proxy" />
					</div>
				{/if}
			{/if}
		</div>
	{/if}

	<!-- 6. Maintenance Mode (HTTP 503) -->
	<div
		class="flex flex-col gap-2.5 rounded-lg border border-[var(--border)] bg-[var(--bg-panel)] p-3"
	>
		<div class="flex items-center justify-between">
			<div class="flex flex-col">
				<span class="text-xs font-medium text-[var(--text-primary)]">Maintenance mode</span>
				<span class="text-[11px] text-[var(--text-tertiary)]">
					Return HTTP 503 Service Unavailable with a maintenance page instead of routing traffic
				</span>
			</div>
			<Switch bind:checked={maintenanceEnabled} size="sm" aria-label="Maintenance mode" />
		</div>

		{#if maintenanceEnabled}
			<div class="flex flex-col gap-1.5 border-t border-[var(--border-subtle)] pt-2.5">
				<div class="flex items-center justify-between">
					<span class="text-[11px] font-medium text-[var(--text-secondary)]">
						Custom static HTML (optional)
					</span>
					{#if maintenanceHtml}
						<button
							type="button"
							class="cursor-pointer text-[11px] text-[var(--accent)] hover:underline"
							onclick={() => (maintenanceHtml = '')}
						>
							Reset to default
						</button>
					{/if}
				</div>
				<textarea
					bind:value={maintenanceHtml}
					rows={4}
					placeholder="Leave blank to serve GoPod's built-in maintenance page"
					aria-label="Custom maintenance HTML"
					class="w-full rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-surface)] px-2.5 py-2 font-mono text-xs text-[var(--text-primary)] placeholder:text-[var(--text-tertiary)]"
				></textarea>
			</div>
		{/if}
	</div>

	{#snippet footer()}
		<Button variant="secondary" size="sm" disabled={saving} onclick={onclose}>Cancel</Button>
		<Button
			variant="primary"
			size="sm"
			disabled={saving ||
				!hostname.trim() ||
				!selectedServiceId ||
				!selectedService ||
				basicAuthIncomplete}
			onclick={handleSave}
		>
			{saving ? 'Saving...' : 'Save domain configuration'}
		</Button>
	{/snippet}
</Modal>
