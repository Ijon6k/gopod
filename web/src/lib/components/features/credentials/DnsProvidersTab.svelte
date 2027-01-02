<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import type { DNSProvider, DNSProviderType } from '$lib/api/dns/types';
	import { formatTimeAgo } from '$lib/utils/format';
	import {
		Badge,
		Button,
		ConfirmDialog,
		Field,
		Input,
		LayerCard,
		Modal,
		PasswordInput,
		Select,
		Table,
		TableBody,
		TableCell,
		TableHead,
		TableHeader,
		TableRow
	} from '$lib/components/ui';
	import { useKumoToastManager } from 'kumo-svelte';
	import { errorToastOptions } from '$lib/utils/toast';
	import {
		CaretDown,
		CheckCircle,
		CircleNotch,
		Globe,
		PencilSimple,
		Plus,
		Trash
	} from 'phosphor-svelte';

	const toast = useKumoToastManager();

	const providerOptions: { label: string; value: DNSProviderType }[] = [
		{ label: 'Cloudflare', value: 'cloudflare' },
		{ label: 'Hetzner DNS', value: 'hetzner' },
		{ label: 'DigitalOcean', value: 'digitalocean' },
		{ label: 'Porkbun', value: 'porkbun' },
		{ label: 'AWS Route53', value: 'route53' },
		{ label: 'Custom Webhook API', value: 'webhook' }
	];

	const setupGuides: Record<DNSProviderType, string[]> = {
		cloudflare: [
			'Open Cloudflare Dashboard → My Profile → API Tokens → Create Token.',
			'Start from the "Edit zone DNS" template (Zone → DNS → Edit, Zone → Zone → Read).',
			'Restrict Zone Resources to the domain(s) managed by GoPod, then paste the token below.'
		],
		hetzner: [
			'Open Hetzner DNS Console → Security → API Tokens.',
			'Generate a token with write access to your DNS zones.',
			'Paste the token below as API Token.'
		],
		digitalocean: [
			'Open DigitalOcean Control Panel → API → Generate New Token.',
			'Grant Read and Write scopes for your domains.',
			'Paste the personal access token below.'
		],
		porkbun: [
			'Open Porkbun → Account → API Access and create an API key pair.',
			'Enable "API Access" on each domain you want GoPod to sync.',
			'Paste both API Key and Secret API Key below.'
		],
		route53: [
			'Create an IAM user/policy with route53:ListHostedZones and route53:ChangeResourceRecordSets.',
			'Generate an Access Key ID and Secret Access Key.',
			'Leave Region as us-east-1 (Route53 global control plane).'
		],
		webhook: [
			'Provide an HTTP/HTTPS endpoint accepting JSON POST requests with action: validate | list_zones | upsert | delete.',
			'Optionally set a Bearer/custom auth header and an HMAC-SHA256 signing secret (sent via X-GoPod-Signature-256).'
		]
	};

	let providers = $state<DNSProvider[]>([]);
	let isLoading = $state(true);
	let testingId = $state<string | null>(null);
	let deletingTarget = $state<DNSProvider | null>(null);
	let isDeleting = $state(false);

	// Modal state
	let modalOpen = $state(false);
	let editing = $state<DNSProvider | null>(null);
	let showGuide = $state(true);
	let isSaving = $state(false);

	let name = $state('');
	let providerType = $state<DNSProviderType>('cloudflare');
	let apiToken = $state('');
	let apiKey = $state('');
	let secretKey = $state('');
	let region = $state('us-east-1');
	let webhookUrl = $state('');
	let authHeader = $state('');
	let signingSecret = $state('');

	async function loadProviders() {
		isLoading = true;
		try {
			providers = await api.dns.list();
		} catch (err: unknown) {
			toast.add(
				errorToastOptions(
					'Failed to load DNS providers',
					err instanceof Error ? err.message : undefined
				)
			);
		} finally {
			isLoading = false;
		}
	}

	onMount(() => {
		void loadProviders();
	});

	function openCreate() {
		editing = null;
		name = '';
		providerType = 'cloudflare';
		apiToken = '';
		apiKey = '';
		secretKey = '';
		region = 'us-east-1';
		webhookUrl = '';
		authHeader = '';
		signingSecret = '';
		showGuide = true;
		modalOpen = true;
	}

	function openEdit(p: DNSProvider) {
		editing = p;
		name = p.name;
		providerType = (p.providerType as DNSProviderType) || 'cloudflare';
		apiToken = '';
		apiKey = '';
		secretKey = '';
		region = p.config?.region || 'us-east-1';
		webhookUrl = p.config?.url || '';
		authHeader = p.config?.authHeader || '';
		signingSecret = '';
		showGuide = false;
		modalOpen = true;
	}

	async function handleSave() {
		if (!name.trim() || isSaving) return;
		const credentials: Record<string, string> = {};
		const config: Record<string, string> = {};
		if (
			providerType === 'cloudflare' ||
			providerType === 'hetzner' ||
			providerType === 'digitalocean'
		) {
			if (apiToken.trim()) credentials.apiToken = apiToken.trim();
		} else if (providerType === 'porkbun') {
			if (apiKey.trim()) credentials.apiKey = apiKey.trim();
			if (secretKey.trim()) credentials.secretApiKey = secretKey.trim();
		} else if (providerType === 'route53') {
			if (apiKey.trim()) credentials.accessKeyId = apiKey.trim();
			if (secretKey.trim()) credentials.secretAccessKey = secretKey.trim();
			config.region = region.trim() || 'us-east-1';
		} else if (providerType === 'webhook') {
			config.url = webhookUrl.trim();
			if (authHeader.trim()) config.authHeader = authHeader.trim();
			if (apiToken.trim()) credentials.authToken = apiToken.trim();
			if (signingSecret.trim()) credentials.signingSecret = signingSecret.trim();
		}

		isSaving = true;
		try {
			if (editing) {
				await api.dns.update(editing.id, {
					name: name.trim(),
					providerType,
					credentials,
					config
				});
				toast.add({ title: 'DNS provider updated', variant: 'success' });
			} else {
				await api.dns.create({
					name: name.trim(),
					providerType,
					credentials,
					config
				});
				toast.add({ title: 'DNS provider added', variant: 'success' });
			}
			modalOpen = false;
			await loadProviders();
		} catch (err: unknown) {
			toast.add(
				errorToastOptions(
					editing ? 'Update failed' : 'Create failed',
					err instanceof Error ? err.message : undefined
				)
			);
		} finally {
			isSaving = false;
		}
	}

	async function handleTest(p: DNSProvider) {
		if (testingId) return;
		testingId = p.id;
		try {
			const res = await api.dns.test(p.id);
			if (res.ok) {
				toast.add({
					title: 'Connection verified',
					description: `${p.name} responded successfully.`,
					variant: 'success'
				});
			} else {
				toast.add(
					errorToastOptions('Connection failed', res.error || 'Provider rejected credentials')
				);
			}
		} catch (err: unknown) {
			toast.add(
				errorToastOptions('Connection test failed', err instanceof Error ? err.message : undefined)
			);
		} finally {
			testingId = null;
		}
	}

	async function confirmDelete() {
		if (!deletingTarget || isDeleting) return;
		isDeleting = true;
		try {
			await api.dns.delete(deletingTarget.id);
			toast.add({ title: 'DNS provider removed', variant: 'default' });
			await loadProviders();
		} catch (err: unknown) {
			toast.add(errorToastOptions('Delete failed', err instanceof Error ? err.message : undefined));
		} finally {
			deletingTarget = null;
			isDeleting = false;
		}
	}

	function providerLabel(t: string): string {
		return providerOptions.find((o) => o.value === t)?.label ?? t;
	}
</script>

<div class="flex flex-col gap-4">
	<div
		class="flex flex-wrap items-center justify-between gap-3 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-surface)] p-3.5 text-xs text-[var(--text-secondary)]"
	>
		<div class="flex items-start gap-3">
			<div
				class="mt-0.5 shrink-0 rounded-[var(--radius-sm)] bg-[var(--accent-muted)] p-1.5 text-[var(--accent)]"
			>
				<Globe size={15} />
			</div>
			<div class="flex flex-col gap-0.5">
				<span class="font-semibold text-[var(--text-primary)]">Agnostic DNS providers</span>
				<span class="text-[var(--text-tertiary)]">
					Connect Cloudflare, Hetzner, DigitalOcean, Porkbun, AWS Route53, or a custom webhook API
					to auto-sync DNS records when configuring domains.
				</span>
			</div>
		</div>

		<Button variant="primary" size="sm" onclick={openCreate}>
			<Plus size={14} /> Add DNS provider
		</Button>
	</div>

	<LayerCard class="overflow-hidden p-0">
		<div class="w-full overflow-x-auto md:overflow-x-visible">
			<Table class="w-full text-left text-[13px]">
				<TableHeader
					class="sticky top-0 z-20 border-b border-[var(--border)] bg-[var(--bg-table-header)]"
				>
					<TableRow>
						<TableHead class="px-4 py-3 text-[12px] font-semibold text-[var(--text-tertiary)]">
							Name
						</TableHead>
						<TableHead class="px-4 py-3 text-[12px] font-semibold text-[var(--text-tertiary)]">
							Provider
						</TableHead>
						<TableHead class="px-4 py-3 text-[12px] font-semibold text-[var(--text-tertiary)]">
							Updated
						</TableHead>
						<TableHead
							class="px-4 py-3 text-right text-[12px] font-semibold text-[var(--text-tertiary)]"
						>
							Actions
						</TableHead>
					</TableRow>
				</TableHeader>
				<TableBody class="divide-y divide-[var(--border-subtle)]">
					{#if isLoading}
						<TableRow>
							<TableCell
								colspan={4}
								class="px-4 py-8 text-center text-xs text-[var(--text-tertiary)]"
							>
								<CircleNotch size={15} class="mr-1.5 inline animate-spin" /> Loading DNS providers...
							</TableCell>
						</TableRow>
					{:else if providers.length === 0}
						<TableRow>
							<TableCell
								colspan={4}
								class="px-4 py-8 text-center text-xs text-[var(--text-tertiary)]"
							>
								No DNS providers configured yet. Add one to enable automatic DNS record sync.
							</TableCell>
						</TableRow>
					{:else}
						{#each providers as p (p.id)}
							<TableRow class="hover:bg-[var(--bg-table-row-alt)]">
								<TableCell class="px-4 py-3 font-medium text-[var(--text-primary)]">
									{p.name}
								</TableCell>
								<TableCell class="px-4 py-3">
									<Badge variant="neutral">{providerLabel(p.providerType)}</Badge>
								</TableCell>
								<TableCell class="px-4 py-3 text-xs text-[var(--text-tertiary)]">
									{formatTimeAgo(p.updatedAt)}
								</TableCell>
								<TableCell class="px-4 py-3 text-right">
									<div class="inline-flex items-center gap-1">
										<button
											type="button"
											onclick={() => handleTest(p)}
											disabled={testingId === p.id}
											class="flex h-7 w-7 cursor-pointer items-center justify-center rounded p-1.5 text-[var(--text-tertiary)] hover:text-[var(--status-green)] disabled:opacity-50"
											title="Test connection"
											aria-label="Test connection for {p.name}"
										>
											{#if testingId === p.id}
												<CircleNotch size={14} class="animate-spin" />
											{:else}
												<CheckCircle size={14} />
											{/if}
										</button>
										<button
											type="button"
											onclick={() => openEdit(p)}
											class="flex h-7 w-7 cursor-pointer items-center justify-center rounded p-1.5 text-[var(--text-tertiary)] hover:text-[var(--text-primary)]"
											title="Edit provider"
											aria-label="Edit {p.name}"
										>
											<PencilSimple size={14} />
										</button>
										<button
											type="button"
											onclick={() => (deletingTarget = p)}
											class="flex h-7 w-7 cursor-pointer items-center justify-center rounded p-1.5 text-[var(--status-red)]"
											title="Delete provider"
											aria-label="Delete {p.name}"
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
</div>

<Modal
	open={modalOpen}
	onclose={() => (modalOpen = false)}
	title={editing ? 'Edit DNS provider' : 'Add DNS provider'}
	subtitle="Credentials are encrypted at rest with AES-256-GCM"
	icon={Globe}
	size="md"
>
	<div class="flex flex-col gap-4">
		<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
			<Field label="Display name" required>
				<Input bind:value={name} placeholder="Primary Cloudflare" disabled={isSaving} />
			</Field>
			<Field label="Provider" required>
				<Select bind:value={providerType} items={providerOptions} disabled={isSaving} />
			</Field>
		</div>

		{#if providerType === 'cloudflare' || providerType === 'hetzner' || providerType === 'digitalocean'}
			<PasswordInput
				id="dns-api-token"
				label="API Token"
				bind:value={apiToken}
				placeholder={editing ? 'Leave blank to keep stored token' : 'Paste API token'}
				class="font-mono text-xs"
				required={!editing}
				disabled={isSaving}
			/>
		{:else if providerType === 'porkbun'}
			<PasswordInput
				id="dns-porkbun-key"
				label="API Key"
				bind:value={apiKey}
				placeholder={editing ? 'Leave blank to keep stored key' : 'pk1_...'}
				class="font-mono text-xs"
				required={!editing}
				disabled={isSaving}
			/>
			<PasswordInput
				id="dns-porkbun-secret"
				label="Secret API Key"
				bind:value={secretKey}
				placeholder={editing ? 'Leave blank to keep stored secret' : 'sk1_...'}
				class="font-mono text-xs"
				required={!editing}
				disabled={isSaving}
			/>
		{:else if providerType === 'route53'}
			<PasswordInput
				id="dns-r53-key"
				label="AWS Access Key ID"
				bind:value={apiKey}
				placeholder={editing ? 'Leave blank to keep stored key' : 'AKIA...'}
				class="font-mono text-xs"
				required={!editing}
				disabled={isSaving}
			/>
			<PasswordInput
				id="dns-r53-secret"
				label="AWS Secret Access Key"
				bind:value={secretKey}
				placeholder={editing ? 'Leave blank to keep stored secret' : 'Secret key'}
				class="font-mono text-xs"
				required={!editing}
				disabled={isSaving}
			/>
			<Field label="AWS Region">
				<Input
					bind:value={region}
					placeholder="us-east-1"
					class="font-mono text-xs"
					disabled={isSaving}
				/>
			</Field>
		{:else if providerType === 'webhook'}
			<Field label="Webhook URL" required>
				<Input
					bind:value={webhookUrl}
					placeholder="https://dns-bridge.example.com/hook"
					class="font-mono text-xs"
					disabled={isSaving}
				/>
			</Field>
			<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
				<Field label="Auth header (optional)">
					<Input
						bind:value={authHeader}
						placeholder="Authorization"
						class="font-mono text-xs"
						disabled={isSaving}
					/>
				</Field>
				<PasswordInput
					id="dns-wh-token"
					label="Auth token (optional)"
					bind:value={apiToken}
					placeholder={editing ? 'Leave blank to keep' : 'Bearer token'}
					class="font-mono text-xs"
					disabled={isSaving}
				/>
			</div>
			<PasswordInput
				id="dns-wh-secret"
				label="HMAC signing secret (optional)"
				bind:value={signingSecret}
				placeholder={editing ? 'Leave blank to keep' : 'Used for X-GoPod-Signature-256'}
				class="font-mono text-xs"
				disabled={isSaving}
			/>
		{/if}

		<!-- Collapsible Provider Setup Guide -->
		<div
			class="rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)]"
		>
			<button
				type="button"
				class="flex w-full cursor-pointer items-center justify-between px-3 py-2 text-left text-xs font-medium text-[var(--text-primary)]"
				onclick={() => (showGuide = !showGuide)}
			>
				<span>Setup guide — {providerLabel(providerType)}</span>
				<CaretDown
					size={13}
					class={showGuide ? 'rotate-180 transition-transform' : 'transition-transform'}
				/>
			</button>
			{#if showGuide}
				<ol
					class="m-0 flex flex-col gap-1.5 border-t border-[var(--border-subtle)] px-5 py-2.5 text-[11px] leading-relaxed text-[var(--text-secondary)]"
				>
					{#each setupGuides[providerType] as step (step)}
						<li>{step}</li>
					{/each}
				</ol>
			{/if}
		</div>
	</div>

	{#snippet footer()}
		<Button variant="secondary" size="sm" disabled={isSaving} onclick={() => (modalOpen = false)}>
			Cancel
		</Button>
		<Button variant="primary" size="sm" disabled={isSaving || !name.trim()} onclick={handleSave}>
			{#if isSaving}
				<CircleNotch size={13} class="animate-spin" /> Saving...
			{:else}
				{editing ? 'Save changes' : 'Add provider'}
			{/if}
		</Button>
	{/snippet}
</Modal>

<ConfirmDialog
	open={deletingTarget !== null}
	title="Delete DNS provider?"
	description={`Remove "${deletingTarget?.name ?? ''}"? Existing DNS records at the provider are not modified.`}
	confirmText="Delete provider"
	variant="danger"
	isConfirming={isDeleting}
	oncancel={() => (deletingTarget = null)}
	onconfirm={confirmDelete}
/>
