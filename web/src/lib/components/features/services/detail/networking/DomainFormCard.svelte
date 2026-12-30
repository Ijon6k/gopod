<script lang="ts">
	import type { Service, Domain, DNSCheckResult } from '$lib/types';
	import { Button, Input, PasswordInput, Field, Select, Switch, Modal } from '$lib/components/ui';
	import DomainDnsValidation from '$lib/components/features/networking/DomainDnsValidation.svelte';
	import { dataStore } from '$lib/data';
	import { parseComposeServices, extractPortNumber } from '$lib/parsers/compose';
	import { generateId } from '$lib/utils/id';
	import { Globe, CaretDown, CaretUp } from 'phosphor-svelte';
	import { untrack } from 'svelte';

	export interface UpstreamTargetChoice {
		value: string;
		label: string;
		badge: string;
		ports: number[];
	}

	interface Props {
		open: boolean;
		saving?: boolean;
		service: Service;
		editingDomain: Domain | null;
		onSave: (domainData: Domain) => void | Promise<void>;
		onCancel: () => void;
	}

	let { open, saving = false, service, editingDomain, onSave, onCancel }: Props = $props();

	let domainName = $state('');
	let targetContainer = $state('');
	let isCustomTarget = $state(false);
	let customTargetName = $state('');
	let targetPort = $state('3000');
	let autoHttps = $state(true);
	let pathPrefix = $state('/');
	let stripPath = $state(false);
	let cors = $state(false);
	let hsts = $state(true);

	// Advanced Caddy settings
	let showAdvanced = $state(false);
	let basicAuthEnabled = $state(false);
	let basicAuthUser = $state('');
	let basicAuthPass = $state('');
	let dnsCheckResult = $state<DNSCheckResult | null>(null);

	// Basic auth needs a username and a password. On edit, an already stored hash
	// allows leaving the password blank (empty = keep, enforced by the backend).
	let basicAuthIncomplete = $derived(
		basicAuthEnabled &&
			(!basicAuthUser.trim() || (!editingDomain?.hasBasicAuth && !basicAuthPass.trim()))
	);

	// Extract candidate targets: member services of this workload
	let detectedTargets = $derived.by<UpstreamTargetChoice[]>(() => {
		const list: UpstreamTargetChoice[] = [];
		const seen = new Set<string>();

		// 1. Compose Workload: member services declared in compose.yaml
		if (service.composeYaml) {
			const composeServices = parseComposeServices(service.composeYaml);
			for (const cs of composeServices) {
				const targetHost = cs.containerName || cs.name;
				if (!targetHost || seen.has(targetHost)) continue;
				seen.add(targetHost);

				let label = cs.name;
				if (cs.containerName && cs.containerName !== cs.name) {
					label = `${cs.name} (${cs.containerName})`;
				}

				list.push({
					value: targetHost,
					label,
					badge: 'Compose Service',
					ports: cs.ports
				});
			}
			if (list.length > 0) {
				return list;
			}
		}

		// 2. Podman Pod Workload: member services and member containers in this pod
		if (service.type === 'pod') {
			const podKey = service.id;
			const podNameKey = service.name;
			const podPrefixedKey = `pod_${service.name}`;

			const memberSvcs = dataStore.services.filter(
				(s) =>
					s.projectId === service.projectId &&
					s.id !== service.id &&
					(s.podId === podKey ||
						s.podId === podNameKey ||
						s.podId === podPrefixedKey ||
						(s.inPod && s.type !== 'pod'))
			);

			for (const m of memberSvcs) {
				const val = m.name;
				if (!seen.has(val)) {
					seen.add(val);
					list.push({
						value: val,
						label: `${m.name} (member container · :${m.port || 80})`,
						badge: 'Pod Member',
						ports: m.port ? [m.port] : [80]
					});
				}
			}

			const podContainers = dataStore.containers.filter(
				(c) =>
					(c.pod === podPrefixedKey ||
						c.pod === podNameKey ||
						c.pod === podKey ||
						(c.labels && c.labels['io.gopod.project'] === service.projectId)) &&
					!c.name.endsWith('-infra')
			);

			for (const c of podContainers) {
				if (!seen.has(c.name)) {
					seen.add(c.name);
					const ports: number[] = [];
					if (c.ports) {
						const parts = c.ports.split(/[,;\s]+/);
						for (const p of parts) {
							const num = extractPortNumber(p);
							if (num && !ports.includes(num)) ports.push(num);
						}
					}
					list.push({
						value: c.name,
						label: `${c.name} (live container)`,
						badge: 'Pod Container',
						ports: ports.length > 0 ? ports : [80]
					});
				}
			}

			if (list.length > 0) {
				return list;
			}
		}

		// 3. Fallback live containers belonging to this service
		const matchingContainers = dataStore.containers.filter(
			(c) =>
				(c.serviceId && c.serviceId === service.id) ||
				(c.labels &&
					(c.labels['io.gopod.service'] === service.id ||
						c.labels['com.docker.compose.project'] === service.id ||
						c.labels['io.podman.compose.project'] === service.id)) ||
				(service.id && (c.name.startsWith(`${service.id}-`) || c.name.startsWith(`${service.id}_`)))
		);

		for (const c of matchingContainers) {
			if (!seen.has(c.name)) {
				seen.add(c.name);
				const ports: number[] = [];
				if (c.ports) {
					const parts = c.ports.split(/[,;\s]+/);
					for (const p of parts) {
						const num = extractPortNumber(p);
						if (num && !ports.includes(num)) ports.push(num);
					}
				}
				list.push({
					value: c.name,
					label: c.name,
					badge: 'Container',
					ports
				});
			}
		}

		if (list.length > 0) {
			return list;
		}

		// 4. Standalone / Quadlet fallback
		const defaultName = service.id || service.name;
		list.push({
			value: defaultName,
			label: service.name || defaultName,
			badge: 'Service',
			ports: service.port ? [service.port] : [3000]
		});

		return list;
	});

	// Detected port suggestions for quick click
	let portSuggestions = $derived.by<number[]>(() => {
		const portSet = new Set<number>();
		const currentTargetVal = isCustomTarget ? customTargetName : targetContainer;
		const matched = detectedTargets.find((t) => t.value === currentTargetVal);
		if (matched && matched.ports.length > 0) {
			matched.ports.forEach((p) => portSet.add(p));
		} else {
			for (const t of detectedTargets) {
				t.ports.forEach((p) => portSet.add(p));
			}
			if (service.port) portSet.add(service.port);
		}
		return Array.from(portSet);
	});

	function initFormDefaults() {
		if (detectedTargets.length > 0) {
			const first = detectedTargets[0];
			targetContainer = first.value;
			isCustomTarget = false;
			customTargetName = '';
			if (first.ports.length > 0) {
				targetPort = String(first.ports[0]);
			} else if (service.port) {
				targetPort = String(service.port);
			}
		} else {
			targetContainer = service.id || service.name;
			targetPort = String(service.port || 3000);
		}
	}

	let initializedFor = $state('');

	// Initialize once per open/editing session so live runtime polls never overwrite user input.
	$effect(() => {
		if (!open) {
			initializedFor = '';
			return;
		}
		const key = editingDomain ? `edit:${editingDomain.id}` : 'new';
		if (initializedFor === key) return;
		initializedFor = key;
		untrack(() => {
			if (editingDomain) {
				domainName = editingDomain.hostname;
				const targetVal = editingDomain.targetContainer || '';
				const matched = detectedTargets.find((t) => t.value === targetVal);
				if (matched) {
					targetContainer = targetVal;
					isCustomTarget = false;
					customTargetName = '';
				} else if (targetVal) {
					isCustomTarget = true;
					customTargetName = targetVal;
					targetContainer = '__custom__';
				} else {
					targetContainer = detectedTargets[0]?.value || service.id;
					isCustomTarget = false;
				}

				targetPort = String(editingDomain.containerPort || service.port || 3000);
				autoHttps = editingDomain.tls;
				pathPrefix = editingDomain.pathPrefix || '/';
				stripPath = !!editingDomain.stripPathPrefix;
				cors = !!editingDomain.cors;
				hsts = editingDomain.hsts !== false;
				basicAuthEnabled = !!editingDomain.basicAuth;
				basicAuthUser = editingDomain.basicAuthUser || '';
				// Stored hash is write-only: never prefill, blank means keep.
				basicAuthPass = '';
				showAdvanced = !!(editingDomain.cors || editingDomain.basicAuth);
				dnsCheckResult = editingDomain.dnsCheck || null;
			} else {
				domainName = '';
				pathPrefix = '/';
				stripPath = false;
				cors = false;
				hsts = true;
				autoHttps = true;
				basicAuthEnabled = false;
				basicAuthUser = '';
				basicAuthPass = '';
				showAdvanced = false;
				initFormDefaults();
				dnsCheckResult = null;
			}
		});
	});

	function handleTargetChange(val: string) {
		if (val === '__custom__') {
			isCustomTarget = true;
			customTargetName = '';
		} else {
			isCustomTarget = false;
			targetContainer = val;
			const matched = detectedTargets.find((t) => t.value === val);
			if (matched && matched.ports.length > 0) {
				targetPort = String(matched.ports[0]);
			}
		}
	}

	let previewUpstream = $derived(
		service.type === 'pod'
			? `pod_${service.name.replace(/^pod_/, '')}:${targetPort || '3000'}`
			: `${isCustomTarget ? customTargetName.trim() || 'custom-host' : targetContainer || service.name}:${targetPort || '3000'}`
	);

	let canSave = $derived(
		!saving &&
			Boolean(domainName.trim()) &&
			(!isCustomTarget || Boolean(customTargetName.trim())) &&
			!basicAuthIncomplete
	);

	function handleSave() {
		if (!canSave) return;

		const portNum = parseInt(targetPort, 10) || service.port || 3000;
		let cleanHost = domainName.trim().toLowerCase();
		cleanHost = cleanHost.replace(/^https?:\/\//, '');
		cleanHost = cleanHost.replace(/\/.*$/, '');
		cleanHost = cleanHost.replace(/:\d+$/, '');

		const isLocal =
			cleanHost.endsWith('.localhost') ||
			cleanHost.endsWith('.local') ||
			cleanHost === '127.0.0.1' ||
			cleanHost === '::1' ||
			cleanHost === 'localhost';
		const effectiveTarget = isCustomTarget ? customTargetName.trim() : targetContainer.trim();
		let nextDnsStatus: Domain['dnsStatus'] = isLocal
			? 'valid'
			: editingDomain?.dnsStatus || 'pending';
		if (!isLocal && dnsCheckResult && dnsCheckResult.hostname === cleanHost) {
			if (dnsCheckResult.valid) nextDnsStatus = 'valid';
			else if (dnsCheckResult.status === 'mismatch') nextDnsStatus = 'mismatch';
			else nextDnsStatus = 'pending';
		}

		const payload: Domain = {
			id: editingDomain ? editingDomain.id : generateId(),
			hostname: cleanHost,
			projectId: service.projectId,
			serviceId: service.id,
			serviceName: service.name,
			targetContainer: effectiveTarget || undefined,
			tls: autoHttps,
			status: 'active',
			proxyPort: editingDomain?.proxyPort || 8000 + Math.floor(Math.random() * 900),
			containerPort: portNum,
			publishedPort: portNum,
			pathPrefix: pathPrefix.trim() || '/',
			stripPathPrefix: pathPrefix.trim() !== '/' && pathPrefix.trim() !== '' ? stripPath : false,
			cors,
			hsts,
			basicAuth: basicAuthEnabled,
			basicAuthUser: basicAuthEnabled ? basicAuthUser : undefined,
			basicAuthPass: basicAuthEnabled ? basicAuthPass : undefined,
			hasBasicAuth: basicAuthEnabled
				? editingDomain?.hasBasicAuth || !!basicAuthPass.trim()
				: undefined,
			dnsStatus: nextDnsStatus,
			resolvedIp: dnsCheckResult?.resolvedIp || editingDomain?.resolvedIp,
			behindCloudflare: dnsCheckResult?.behindCloudflare ?? editingDomain?.behindCloudflare
		};

		onSave(payload);
	}
</script>

<Modal
	{open}
	onclose={() => {
		if (!saving) onCancel();
	}}
	size="lg"
	icon={Globe}
	title={editingDomain ? 'Edit Domain Route' : 'Add Domain Route'}
	subtitle="Configure Caddy reverse proxy routing, TLS certificates, and path rules."
>
	<!-- 1. Domain & DNS -->
	<div class="flex flex-col gap-3">
		<Field
			label="Domain Name"
			required
			description="Hostname only (e.g. app.localhost or api.example.com), without http:// or port."
		>
			<Input
				id="new-domain-host"
				bind:value={domainName}
				placeholder="e.g. app.localhost or api.example.com"
				class="text-xs"
			/>
		</Field>

		<DomainDnsValidation
			hostname={domainName}
			domainId={editingDomain?.id}
			initialDnsStatus={editingDomain?.dnsStatus}
			onvalidated={(res) => (dnsCheckResult = res)}
		/>
	</div>

	<!-- 2. Upstream Routing -->
	<div class="grid grid-cols-1 gap-4 border-t border-[var(--border-subtle)] pt-4 sm:grid-cols-2">
		<Field
			label="Target Upstream Workload"
			required
			description="Destination service or container to receive proxy traffic."
		>
			<Select
				id="target-container-select"
				value={isCustomTarget ? '__custom__' : targetContainer}
				onValueChange={(val: any) => {
					if (typeof val === 'string') handleTargetChange(val);
				}}
				options={[
					...detectedTargets.map((t) => ({
						label: `${t.label}${t.ports.length ? ' (:' + t.ports.join(', :') + ')' : ''}`,
						value: t.value
					})),
					{
						label: 'Custom Hostname / Container DNS...',
						value: '__custom__'
					}
				]}
				size="sm"
			/>
		</Field>

		<div class="flex flex-col gap-1.5">
			<Field
				label="Target Container Port"
				required
				description="Internal port where your service listens."
			>
				<Input
					id="new-domain-port"
					bind:value={targetPort}
					placeholder="3000"
					class="font-[var(--font-mono)] text-xs"
				/>
			</Field>
			{#if portSuggestions.length > 0}
				<div class="flex flex-wrap items-center gap-1.5">
					<span class="text-[11px] text-[var(--text-tertiary)]">Detected:</span>
					{#each portSuggestions as p}
						<button
							type="button"
							onclick={() => (targetPort = String(p))}
							class="cursor-pointer rounded border border-[var(--border)] bg-[var(--bg-table-header)] px-1.5 py-0.5 font-[var(--font-mono)] text-[11px] font-medium text-[var(--text-primary)] transition-colors hover:border-[var(--accent)] hover:text-[var(--accent)]"
						>
							:{p}
						</button>
					{/each}
				</div>
			{/if}
		</div>

		{#if isCustomTarget}
			<div class="sm:col-span-2">
				<Field
					label="Custom Upstream Hostname"
					required
					description="Container name or Podman network alias (e.g. uptime-kuma, arch-sandbox)."
				>
					<Input
						id="custom-target-name"
						bind:value={customTargetName}
						placeholder="e.g. uptime-kuma or arch-sandbox"
						class="font-[var(--font-mono)] text-xs"
					/>
				</Field>
			</div>
		{/if}

		<Field label="Path Prefix (Optional)" description="Route a specific path prefix (default: /).">
			<Input
				id="new-domain-path"
				bind:value={pathPrefix}
				placeholder="/"
				class="font-[var(--font-mono)] text-xs"
			/>
		</Field>

		<div class="flex items-end pb-1">
			<div
				class="flex w-full items-center justify-between gap-3 rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-table-header)] px-3 py-2"
			>
				<span class="text-xs text-[var(--text-secondary)]">Strip path prefix before proxying</span>
				<Switch
					bind:checked={stripPath}
					disabled={!pathPrefix.trim() || pathPrefix.trim() === '/'}
					size="sm"
				/>
			</div>
		</div>
	</div>

	<!-- 3. TLS & Security -->
	<div
		class="flex flex-col gap-3 rounded-[var(--radius-card)] border border-[var(--border-subtle)] bg-[var(--bg-table-header)] p-3.5"
	>
		<div class="flex items-center justify-between gap-3">
			<div class="flex flex-col gap-0.5">
				<span class="text-xs font-medium text-[var(--text-primary)]">
					Automatic HTTPS (Let's Encrypt / ZeroSSL)
				</span>
				<span class="text-[11px] text-[var(--text-tertiary)]">
					Provision and renew TLS certificates automatically via Caddy.
				</span>
			</div>
			<Switch bind:checked={autoHttps} size="sm" />
		</div>

		<div class="border-t border-[var(--border-subtle)] pt-2.5">
			<button
				type="button"
				onclick={() => (showAdvanced = !showAdvanced)}
				class="flex w-fit cursor-pointer items-center gap-1.5 border-0 bg-transparent p-0 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:text-[var(--text-primary)]"
			>
				{#if showAdvanced}
					<CaretUp size={13} />
				{:else}
					<CaretDown size={13} />
				{/if}
				<span>Advanced Caddy Settings (CORS, HSTS, Basic Auth)</span>
			</button>

			{#if showAdvanced}
				<div class="mt-3 flex flex-col gap-3">
					<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
						<Switch bind:checked={cors} size="sm" label="Allow CORS (*)" />
						<Switch bind:checked={hsts} size="sm" label="HSTS Security Preload" />
					</div>

					<div class="flex flex-col gap-2 border-t border-[var(--border-subtle)] pt-3">
						<Switch
							bind:checked={basicAuthEnabled}
							size="sm"
							label="Enable Basic Authentication (Password protect preview/staging)"
						/>

						{#if basicAuthEnabled}
							<div class="flex flex-col gap-1.5 pt-1">
								<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
									<Input bind:value={basicAuthUser} placeholder="Username" class="text-xs" />
									<PasswordInput
										bind:value={basicAuthPass}
										size="sm"
										placeholder={editingDomain?.hasBasicAuth
											? 'Leave blank to keep current'
											: 'Password'}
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
				</div>
			{/if}
		</div>
	</div>

	<!-- 4. Route Preview -->
	<div
		class="flex flex-wrap items-center justify-between gap-2 rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-shell)] px-3.5 py-2 text-xs"
	>
		<div class="flex min-w-0 flex-wrap items-center gap-1.5 font-[var(--font-mono)] text-[11.5px]">
			<Globe size={13} class="shrink-0 text-[var(--accent)]" />
			<span class="truncate text-[var(--text-primary)]">
				{domainName.trim() || 'your-domain.com'}{pathPrefix.trim() && pathPrefix.trim() !== '/'
					? pathPrefix.trim()
					: ''}
			</span>
			<span class="text-[var(--text-tertiary)]">→</span>
			<span class="font-semibold text-[var(--accent)]">{previewUpstream}</span>
		</div>
		<span class="text-[11px] text-[var(--text-tertiary)]">
			{service.type === 'pod' ? 'Pod bridge route' : 'Direct container upstream'}
		</span>
	</div>

	{#snippet footer()}
		<Button variant="secondary" size="sm" disabled={saving} onclick={onCancel}>Cancel</Button>
		<Button variant="primary" size="sm" disabled={!canSave} onclick={handleSave}>
			{#if saving}
				Saving...
			{:else}
				{editingDomain ? 'Update Route' : 'Save Domain Route'}
			{/if}
		</Button>
	{/snippet}
</Modal>
