<script lang="ts">
	import { untrack } from 'svelte';
	import { ShieldCheck, CaretDown, CaretRight } from 'phosphor-svelte';
	import {
		Badge,
		Banner,
		Button,
		Checkbox,
		CopyButton,
		Field,
		Input,
		Modal,
		Select,
		useKumoToastManager
	} from '$lib/components/ui';
	import {
		tokensApi,
		TOKEN_PERMISSION_OPTIONS,
		TOKEN_PRESET_PERMISSIONS,
		type APIToken,
		type TokenPreset
	} from '$lib/api/tokens';
	import {
		clampPermissionsToCeiling,
		PRESET_META,
		presetAllowedFor,
		ROLE_PRESET_ORDER
	} from '$lib/api/auth/presets';
	import type { PermissionKey, UserPermissions } from '$lib/api/auth/types';
	import { authStore } from '$lib/stores/auth.svelte';

	interface Props {
		open: boolean;
		projects: { id: string; name: string }[];
		origin: string;
		onclose: () => void;
		oncreated: (token: APIToken) => void;
	}

	let { open, projects, origin, onclose, oncreated }: Props = $props();

	const toast = useKumoToastManager();

	let creating = $state(false);
	let formName = $state('');
	let formPreset = $state<TokenPreset>('observer');
	let formProjectScope = $state('__all__');
	let formExpiryDays = $state('90');
	let formPerms = $state<UserPermissions>({ ...TOKEN_PRESET_PERMISSIONS.observer });
	let showCustomPerms = $state(false);

	// One-time reveal modal state
	let revealOpen = $state(false);
	let revealedRawToken = $state('');
	let revealedTokenMeta = $state<APIToken | null>(null);
	let revealClient = $state<'claude' | 'cursor' | 'antigravity'>('claude');

	const ceiling = $derived(authStore.effectivePermissions);
	const allowedPresets = $derived(ROLE_PRESET_ORDER.filter((p) => presetAllowedFor(p, ceiling)));
	const presetOptions = $derived([
		...allowedPresets.map((p) => ({ label: PRESET_META[p].tokenLabel, value: p })),
		{ label: 'Custom', value: 'custom' }
	]);

	let wasOpen = false;
	$effect(() => {
		const isOpen = open;
		if (isOpen && !wasOpen) {
			untrack(() => {
				void authStore.checkStatus().catch(() => {});
				formName = '';
				const defaultPreset = (
					allowedPresets.includes('observer') ? 'observer' : allowedPresets[0] || 'custom'
				) as TokenPreset;
				formPreset = defaultPreset;
				formProjectScope = '__all__';
				formExpiryDays = '90';
				formPerms =
					defaultPreset === 'custom'
						? clampPermissionsToCeiling(TOKEN_PRESET_PERMISSIONS.observer, ceiling)
						: { ...TOKEN_PRESET_PERMISSIONS[defaultPreset] };
				showCustomPerms = defaultPreset === 'custom';
			});
		}
		wasOpen = isOpen;
	});

	function applyPreset(preset: TokenPreset) {
		if (preset !== 'custom' && !presetAllowedFor(preset, ceiling)) return;
		formPreset = preset;
		if (preset !== 'custom') {
			formPerms = { ...TOKEN_PRESET_PERMISSIONS[preset] };
		}
	}

	function togglePermission(key: PermissionKey) {
		if (!ceiling[key]) return;
		formPerms = { ...formPerms, [key]: !formPerms[key] };
		if (key === 'canControlRuntime' && formPerms.canControlRuntime && ceiling.canAccessRuntime) {
			formPerms.canAccessRuntime = true;
		}
		formPreset = 'custom';
	}

	async function handleCreateToken() {
		const trimmed = formName.trim();
		if (trimmed.length < 2) {
			toast.add({
				title: 'Token name required',
				description: 'Enter at least 2 characters.',
				variant: 'error'
			});
			return;
		}
		creating = true;
		try {
			const expiresDays = Number(formExpiryDays);
			const res = await tokensApi.create({
				name: trimmed,
				preset: formPreset,
				permissions: formPerms,
				projectScope:
					formProjectScope && formProjectScope !== '__all__' ? formProjectScope : undefined,
				expiresInDays: expiresDays > 0 ? expiresDays : undefined
			});
			onclose();
			revealedRawToken = res.token;
			revealedTokenMeta = res.apiToken;
			revealOpen = true;
			oncreated(res.apiToken);
			toast.add({
				title: 'API token created',
				description: 'Copy it now—it will not be shown again.',
				variant: 'success'
			});
		} catch (e) {
			toast.add({
				title: 'Failed to create token',
				description: e instanceof Error ? e.message : 'Unknown error',
				variant: 'error'
			});
		} finally {
			creating = false;
		}
	}

	function closeReveal() {
		revealOpen = false;
		revealedRawToken = '';
		revealedTokenMeta = null;
		revealClient = 'claude';
	}

	const revealMcpConfig = $derived.by(() => {
		const mcpEndpoint = `${origin}/api/mcp`;
		const token = revealedRawToken || 'gp_YOUR_SCOPED_TOKEN';
		if (revealClient === 'claude') {
			return JSON.stringify(
				{
					mcpServers: {
						gopod: {
							type: 'http',
							url: mcpEndpoint,
							headers: { Authorization: `Bearer ${token}` }
						}
					}
				},
				null,
				2
			);
		}
		if (revealClient === 'cursor') {
			return JSON.stringify(
				{
					mcpServers: {
						gopod: {
							url: mcpEndpoint,
							headers: { Authorization: `Bearer ${token}` }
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
						headers: { Authorization: `Bearer ${token}` }
					}
				}
			},
			null,
			2
		);
	});
</script>

<!-- Create Token Modal -->
<Modal
	{open}
	{onclose}
	title="Create API Token"
	subtitle="Issue a scoped Bearer token for CLI or MCP clients. The secret is shown only once."
	size="lg"
>
	<div class="flex flex-col gap-4">
		<Field label="Token Name" description="A label to identify the device, agent, or workflow.">
			<Input bind:value={formName} placeholder="e.g. Laptop CLI or Claude Code" />
		</Field>

		<div class="grid gap-4 sm:grid-cols-2">
			<Select
				label="Permission Preset"
				required={true}
				value={formPreset}
				onValueChange={(v: unknown) => {
					if (v === 'observer' || v === 'operator' || v === 'sysadmin' || v === 'custom') {
						applyPreset(v);
					}
				}}
				options={presetOptions}
			/>

			<Select
				label="Expiration"
				required={true}
				value={formExpiryDays}
				onValueChange={(v: unknown) => {
					if (typeof v === 'string') formExpiryDays = v;
				}}
				options={[
					{ label: '7 days', value: '7' },
					{ label: '30 days', value: '30' },
					{ label: '90 days', value: '90' },
					{ label: '1 year', value: '365' },
					{ label: 'Never expires', value: '0' }
				]}
			/>
		</div>

		<Select
			label="Project Scope"
			required={false}
			value={formProjectScope}
			onValueChange={(v: unknown) => {
				if (typeof v === 'string') formProjectScope = v;
			}}
			options={[
				{ label: 'All accessible projects', value: '__all__' },
				...projects.map((p) => ({ label: `${p.name} (${p.id})`, value: p.id }))
			]}
		/>

		<div class="rounded-lg border border-[var(--border)] bg-[var(--bg-panel)]">
			<button
				type="button"
				class="flex w-full items-center justify-between px-3 py-2.5 text-left text-[13px] font-medium text-[var(--text-primary)]"
				onclick={() => (showCustomPerms = !showCustomPerms)}
			>
				<span class="flex items-center gap-2">
					<ShieldCheck size={15} class="text-[var(--text-secondary)]" />
					Customize permissions
				</span>
				{#if showCustomPerms}
					<CaretDown size={14} />
				{:else}
					<CaretRight size={14} />
				{/if}
			</button>
			{#if showCustomPerms}
				<div class="grid gap-2 border-t border-[var(--border-subtle)] p-3 sm:grid-cols-2">
					{#each TOKEN_PERMISSION_OPTIONS as opt (opt.key)}
						{@const checked = formPerms[opt.key]}
						{@const allowed = Boolean(ceiling[opt.key])}
						<label
							class="flex items-start gap-2.5 rounded-md border px-2.5 py-2 text-[13px] transition-colors {!allowed
								? 'cursor-not-allowed border-transparent opacity-55'
								: checked
									? 'cursor-pointer border-[var(--accent)]/40 bg-[var(--bg-surface)]'
									: 'cursor-pointer border-transparent hover:bg-[var(--bg-surface)]/60'}"
						>
							<Checkbox
								{checked}
								disabled={!allowed}
								onCheckedChange={() => togglePermission(opt.key)}
								class="mt-0.5 shrink-0"
							/>
							<div class="flex min-w-0 flex-col gap-0.5">
								<span class="flex items-center gap-1.5 font-medium text-[var(--text-primary)]">
									{opt.label}
									{#if opt.sensitive}
										<Badge variant="error">Sensitive</Badge>
									{/if}
								</span>
								<span class="text-xs leading-snug text-[var(--text-tertiary)]">
									{#if allowed}
										{opt.hint}
									{:else if opt.key === 'canExecContainers'}
										{#if authStore.user?.role === 'admin'}
											Explicit opt-in — enable on your account in
											<a
												href="/access"
												class="text-[var(--accent)] hover:underline"
												onclick={onclose}
											>
												Access Control
											</a>
											first.
										{:else}
											Not granted on your account — ask an administrator to enable it in Access
											Control.
										{/if}
									{:else}
										Not granted on your account
									{/if}
								</span>
							</div>
						</label>
					{/each}
				</div>
			{/if}
		</div>
	</div>

	{#snippet footer()}
		<Button variant="secondary" size="sm" onclick={onclose}>Cancel</Button>
		<Button variant="primary" size="sm" disabled={creating} onclick={handleCreateToken}>
			{creating ? 'Creating...' : 'Create Token'}
		</Button>
	{/snippet}
</Modal>

<!-- One-Time Reveal Modal -->
<Modal
	open={revealOpen}
	onclose={closeReveal}
	title="Copy Your New API Token"
	subtitle="For security, this plaintext token is displayed only once and is stored as a SHA-256 hash."
	size="md"
>
	<div class="flex flex-col gap-4">
		<Banner variant="alert" size="sm">
			Store this token in a password manager or your CLI config now. You will not be able to view it
			again after closing this dialog.
		</Banner>

		<div class="flex flex-col gap-1.5">
			<span class="text-xs font-medium text-[var(--text-secondary)]">
				{revealedTokenMeta?.name || 'API Token'}
			</span>
			<div
				class="flex items-center gap-2 rounded-lg border border-[var(--border)] bg-[var(--bg-panel)] p-2.5"
			>
				<code class="flex-1 font-mono text-[13px] break-all text-[var(--text-primary)]">
					{revealedRawToken}
				</code>
				<CopyButton text={revealedRawToken} variant="button" label="Copy" />
			</div>
		</div>

		<div class="flex flex-col gap-1.5">
			<span class="text-xs font-medium text-[var(--text-secondary)]">Quick CLI Login</span>
			<div
				class="flex items-center justify-between gap-2 rounded-lg border border-[var(--border)] bg-[var(--bg-panel)] px-3 py-2"
			>
				<code class="truncate font-mono text-xs text-[var(--text-secondary)]">
					gopod login --url {origin} --token {revealedRawToken}
				</code>
				<CopyButton
					text={`gopod login --url ${origin} --token ${revealedRawToken}`}
					variant="icon"
					title="Copy CLI login command"
				/>
			</div>
		</div>

		<div class="flex flex-col gap-2">
			<div class="flex flex-wrap items-center justify-between gap-2">
				<span class="text-xs font-medium text-[var(--text-secondary)]">MCP Client Config</span>
				<div
					class="flex items-center gap-1 rounded-md border border-[var(--border)] bg-[var(--bg-panel)] p-0.5"
				>
					{#each [{ id: 'claude', label: 'Claude Code' }, { id: 'cursor', label: 'Cursor' }, { id: 'antigravity', label: 'Antigravity' }] as client (client.id)}
						<button
							type="button"
							class="min-h-[28px] rounded px-2.5 text-xs font-medium transition-colors {revealClient ===
							client.id
								? 'bg-[var(--bg-surface)] text-[var(--text-primary)]'
								: 'text-[var(--text-tertiary)] hover:text-[var(--text-primary)]'}"
							onclick={() => (revealClient = client.id as 'claude' | 'cursor' | 'antigravity')}
						>
							{client.label}
						</button>
					{/each}
				</div>
			</div>
			<div class="relative rounded-lg border border-[var(--border)] bg-[var(--bg-panel)] p-3">
				<div class="absolute top-2 right-2">
					<CopyButton text={revealMcpConfig} variant="chip" label="Copy Config" />
				</div>
				<pre
					class="overflow-x-auto pr-24 font-mono text-[12px] leading-relaxed text-[var(--text-primary)]">{revealMcpConfig}</pre>
			</div>
		</div>
	</div>

	{#snippet footer()}
		<Button variant="primary" size="sm" onclick={closeReveal}>Done</Button>
	{/snippet}
</Modal>
