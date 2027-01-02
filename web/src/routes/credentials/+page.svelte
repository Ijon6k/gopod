<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import {
		PageHeader,
		Tabs,
		Modal,
		Field,
		Input,
		ConfirmDialog,
		DropdownMenu
	} from '$lib/components/ui';
	import { Button, CopyButton } from '$lib/components/ui';
	import {
		Table,
		TableHeader,
		TableHead,
		TableBody,
		TableRow,
		TableCell,
		LayerCard,
		Badge,
		useKumoToastManager
	} from 'kumo-svelte';
	import { dataStore } from '$lib/data';
	import { api } from '$lib/api';
	import type { GitHubApp } from '$lib/api/githubapp';
	import type { GitRepoSummary, GitToken } from '$lib/api/credentials/types';
	import { errorToastOptions } from '$lib/utils/toast';
	import {
		Key,
		Package,
		ShieldCheck,
		Plus,
		Trash,
		GitBranch,
		GithubLogo,
		ArrowsClockwise,
		ArrowSquareOut,
		CaretDown
	} from 'phosphor-svelte';
	import AddCredentialModal, {
		type CredentialModalMode
	} from '$lib/components/features/services/detail/modals/AddCredentialModal.svelte';
	import DnsProvidersTab from '$lib/components/features/credentials/DnsProvidersTab.svelte';

	const toast = useKumoToastManager();

	let activeTab = $state<'ssh' | 'registries' | 'git' | 'github' | 'dns' | 'secrets'>('ssh');
	let isModalOpen = $state(false);
	let modalMode = $state<CredentialModalMode>('ssh');
	let isGithubModalOpen = $state(false);

	function openCredentialModal(mode: CredentialModalMode) {
		modalMode = mode;
		isModalOpen = true;
	}
	let githubAppName = $state('');
	let githubOrg = $state('');
	let githubCallbackOrigin = $state('');
	let isPrivateOrigin = $derived.by(() => {
		const raw = (githubCallbackOrigin || '').trim();
		if (!raw) return false;
		try {
			const h = new URL(raw).hostname;
			if (/^192\.168\.\d+\.\d+$/.test(h)) return true;
			if (/^10\.\d+\.\d+\.\d+$/.test(h)) return true;
			const m = h.match(/^172\.(\d+)\.\d+\.\d+$/);
			if (m && Number(m[1]) >= 16 && Number(m[1]) <= 31) return true;
			return /^169\.254\.\d+\.\d+$/.test(h);
		} catch {
			return false;
		}
	});
	let isConnectingGithub = $state(false);
	let githubApps = $state<GitHubApp[]>([]);
	let loadingGithubApps = $state(false);
	let syncingAppId = $state<string | null>(null);
	let deletingGithubApp = $state<GitHubApp | null>(null);
	let testingGitId = $state<string | null>(null);
	let browsingGitToken = $state<GitToken | null>(null);
	let browsedRepos = $state<GitRepoSummary[]>([]);
	let browseQuery = $state('');
	let isBrowsingRepos = $state(false);

	async function handleTestGitToken(tok: GitToken) {
		if (testingGitId) return;
		testingGitId = tok.id;
		try {
			const res = await api.credentials.gitTokens.test(tok.id);
			if (res.ok) {
				toast.add({
					title: 'Git provider connected',
					description: res.username ? `Authenticated as ${res.username}.` : `${tok.name} verified.`,
					variant: 'success'
				});
			} else {
				toast.add(errorToastOptions('Connection failed', res.error || 'Token rejected'));
			}
		} catch (err: unknown) {
			toast.add(errorToastOptions('Test failed', err instanceof Error ? err.message : undefined));
		} finally {
			testingGitId = null;
		}
	}

	async function loadBrowsedRepos(tok: GitToken, query = '') {
		isBrowsingRepos = true;
		try {
			browsedRepos = await api.credentials.gitTokens.listRepos(tok.id, query);
		} catch (err: unknown) {
			browsedRepos = [];
			toast.add(
				errorToastOptions(
					'Failed to list repositories',
					err instanceof Error ? err.message : undefined
				)
			);
		} finally {
			isBrowsingRepos = false;
		}
	}

	function openRepoBrowser(tok: GitToken) {
		browsingGitToken = tok;
		browseQuery = '';
		void loadBrowsedRepos(tok, '');
	}

	const tabs = [
		{ id: 'ssh', label: 'SSH Deploy Keys' },
		{ id: 'registries', label: 'Container Registries' },
		{ id: 'git', label: 'Git Providers' },
		{ id: 'github', label: 'GitHub Apps' },
		{ id: 'dns', label: 'DNS Providers' },
		{ id: 'secrets', label: 'Podman Secrets' }
	];

	async function loadGithubApps() {
		loadingGithubApps = true;
		try {
			githubApps = await api.githubApps.list();
		} catch {
			githubApps = [];
		} finally {
			loadingGithubApps = false;
		}
	}

	onMount(() => {
		githubCallbackOrigin = window.location.origin;
		const tabParam = page.url.searchParams.get('tab');
		if (
			tabParam === 'ssh' ||
			tabParam === 'registries' ||
			tabParam === 'git' ||
			tabParam === 'github' ||
			tabParam === 'secrets'
		) {
			activeTab = tabParam;
		}
		const errParam = page.url.searchParams.get('error');
		if (errParam) {
			toast.add(errorToastOptions('GitHub App registration failed', errParam));
		} else if (page.url.searchParams.get('connected') === '1') {
			toast.add({
				title: 'GitHub App connected',
				description: 'Your repositories are now ready to deploy.',
				variant: 'success'
			});
		}
		void loadGithubApps();
	});

	async function handleConnectGithubApp() {
		isConnectingGithub = true;
		try {
			const setup = await api.githubApps.createManifest({
				origin: githubCallbackOrigin.trim() || window.location.origin,
				name: githubAppName.trim() || undefined,
				organization: githubOrg.trim() || undefined
			});
			const form = document.createElement('form');
			form.method = 'POST';
			form.action = setup.actionUrl;
			const input = document.createElement('input');
			input.type = 'hidden';
			input.name = 'manifest';
			input.value = setup.manifest;
			form.appendChild(input);
			document.body.appendChild(form);
			form.submit();
		} catch (err: unknown) {
			toast.add(
				errorToastOptions(
					'Failed to prepare GitHub App manifest',
					err instanceof Error ? err.message : undefined
				)
			);
			isConnectingGithub = false;
		}
	}

	async function handleSyncGithubApp(app: GitHubApp) {
		syncingAppId = app.id;
		try {
			const updated = await api.githubApps.sync(app.id);
			githubApps = githubApps.map((a) => (a.id === app.id ? updated : a));
			toast.add({
				title: updated.connected ? 'Installation synced' : 'No installation found yet',
				description: updated.connected
					? `Connected as ${updated.ownerLogin || 'GitHub account'}.`
					: 'Click Install on GitHub first to select repositories.',
				variant: updated.connected ? 'success' : 'info'
			});
		} catch (err: unknown) {
			toast.add(
				errorToastOptions(
					'Failed to sync GitHub App',
					err instanceof Error ? err.message : undefined
				)
			);
		} finally {
			syncingAppId = null;
		}
	}

	async function confirmDeleteGithubApp() {
		if (!deletingGithubApp) return;
		const id = deletingGithubApp.id;
		deletingGithubApp = null;
		try {
			await api.githubApps.delete(id);
			githubApps = githubApps.filter((a) => a.id !== id);
			toast.add({ title: 'GitHub App removed', variant: 'success' });
		} catch (err: unknown) {
			toast.add(
				errorToastOptions(
					'Failed to remove GitHub App',
					err instanceof Error ? err.message : undefined
				)
			);
		}
	}
</script>

<svelte:head>
	<title>Credentials & Secrets — GOPOD</title>
</svelte:head>

<div class="flex w-full flex-col gap-6">
	<!-- Page Header with Primary Action -->
	<div class="flex flex-col justify-between gap-4 sm:flex-row sm:items-center">
		<PageHeader
			title="Credentials & Secrets"
			subtitle="Centralized management of SSH deploy keys, private container registries, and Podman secrets."
		/>
		<DropdownMenu>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button {...props} variant="primary" class="gap-1.5 self-start sm:self-auto">
						<Plus size={14} weight="bold" />
						<span>Add Credential</span>
						<CaretDown size={13} />
					</Button>
				{/snippet}
			</DropdownMenu.Trigger>
			<DropdownMenu.Content align="end" class="w-64">
				<DropdownMenu.Item onclick={() => openCredentialModal('ssh')} icon={Key}>
					<div class="flex flex-col">
						<span class="text-xs font-medium text-[var(--text-primary)]">SSH Deploy Key</span>
						<span class="text-[11px] text-[var(--text-tertiary)]">
							Ed25519 key for private Git repos
						</span>
					</div>
				</DropdownMenu.Item>
				<DropdownMenu.Item onclick={() => openCredentialModal('registry')} icon={Package}>
					<div class="flex flex-col">
						<span class="text-xs font-medium text-[var(--text-primary)]">Container Registry</span>
						<span class="text-[11px] text-[var(--text-tertiary)]">
							GHCR, Docker Hub, Quay, or custom host
						</span>
					</div>
				</DropdownMenu.Item>
				<DropdownMenu.Item onclick={() => openCredentialModal('git')} icon={GitBranch}>
					<div class="flex flex-col">
						<span class="text-xs font-medium text-[var(--text-primary)]">Git Access Token</span>
						<span class="text-[11px] text-[var(--text-tertiary)]">
							HTTPS PAT for repository cloning
						</span>
					</div>
				</DropdownMenu.Item>
				<DropdownMenu.Item
					onclick={() => {
						githubAppName = '';
						githubOrg = '';
						isGithubModalOpen = true;
					}}
					icon={GithubLogo}
				>
					<div class="flex flex-col">
						<span class="text-xs font-medium text-[var(--text-primary)]">GitHub App</span>
						<span class="text-[11px] text-[var(--text-tertiary)]">
							Auto-rotating tokens & push webhooks
						</span>
					</div>
				</DropdownMenu.Item>
				<DropdownMenu.Separator />
				<DropdownMenu.Item onclick={() => openCredentialModal('secret')} icon={ShieldCheck}>
					<div class="flex flex-col">
						<span class="text-xs font-medium text-[var(--text-primary)]">Podman Secret</span>
						<span class="text-[11px] text-[var(--text-tertiary)]">
							Encrypted secret mounted in containers
						</span>
					</div>
				</DropdownMenu.Item>
			</DropdownMenu.Content>
		</DropdownMenu>
	</div>

	<!-- Subnav Tabs -->
	<Tabs {tabs} bind:active={activeTab} />

	<!-- 1. SSH Deploy Keys Tab -->
	{#if activeTab === 'ssh'}
		<div class="flex flex-col gap-4">
			<div
				class="flex items-start gap-3 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-surface)] p-3.5 text-xs text-[var(--text-secondary)]"
			>
				<div
					class="mt-0.5 shrink-0 rounded-[var(--radius-sm)] bg-[var(--accent-muted)] p-1.5 text-[var(--accent)]"
				>
					<Key size={15} />
				</div>
				<div class="flex flex-col gap-1">
					<span class="font-semibold text-[var(--text-primary)]">Using SSH Deploy Keys</span>
					<p class="leading-relaxed text-[var(--text-tertiary)]">
						Add public keys to your GitHub, GitLab, or Gitea repositories under <strong
							class="text-[var(--text-secondary)]"
						>
							Settings &gt; Deploy Keys
						</strong> (read-only) to allow GoPod to clone and build private repositories without requiring
						OAuth logins.
					</p>
				</div>
			</div>

			<LayerCard class="overflow-hidden p-0">
				<div class="w-full overflow-x-auto md:overflow-x-visible">
					<Table class="w-full text-left text-xs">
						<TableHeader
							class="sticky top-0 z-20 border-b border-[var(--border)] bg-[var(--bg-table-header)]"
						>
							<TableRow>
								<TableHead class="px-4 py-3 text-[12px] font-semibold text-kumo-subtle normal-case">
									Key name
								</TableHead>
								<TableHead class="px-4 py-3 text-[12px] font-semibold text-kumo-subtle normal-case">
									Fingerprint
								</TableHead>
								<TableHead class="px-4 py-3 text-[12px] font-semibold text-kumo-subtle normal-case">
									Type
								</TableHead>
								<TableHead class="px-4 py-3 text-[12px] font-semibold text-kumo-subtle normal-case">
									Created
								</TableHead>
								<TableHead
									class="px-4 py-3 text-right text-[12px] font-semibold text-kumo-subtle normal-case"
								>
									Actions
								</TableHead>
							</TableRow>
						</TableHeader>
						<TableBody class="divide-y divide-kumo-hairline">
							{#if dataStore.sshKeys.length === 0}
								<TableRow>
									<TableCell colspan="5" class="py-12 text-center text-kumo-subtle">
										No SSH deploy keys configured. Click "Add Credential" to create one.
									</TableCell>
								</TableRow>
							{:else}
								{#each dataStore.sshKeys as key (key.id)}
									<TableRow class="transition-colors hover:bg-kumo-fill">
										<TableCell
											class="flex items-center gap-2 px-4 py-3.5 font-semibold text-kumo-default"
										>
											<Key size={14} class="text-kumo-subtle" />
											<span>{key.name}</span>
										</TableCell>
										<TableCell class="px-4 py-3.5 font-mono text-[11px] text-kumo-subtle">
											{key.fingerprint}
										</TableCell>
										<TableCell class="px-4 py-3.5">
											<Badge variant="neutral" size="sm" class="font-mono uppercase">
												{key.type}
											</Badge>
										</TableCell>
										<TableCell class="px-4 py-3.5 text-kumo-subtle">
											{new Date(key.createdAt).toLocaleDateString()}
										</TableCell>
										<TableCell class="px-4 py-3.5 text-right">
											<div class="flex items-center justify-end gap-1">
												<CopyButton
													text={key.publicKey}
													title="Copy Public Key"
													variant="icon"
													size={14}
													class="text-kumo-subtle hover:text-kumo-default"
												/>
												<Button
													variant="ghost"
													size="xs"
													onclick={() => dataStore.deleteSSHKey(key.id)}
													title="Delete SSH Key"
													aria-label="Delete SSH Key"
												>
													<Trash size={14} class="text-kumo-danger" />
												</Button>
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

		<!-- 2. Container Registries Tab -->
	{:else if activeTab === 'registries'}
		<div class="flex flex-col gap-4">
			<div
				class="flex items-start gap-3 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-surface)] p-3.5 text-xs text-[var(--text-secondary)]"
			>
				<div
					class="mt-0.5 shrink-0 rounded-[var(--radius-sm)] bg-[var(--accent-muted)] p-1.5 text-[var(--accent)]"
				>
					<Package size={15} />
				</div>
				<div class="flex flex-col gap-1">
					<span class="font-semibold text-[var(--text-primary)]">
						Container Registry Authentication
					</span>
					<p class="leading-relaxed text-[var(--text-tertiary)]">
						Authenticate with Docker Hub, GitHub Container Registry (<code
							class="font-mono text-[var(--text-secondary)]"
						>
							ghcr.io
						</code>), Quay, or private Harbor instances to pull protected container images into
						Podman.
					</p>
				</div>
			</div>

			<LayerCard class="overflow-hidden p-0">
				<div class="w-full overflow-x-auto md:overflow-x-visible">
					<Table class="w-full text-left text-xs">
						<TableHeader
							class="sticky top-0 z-20 border-b border-[var(--border)] bg-[var(--bg-table-header)]"
						>
							<TableRow>
								<TableHead class="px-4 py-3 text-[12px] font-semibold text-kumo-subtle normal-case">
									Registry name
								</TableHead>
								<TableHead class="px-4 py-3 text-[12px] font-semibold text-kumo-subtle normal-case">
									Registry URL
								</TableHead>
								<TableHead class="px-4 py-3 text-[12px] font-semibold text-kumo-subtle normal-case">
									Username
								</TableHead>
								<TableHead class="px-4 py-3 text-[12px] font-semibold text-kumo-subtle normal-case">
									Created
								</TableHead>
								<TableHead
									class="px-4 py-3 text-right text-[12px] font-semibold text-kumo-subtle normal-case"
								>
									Actions
								</TableHead>
							</TableRow>
						</TableHeader>
						<TableBody class="divide-y divide-kumo-hairline">
							{#if dataStore.registries.length === 0}
								<TableRow>
									<TableCell colspan="5" class="py-12 text-center text-kumo-subtle">
										No private registries configured. Click "Add Credential" to register one.
									</TableCell>
								</TableRow>
							{:else}
								{#each dataStore.registries as reg (reg.id)}
									<TableRow class="transition-colors hover:bg-kumo-fill">
										<TableCell
											class="flex items-center gap-2 px-4 py-3.5 font-semibold text-kumo-default"
										>
											<Package size={14} class="text-kumo-subtle" />
											<span>{reg.name}</span>
										</TableCell>
										<TableCell class="px-4 py-3.5 font-mono text-[11.5px] text-kumo-subtle">
											{reg.url}
										</TableCell>
										<TableCell class="px-4 py-3.5 font-mono text-[11px] text-kumo-subtle">
											{reg.username}
										</TableCell>
										<TableCell class="px-4 py-3.5 text-kumo-subtle">
											{new Date(reg.createdAt).toLocaleDateString()}
										</TableCell>
										<TableCell class="px-4 py-3.5 text-right">
											<Button
												variant="ghost"
												size="xs"
												onclick={() => dataStore.deleteRegistry(reg.id)}
												title="Delete Registry"
												aria-label="Delete Registry"
											>
												<Trash size={14} class="text-kumo-danger" />
											</Button>
										</TableCell>
									</TableRow>
								{/each}
							{/if}
						</TableBody>
					</Table>
				</div>
			</LayerCard>
		</div>

		<!-- 3. Git Access Tokens Tab -->
	{:else if activeTab === 'git'}
		<div class="flex flex-col gap-4">
			<div
				class="flex items-start gap-3 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-surface)] p-3.5 text-xs text-[var(--text-secondary)]"
			>
				<div
					class="mt-0.5 shrink-0 rounded-[var(--radius-sm)] bg-[var(--accent-muted)] p-1.5 text-[var(--accent)]"
				>
					<GitBranch size={15} />
				</div>
				<div class="flex flex-col gap-1">
					<span class="font-semibold text-[var(--text-primary)]">HTTPS Git Access Tokens</span>
					<p class="leading-relaxed text-[var(--text-tertiary)]">
						Clone private repositories over HTTPS with a personal access token. Tokens are encrypted
						at rest, never serialized, and are only used for the repository that references them.
					</p>
				</div>
			</div>

			<LayerCard class="overflow-hidden p-0">
				<div class="w-full overflow-x-auto md:overflow-x-visible">
					<Table class="w-full text-left text-xs">
						<TableHeader
							class="sticky top-0 z-20 border-b border-[var(--border)] bg-[var(--bg-table-header)]"
						>
							<TableRow>
								<TableHead class="px-4 py-3 text-[12px] font-semibold text-kumo-subtle normal-case">
									Token name
								</TableHead>
								<TableHead class="px-4 py-3 text-[12px] font-semibold text-kumo-subtle normal-case">
									Provider
								</TableHead>
								<TableHead class="px-4 py-3 text-[12px] font-semibold text-kumo-subtle normal-case">
									Username
								</TableHead>
								<TableHead class="px-4 py-3 text-[12px] font-semibold text-kumo-subtle normal-case">
									Created
								</TableHead>
								<TableHead
									class="px-4 py-3 text-right text-[12px] font-semibold text-kumo-subtle normal-case"
								>
									Actions
								</TableHead>
							</TableRow>
						</TableHeader>
						<TableBody class="divide-y divide-kumo-hairline">
							{#if dataStore.gitTokens.length === 0}
								<TableRow>
									<TableCell colspan="5" class="py-12 text-center text-kumo-subtle">
										No Git access tokens configured. Click "Add Credential" to create one.
									</TableCell>
								</TableRow>
							{:else}
								{#each dataStore.gitTokens as token (token.id)}
									<TableRow class="transition-colors hover:bg-kumo-fill">
										<TableCell
											class="flex items-center gap-2 px-4 py-3.5 font-semibold text-kumo-default"
										>
											<GitBranch size={14} class="text-kumo-subtle" />
											<span>{token.name}</span>
										</TableCell>
										<TableCell class="px-4 py-3.5">
											<div class="flex flex-col gap-0.5">
												<Badge variant="neutral" size="sm" class="w-fit font-mono uppercase">
													{token.provider}
												</Badge>
												{#if token.baseUrl}
													<span class="font-mono text-[11px] text-kumo-subtle">
														{token.baseUrl}
													</span>
												{/if}
											</div>
										</TableCell>
										<TableCell class="px-4 py-3.5 font-mono text-[11px] text-kumo-subtle">
											{token.username}
										</TableCell>
										<TableCell class="px-4 py-3.5 text-kumo-subtle">
											{new Date(token.createdAt).toLocaleDateString()}
										</TableCell>
										<TableCell class="px-4 py-3.5 text-right">
											<div class="inline-flex items-center gap-1">
												{#if token.provider !== 'custom'}
													<Button
														variant="ghost"
														size="xs"
														disabled={testingGitId === token.id}
														onclick={() => handleTestGitToken(token)}
														title="Test connection"
														aria-label="Test connection for {token.name}"
													>
														<ShieldCheck size={14} class="text-[var(--status-green)]" />
													</Button>
													<Button
														variant="ghost"
														size="xs"
														onclick={() => openRepoBrowser(token)}
														title="Browse repositories"
														aria-label="Browse repositories for {token.name}"
													>
														<GitBranch size={14} />
													</Button>
												{/if}
												<Button
													variant="ghost"
													size="xs"
													onclick={() => dataStore.deleteGitToken(token.id)}
													title="Delete Git token"
													aria-label="Delete Git token"
												>
													<Trash size={14} class="text-kumo-danger" />
												</Button>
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
	{:else if activeTab === 'github'}
		<div class="flex flex-col gap-4">
			<div
				class="flex items-start gap-3 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-surface)] p-3.5 text-xs text-[var(--text-secondary)]"
			>
				<div
					class="mt-0.5 shrink-0 rounded-[var(--radius-sm)] bg-[var(--accent-muted)] p-1.5 text-[var(--accent)]"
				>
					<GithubLogo size={15} />
				</div>
				<div class="flex flex-col gap-1">
					<span class="font-semibold text-[var(--text-primary)]">GitHub App Integration</span>
					<p class="leading-relaxed text-[var(--text-tertiary)]">
						Register a private GitHub App in one click to browse repositories, select branches,
						clone private repos with short-lived installation tokens, and auto-deploy on git push.
					</p>
				</div>
			</div>

			<LayerCard class="overflow-hidden p-0">
				<div class="w-full overflow-x-auto md:overflow-x-visible">
					<Table class="w-full text-left text-xs">
						<TableHeader
							class="sticky top-0 z-20 border-b border-[var(--border)] bg-[var(--bg-table-header)]"
						>
							<TableRow>
								<TableHead class="px-4 py-3 text-[12px] font-semibold text-kumo-subtle normal-case">
									App name
								</TableHead>
								<TableHead class="px-4 py-3 text-[12px] font-semibold text-kumo-subtle normal-case">
									Owner
								</TableHead>
								<TableHead class="px-4 py-3 text-[12px] font-semibold text-kumo-subtle normal-case">
									Status
								</TableHead>
								<TableHead class="px-4 py-3 text-[12px] font-semibold text-kumo-subtle normal-case">
									App ID
								</TableHead>
								<TableHead
									class="px-4 py-3 text-right text-[12px] font-semibold text-kumo-subtle normal-case"
								>
									Actions
								</TableHead>
							</TableRow>
						</TableHeader>
						<TableBody class="divide-y divide-kumo-hairline">
							{#if loadingGithubApps}
								<TableRow>
									<TableCell colspan="5" class="py-12 text-center text-kumo-subtle">
										Loading GitHub Apps…
									</TableCell>
								</TableRow>
							{:else if githubApps.length === 0}
								<TableRow>
									<TableCell colspan="5" class="py-12 text-center text-kumo-subtle">
										No GitHub Apps connected yet. Click "Connect GitHub App" to register one.
									</TableCell>
								</TableRow>
							{:else}
								{#each githubApps as app (app.id)}
									<TableRow class="transition-colors hover:bg-kumo-fill">
										<TableCell
											class="flex items-center gap-2 px-4 py-3.5 font-semibold text-kumo-default"
										>
											<GithubLogo size={15} class="text-kumo-subtle" />
											<span>{app.name}</span>
										</TableCell>
										<TableCell class="px-4 py-3.5 text-kumo-subtle">
											{app.ownerLogin || '—'}
										</TableCell>
										<TableCell class="px-4 py-3.5">
											{#if app.connected}
												<Badge variant="success" size="sm">Connected</Badge>
											{:else}
												<Badge variant="warning" size="sm">Pending installation</Badge>
											{/if}
										</TableCell>
										<TableCell class="px-4 py-3.5 text-kumo-subtle tabular-nums">
											{app.appId}
										</TableCell>
										<TableCell class="px-4 py-3.5 text-right">
											<div class="inline-flex items-center gap-2">
												{#if app.installUrl}
													<a
														href={app.installUrl}
														target="_blank"
														rel="noopener noreferrer"
														class="inline-flex items-center gap-1 rounded px-2 py-1 text-xs font-medium text-[var(--accent)] hover:underline"
													>
														<span>{app.connected ? 'Configure' : 'Install'}</span>
														<ArrowSquareOut size={12} />
													</a>
												{/if}
												<Button
													variant="ghost"
													size="xs"
													disabled={syncingAppId === app.id}
													onclick={() => handleSyncGithubApp(app)}
													title="Sync installation"
													aria-label="Sync installation"
												>
													<ArrowsClockwise
														size={14}
														class={syncingAppId === app.id ? 'animate-spin' : ''}
													/>
												</Button>
												<Button
													variant="ghost"
													size="xs"
													onclick={() => (deletingGithubApp = app)}
													title="Remove GitHub App"
													aria-label="Remove GitHub App"
												>
													<Trash size={14} class="text-kumo-danger" />
												</Button>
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

		<!-- 4. Podman Secrets Tab -->
	{:else if activeTab === 'dns'}
		<DnsProvidersTab />
	{:else if activeTab === 'secrets'}
		<div class="flex flex-col gap-4">
			<div
				class="flex items-start gap-3 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-surface)] p-3.5 text-xs text-[var(--text-secondary)]"
			>
				<div
					class="mt-0.5 shrink-0 rounded-[var(--radius-sm)] bg-[var(--accent-muted)] p-1.5 text-[var(--accent)]"
				>
					<ShieldCheck size={15} />
				</div>
				<div class="flex flex-col gap-1">
					<span class="font-semibold text-[var(--text-primary)]">Podman Secret Storage</span>
					<p class="leading-relaxed text-[var(--text-tertiary)]">
						Manage sensitive credentials (database passwords, API tokens, JWT secrets) stored safely
						and mounted into containers or injected into environment variables.
					</p>
				</div>
			</div>

			<LayerCard class="overflow-hidden p-0">
				<div class="w-full overflow-x-auto md:overflow-x-visible">
					<Table class="w-full text-left text-xs">
						<TableHeader
							class="sticky top-0 z-20 border-b border-[var(--border)] bg-[var(--bg-table-header)]"
						>
							<TableRow>
								<TableHead class="px-4 py-3 text-[12px] font-semibold text-kumo-subtle normal-case">
									Secret name
								</TableHead>
								<TableHead class="px-4 py-3 text-[12px] font-semibold text-kumo-subtle normal-case">
									Storage driver
								</TableHead>
								<TableHead class="px-4 py-3 text-[12px] font-semibold text-kumo-subtle normal-case">
									Created
								</TableHead>
								<TableHead
									class="px-4 py-3 text-right text-[12px] font-semibold text-kumo-subtle normal-case"
								>
									Actions
								</TableHead>
							</TableRow>
						</TableHeader>
						<TableBody class="divide-y divide-kumo-hairline">
							{#if dataStore.podmanSecrets.length === 0}
								<TableRow>
									<TableCell colspan="4" class="py-12 text-center text-kumo-subtle">
										No Podman secrets created yet. Click "Add Credential" to create one.
									</TableCell>
								</TableRow>
							{:else}
								{#each dataStore.podmanSecrets as secret (secret.name)}
									<TableRow class="transition-colors hover:bg-kumo-fill">
										<TableCell
											class="flex items-center gap-2 px-4 py-3.5 font-mono font-semibold text-kumo-default"
										>
											<ShieldCheck size={14} class="text-kumo-subtle" />
											<span>{secret.name}</span>
										</TableCell>
										<TableCell class="px-4 py-3.5">
											<Badge variant="neutral" size="sm" class="font-mono">
												{secret.driver || 'file'}
											</Badge>
										</TableCell>
										<TableCell class="px-4 py-3.5 text-kumo-subtle">
											{new Date(secret.createdAt).toLocaleDateString()}
										</TableCell>
										<TableCell class="px-4 py-3.5 text-right">
											<Button
												variant="ghost"
												size="xs"
												onclick={() => {
													dataStore.podmanSecrets = dataStore.podmanSecrets.filter(
														(s) => s.id !== secret.id
													);
												}}
												title="Delete Secret"
												aria-label="Delete Secret"
											>
												<Trash size={14} class="text-kumo-danger" />
											</Button>
										</TableCell>
									</TableRow>
								{/each}
							{/if}
						</TableBody>
					</Table>
				</div>
			</LayerCard>
		</div>
	{/if}
</div>

<!-- Modal Dialog -->
<AddCredentialModal
	bind:open={isModalOpen}
	initialTab={modalMode}
	onclose={() => (isModalOpen = false)}
/>

<Modal
	open={isGithubModalOpen}
	onclose={() => (isGithubModalOpen = false)}
	size="md"
	icon={GithubLogo}
	title="Connect GitHub App"
	subtitle="Register a private GitHub App via GitHub's official manifest flow."
>
	<div class="flex flex-col gap-4">
		<Field
			label="Public callback URL"
			description="GitHub redirects here after creating the app. Use your public HTTPS domain or tunnel URL."
		>
			<Input
				bind:value={githubCallbackOrigin}
				placeholder="https://panel.example.com"
				class="font-mono text-[13px]"
			/>
			{#if isPrivateOrigin}
				<p class="mt-1.5 text-[12px] text-[var(--warning)]">
					Private LAN URL detected: registration works for browsing and cloning repos, while push
					webhooks require a public HTTPS domain or tunnel URL.
				</p>
			{/if}
		</Field>
		<Field label="App name" description="Leave blank to auto-generate a unique name.">
			<Input bind:value={githubAppName} placeholder="gopod-homelab" class="text-[13px]" />
		</Field>
		<Field
			label="GitHub organization"
			description="Optional. Leave blank to register under your personal GitHub account."
		>
			<Input bind:value={githubOrg} placeholder="acme-org" class="text-[13px]" />
		</Field>
	</div>
	{#snippet footer()}
		<Button variant="secondary" size="sm" onclick={() => (isGithubModalOpen = false)}>
			Cancel
		</Button>
		<Button
			variant="primary"
			size="sm"
			onclick={handleConnectGithubApp}
			disabled={isConnectingGithub}
		>
			{isConnectingGithub ? 'Redirecting…' : 'Register on GitHub'}
		</Button>
	{/snippet}
</Modal>

<ConfirmDialog
	open={deletingGithubApp !== null}
	title="Remove GitHub App?"
	description={deletingGithubApp
		? `Removing "${deletingGithubApp.name}" disconnects repository discovery and auto-deploy webhooks for linked services.`
		: ''}
	confirmText="Remove app"
	variant="danger"
	oncancel={() => (deletingGithubApp = null)}
	onconfirm={confirmDeleteGithubApp}
/>

<Modal
	open={browsingGitToken !== null}
	onclose={() => (browsingGitToken = null)}
	size="md"
	icon={GitBranch}
	title={browsingGitToken ? `Repositories — ${browsingGitToken.name}` : 'Repositories'}
	subtitle={browsingGitToken?.baseUrl || browsingGitToken?.provider.toUpperCase() || ''}
>
	<div class="flex flex-col gap-3">
		<div class="flex items-center gap-2">
			<Input bind:value={browseQuery} placeholder="Filter repositories..." class="flex-1 text-xs" />
			<Button
				variant="secondary"
				size="sm"
				disabled={isBrowsingRepos}
				onclick={() => browsingGitToken && loadBrowsedRepos(browsingGitToken, browseQuery)}
			>
				Search
			</Button>
		</div>

		{#if isBrowsingRepos}
			<div class="py-6 text-center text-xs text-[var(--text-tertiary)]">
				Loading repositories...
			</div>
		{:else if browsedRepos.length === 0}
			<div class="py-6 text-center text-xs text-[var(--text-tertiary)]">
				No repositories matched your filter.
			</div>
		{:else}
			<div
				class="divide-y divide-[var(--border-subtle)] rounded-[var(--radius-sm)] border border-[var(--border)]"
			>
				{#each browsedRepos as r (r.fullName)}
					<div class="flex items-center justify-between gap-2 px-3 py-2 text-xs">
						<div class="flex min-w-0 flex-col gap-0.5">
							<div class="flex items-center gap-1.5">
								<span class="truncate font-mono font-medium text-[var(--text-primary)]">
									{r.fullName}
								</span>
								{#if r.private}
									<Badge variant="neutral">Private</Badge>
								{/if}
							</div>
							<span class="truncate font-mono text-[11px] text-[var(--text-tertiary)]">
								{r.cloneUrl}
							</span>
						</div>
						<CopyButton text={r.cloneUrl} />
					</div>
				{/each}
			</div>
		{/if}
	</div>
	{#snippet footer()}
		<Button variant="secondary" size="sm" onclick={() => (browsingGitToken = null)}>Close</Button>
	{/snippet}
</Modal>
