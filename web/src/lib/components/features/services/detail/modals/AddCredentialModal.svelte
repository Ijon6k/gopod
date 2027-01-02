<script lang="ts">
	import { dataStore } from '$lib/data';
	import { api } from '$lib/api';
	import { sshKeySchema, registrySchema, gitTokenSchema } from '$lib/schemas';
	import {
		Button,
		Input,
		CopyButton,
		Field,
		Select,
		PasswordInput,
		Modal
	} from '$lib/components/ui';
	import { Key, Package, ArrowsClockwise, GitBranch, ShieldCheck } from 'phosphor-svelte';

	export type CredentialModalMode = 'ssh' | 'registry' | 'git' | 'secret';

	interface Props {
		open?: boolean;
		initialTab?: CredentialModalMode;
		onclose?: () => void;
		oncreated?: (type: CredentialModalMode, id: string) => void;
	}

	let { open = $bindable(false), initialTab = 'ssh', onclose, oncreated }: Props = $props();

	let mode = $state<CredentialModalMode>('ssh');
	let errorMessage = $state('');
	let isGenerating = $state(false);
	let isSaving = $state(false);

	// SSH Form
	let keyName = $state('');
	let keyType = $state<'ed25519' | 'rsa'>('ed25519');
	let generatedPublicKey = $state('');
	let generatedPrivateKey = $state('');
	let generatedFingerprint = $state('');

	// Registry Form
	type RegistryPreset = 'docker.io' | 'ghcr.io' | 'quay.io' | 'registry.gitlab.com' | 'custom';
	let regName = $state('');
	let regPreset = $state<RegistryPreset>('ghcr.io');
	let regUrl = $state('ghcr.io');
	let regUsername = $state('');
	let regToken = $state('');

	// Git token form
	let gitName = $state('');
	let gitProvider = $state<'github' | 'gitlab' | 'gitea' | 'forgejo' | 'custom'>('github');
	let gitBaseUrl = $state('');
	let gitUsername = $state('x-access-token');
	let gitToken = $state('');

	// Podman secret form
	let secretName = $state('');
	let secretValue = $state('');

	const registryTokenPlaceholder = $derived(
		regPreset === 'docker.io'
			? 'dckr_pat_...'
			: regPreset === 'ghcr.io'
				? 'ghp_... (read:packages)'
				: regPreset === 'registry.gitlab.com'
					? 'glpat-... (read_registry)'
					: 'Registry password or access token'
	);

	function applyRegistryPreset(preset: RegistryPreset) {
		regPreset = preset;
		if (preset === 'custom') {
			if (
				regUrl === 'docker.io' ||
				regUrl === 'ghcr.io' ||
				regUrl === 'quay.io' ||
				regUrl === 'registry.gitlab.com'
			) {
				regUrl = '';
			}
		} else {
			regUrl = preset;
		}
	}

	function normalizeRegistryHost(raw: string): string {
		return raw
			.trim()
			.replace(/^https?:\/\//i, '')
			.replace(/\/+$/, '');
	}

	function applyProviderDefaults(provider: 'github' | 'gitlab' | 'gitea' | 'forgejo' | 'custom') {
		gitProvider = provider;
		if (provider === 'github') gitUsername = 'x-access-token';
		else if (provider === 'gitlab' || provider === 'gitea' || provider === 'forgejo')
			gitUsername = 'oauth2';
		else gitUsername = '';
	}

	async function generateRealKey() {
		isGenerating = true;
		errorMessage = '';
		try {
			const res = await api.credentials.sshKeys.generate(keyName.trim() || 'deploy-key');
			generatedPublicKey = res.publicKey;
			generatedPrivateKey = res.privateKey || '';
			generatedFingerprint = res.fingerprint;
		} catch (err: any) {
			errorMessage = err.message || 'Failed to generate real SSH keypair';
		} finally {
			isGenerating = false;
		}
	}

	$effect(() => {
		if (open) {
			mode = initialTab;
			errorMessage = '';
			if (!generatedPublicKey && mode === 'ssh') {
				generateRealKey();
			}
		}
	});

	async function handleSaveSSH() {
		errorMessage = '';
		const validation = sshKeySchema.safeParse({
			name: keyName.trim(),
			publicKey: generatedPublicKey,
			privateKey: generatedPrivateKey,
			type: keyType
		});

		if (!validation.success) {
			errorMessage = validation.error.issues[0]?.message || 'Validation error';
			return;
		}

		isSaving = true;
		try {
			const created = await dataStore.addSSHKey({
				name: keyName.trim(),
				publicKey: generatedPublicKey,
				privateKey: generatedPrivateKey,
				fingerprint: generatedFingerprint,
				type: keyType
			});
			open = false;
			oncreated?.('ssh', created.id);
			onclose?.();
			keyName = '';
			generatedPublicKey = '';
		} catch (err: any) {
			errorMessage = err.message || 'Failed to save SSH key';
		} finally {
			isSaving = false;
		}
	}

	async function handleSaveRegistry() {
		errorMessage = '';
		const cleanHost = normalizeRegistryHost(regUrl);
		const validation = registrySchema.safeParse({
			name: regName.trim(),
			url: cleanHost,
			username: regUsername.trim(),
			token: regToken.trim()
		});

		if (!validation.success) {
			errorMessage = validation.error.issues[0]?.message || 'Validation error';
			return;
		}

		isSaving = true;
		try {
			const created = await dataStore.addRegistry({
				name: regName.trim(),
				url: cleanHost,
				username: regUsername.trim(),
				token: regToken.trim()
			});
			open = false;
			oncreated?.('registry', created.id);
			onclose?.();
			regName = '';
			regUsername = '';
			regToken = '';
		} catch (err: any) {
			errorMessage = err.message || 'Failed to save container registry';
		} finally {
			isSaving = false;
		}
	}

	async function handleSaveGitToken() {
		errorMessage = '';
		const validation = gitTokenSchema.safeParse({
			name: gitName.trim(),
			provider: gitProvider,
			baseUrl: gitBaseUrl.trim() || undefined,
			username: gitUsername.trim(),
			token: gitToken.trim()
		});

		if (!validation.success) {
			errorMessage = validation.error.issues[0]?.message || 'Validation error';
			return;
		}

		isSaving = true;
		try {
			const created = await dataStore.addGitToken({
				name: gitName.trim(),
				provider: gitProvider,
				baseUrl: gitBaseUrl.trim() || undefined,
				username: gitUsername.trim(),
				token: gitToken.trim()
			});
			open = false;
			oncreated?.('git', created.id);
			onclose?.();
			gitName = '';
			gitBaseUrl = '';
			gitToken = '';
		} catch (err: any) {
			errorMessage = err.message || 'Failed to save Git access token';
		} finally {
			isSaving = false;
		}
	}

	async function handleSaveSecret() {
		errorMessage = '';
		const name = secretName.trim();
		if (!name) {
			errorMessage = 'Secret name is required.';
			return;
		}
		if (!/^[a-zA-Z0-9][a-zA-Z0-9_.-]*$/.test(name)) {
			errorMessage = 'Use only letters, numbers, underscores, dots, or hyphens.';
			return;
		}
		if (!secretValue) {
			errorMessage = 'Secret value is required.';
			return;
		}

		isSaving = true;
		try {
			const created = await dataStore.addSecret(name, secretValue);
			open = false;
			oncreated?.('secret', created.id);
			onclose?.();
			secretName = '';
			secretValue = '';
		} catch (err: any) {
			errorMessage = err.message || 'Failed to create Podman secret';
		} finally {
			isSaving = false;
		}
	}

	function handleClose() {
		open = false;
		onclose?.();
	}

	const modalTitle = $derived(
		mode === 'ssh'
			? 'Add SSH Deploy Key'
			: mode === 'registry'
				? 'Add Container Registry'
				: mode === 'git'
					? 'Add Git Access Token'
					: 'Add Podman Secret'
	);

	const modalSubtitle = $derived(
		mode === 'ssh'
			? 'Generate an Ed25519 deploy key for read-only repository cloning.'
			: mode === 'registry'
				? 'Store credentials to pull private images from any OCI container registry.'
				: mode === 'git'
					? 'Authenticate HTTPS clones using a personal access token.'
					: 'Store an encrypted secret that can be mounted securely into containers.'
	);

	const modalIcon = $derived(
		mode === 'ssh' ? Key : mode === 'registry' ? Package : mode === 'git' ? GitBranch : ShieldCheck
	);
</script>

{#snippet modalFooter()}
	<Button variant="ghost" size="sm" onclick={handleClose} disabled={isSaving}>Cancel</Button>
	{#if mode === 'ssh'}
		<Button
			variant="primary"
			size="sm"
			disabled={!keyName.trim() || !generatedPublicKey || isSaving}
			onclick={handleSaveSSH}
		>
			{isSaving ? 'Saving…' : 'Save SSH Key'}
		</Button>
	{:else if mode === 'registry'}
		<Button
			variant="primary"
			size="sm"
			disabled={!regName.trim() || !regUrl.trim() || !regUsername.trim() || isSaving}
			onclick={handleSaveRegistry}
		>
			{isSaving ? 'Saving…' : 'Save Registry'}
		</Button>
	{:else if mode === 'git'}
		<Button
			variant="primary"
			size="sm"
			disabled={!gitName.trim() || !gitToken.trim() || isSaving}
			onclick={handleSaveGitToken}
		>
			{isSaving ? 'Saving…' : 'Save Git Token'}
		</Button>
	{:else}
		<Button
			variant="primary"
			size="sm"
			disabled={!secretName.trim() || !secretValue || isSaving}
			onclick={handleSaveSecret}
		>
			{isSaving ? 'Saving…' : 'Create Secret'}
		</Button>
	{/if}
{/snippet}

<Modal
	{open}
	onclose={handleClose}
	title={modalTitle}
	subtitle={modalSubtitle}
	icon={modalIcon}
	size="md"
	footer={modalFooter}
>
	{#if errorMessage}
		<div
			class="rounded-[var(--radius-sm)] border border-[var(--status-red)]/30 bg-[var(--status-red-muted)] p-2.5 text-xs text-[var(--status-red)]"
		>
			{errorMessage}
		</div>
	{/if}

	{#if mode === 'ssh'}
		<Field label="Key Name" required>
			<Input
				id="ssh-key-name"
				bind:value={keyName}
				placeholder="e.g. GitHub Production or GitLab Work"
				class="text-xs"
			/>
		</Field>

		<div class="flex flex-col gap-1.5">
			<div class="flex items-center justify-between">
				<span class="text-xs font-medium text-[var(--text-secondary)]">Public Key (Ed25519)</span>
				<div class="flex items-center gap-2">
					<button
						type="button"
						onclick={generateRealKey}
						disabled={isGenerating}
						class="flex cursor-pointer items-center gap-1 border-0 bg-transparent p-0 text-[11px] text-[var(--accent)] hover:underline"
						title="Generate new keypair"
					>
						<ArrowsClockwise size={12} class={isGenerating ? 'animate-spin' : ''} />
						<span>{isGenerating ? 'Generating…' : 'Regenerate'}</span>
					</button>
					<CopyButton text={generatedPublicKey} label="Copy" variant="inline" />
				</div>
			</div>
			<div
				class="rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-surface)] p-2.5 text-[11px] font-[var(--font-mono)] break-all text-[var(--text-secondary)] select-all"
			>
				{generatedPublicKey ||
					(isGenerating ? 'Generating Ed25519 keypair…' : 'Click regenerate to create key')}
			</div>
			{#if generatedFingerprint}
				<div class="text-[10px] font-[var(--font-mono)] text-[var(--text-tertiary)]">
					Fingerprint: {generatedFingerprint}
				</div>
			{/if}
			<span class="text-[11px] text-[var(--text-tertiary)]">
				Add this public key to your repository under Settings → Deploy Keys (read-only access).
			</span>
		</div>
	{:else if mode === 'registry'}
		<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
			<Field label="Display Name" required>
				<Input
					id="reg-name"
					bind:value={regName}
					placeholder="e.g. GitHub Personal"
					class="text-xs"
				/>
			</Field>

			<Select
				label="Provider Preset"
				value={regPreset}
				onValueChange={(val) => {
					if (
						val === 'docker.io' ||
						val === 'ghcr.io' ||
						val === 'quay.io' ||
						val === 'registry.gitlab.com' ||
						val === 'custom'
					) {
						applyRegistryPreset(val);
					}
				}}
				options={[
					{ label: 'GitHub (GHCR)', value: 'ghcr.io' },
					{ label: 'Docker Hub', value: 'docker.io' },
					{ label: 'Quay.io', value: 'quay.io' },
					{ label: 'GitLab Registry', value: 'registry.gitlab.com' },
					{ label: 'Custom Registry', value: 'custom' }
				]}
				size="sm"
			/>
		</div>

		<Field
			label="Registry Host"
			description="Enter any registry hostname or host:port (https:// is stripped automatically)."
			required
		>
			<Input
				id="reg-host"
				bind:value={regUrl}
				placeholder="e.g. ghcr.io or registry.example.com:5000"
				class="text-xs font-[var(--font-mono)]"
			/>
		</Field>

		<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
			<Field label="Username" required>
				<Input
					id="reg-username"
					bind:value={regUsername}
					placeholder="username or org"
					autocomplete="off"
					class="text-xs"
				/>
			</Field>

			<Field label="Password or Access Token">
				<PasswordInput
					id="reg-token"
					bind:value={regToken}
					placeholder={registryTokenPlaceholder}
					autocomplete="new-password"
					size="sm"
					class="text-xs font-[var(--font-mono)]"
				/>
			</Field>
		</div>
	{:else if mode === 'git'}
		<Field label="Token Name" required>
			<Input
				id="git-token-name"
				bind:value={gitName}
				placeholder="e.g. GitHub deploy token"
				class="text-xs"
			/>
		</Field>

		<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
			<Select
				label="Provider"
				value={gitProvider}
				onValueChange={(val) => {
					if (
						val === 'github' ||
						val === 'gitlab' ||
						val === 'gitea' ||
						val === 'forgejo' ||
						val === 'custom'
					) {
						applyProviderDefaults(val);
					}
				}}
				options={[
					{ label: 'GitHub', value: 'github' },
					{ label: 'GitLab', value: 'gitlab' },
					{ label: 'Gitea', value: 'gitea' },
					{ label: 'Forgejo', value: 'forgejo' },
					{ label: 'Custom Git server', value: 'custom' }
				]}
				size="sm"
			/>

			<Field label="Username" required={gitProvider === 'custom'}>
				<Input
					id="git-token-username"
					bind:value={gitUsername}
					placeholder={gitProvider === 'custom' ? 'git username' : 'defaults to provider identity'}
					class="text-xs"
				/>
			</Field>
		</div>

		{#if gitProvider === 'gitlab' || gitProvider === 'gitea' || gitProvider === 'forgejo' || gitProvider === 'custom'}
			<Field
				label="Instance base URL"
				description="Optional for GitLab.com; required to browse repos on self-hosted Gitea/Forgejo."
				required={gitProvider === 'gitea' || gitProvider === 'forgejo'}
			>
				<Input
					id="git-token-base-url"
					bind:value={gitBaseUrl}
					placeholder={gitProvider === 'gitlab'
						? 'https://gitlab.example.com'
						: 'https://git.example.com'}
					class="font-mono text-xs"
				/>
			</Field>
		{/if}

		<Field
			label="Personal Access Token"
			description="Read-only repository scope is sufficient. Encrypted at rest."
			required
		>
			<PasswordInput
				id="git-token-secret"
				bind:value={gitToken}
				placeholder="ghp_... / glpat-... / gitea token"
				autocomplete="new-password"
				size="sm"
				class="text-xs font-[var(--font-mono)]"
			/>
		</Field>
	{:else}
		<Field
			label="Secret Name"
			description="Referenced when mounting into containers (e.g. db_password)."
			required
		>
			<Input
				id="podman-secret-name"
				bind:value={secretName}
				placeholder="e.g. db_password"
				class="text-xs font-[var(--font-mono)]"
			/>
		</Field>

		<Field label="Secret Value" required>
			<PasswordInput
				id="podman-secret-value"
				bind:value={secretValue}
				placeholder="Enter sensitive value…"
				autocomplete="new-password"
				size="sm"
				class="text-xs font-[var(--font-mono)]"
			/>
		</Field>
	{/if}
</Modal>
