<script lang="ts">
	import type { GitHubApp, GitHubBranch, GitHubRepository } from '$lib/api/githubapp';
	import { api } from '$lib/api';
	import { dataStore } from '$lib/data';
	import { Field, Input, Select, Tabs } from '$lib/components/ui';

	interface Props {
		gitOriginMode: 'github-app' | 'manual';
		githubAppId: string;
		githubOwner: string;
		githubRepo: string;
		repoUrl: string;
		branch: string;
		sshKeyId: string;
		gitCredentialId: string;
		showOriginSwitcher?: boolean;
		onOpenCredentialModal?: (type: 'ssh' | 'registry' | 'git') => void;
	}

	let {
		gitOriginMode = $bindable(),
		githubAppId = $bindable(),
		githubOwner = $bindable(),
		githubRepo = $bindable(),
		repoUrl = $bindable(),
		branch = $bindable(),
		sshKeyId = $bindable(),
		gitCredentialId = $bindable(),
		showOriginSwitcher = true,
		onOpenCredentialModal
	}: Props = $props();

	let githubApps = $state<GitHubApp[]>([]);
	let repos = $state<GitHubRepository[]>([]);
	let branches = $state<GitHubBranch[]>([]);
	let loadingRepos = $state(false);
	let loadingBranches = $state(false);

	$effect(() => {
		if (showOriginSwitcher && githubAppId && gitOriginMode !== 'github-app') {
			gitOriginMode = 'github-app';
		}
	});

	$effect(() => {
		if (gitOriginMode !== 'github-app') return;
		api.githubApps
			.list()
			.then((list) => {
				githubApps = list.filter((a) => a.connected);
				if (!githubAppId && githubApps.length > 0) {
					githubAppId = githubApps[0].id;
				}
			})
			.catch(() => {
				githubApps = [];
			});
	});

	$effect(() => {
		if (gitOriginMode !== 'github-app' || !githubAppId) {
			repos = [];
			return;
		}
		loadingRepos = true;
		api.githubApps
			.listRepositories(githubAppId)
			.then((list) => {
				repos = list;
			})
			.catch((err) => {
				repos = [];
				console.warn('Failed to fetch GitHub repositories', err);
			})
			.finally(() => {
				loadingRepos = false;
			});
	});

	$effect(() => {
		if (gitOriginMode !== 'github-app' || !githubAppId || !githubOwner || !githubRepo) {
			branches = [];
			return;
		}
		loadingBranches = true;
		api.githubApps
			.listBranches(githubAppId, githubOwner, githubRepo)
			.then((list) => {
				branches = list;
			})
			.catch(() => {
				branches = [];
			})
			.finally(() => {
				loadingBranches = false;
			});
	});

	function selectGitOriginMode(mode: string) {
		if (mode === 'github-app') {
			gitOriginMode = 'github-app';
			if (!githubAppId && githubApps.length > 0) {
				githubAppId = githubApps[0].id;
			}
		} else {
			gitOriginMode = 'manual';
			githubAppId = '';
			githubOwner = '';
			githubRepo = '';
		}
	}

	function handleSelectRepo(fullName: string) {
		const match = repos.find((r) => r.fullName === fullName);
		if (!match) return;
		githubOwner = match.owner;
		githubRepo = match.name;
		repoUrl = match.cloneUrl;
		if (!branch || branch === 'main') {
			branch = match.defaultBranch || 'main';
		}
	}
</script>

{#if showOriginSwitcher}
	<div class="flex flex-wrap items-center justify-between gap-3">
		<Tabs
			tabs={[
				{ id: 'github-app', label: 'GitHub App' },
				{ id: 'manual', label: 'Manual Git URL' }
			]}
			active={gitOriginMode}
			onchange={selectGitOriginMode}
			variant="segmented"
			size="sm"
		/>

		{#if gitOriginMode === 'github-app'}
			<a href="/credentials?tab=github" class="text-xs text-[var(--accent)] hover:underline">
				Manage GitHub Apps
			</a>
		{/if}
	</div>
{/if}

{#if gitOriginMode === 'github-app'}
	{#if githubApps.length === 0}
		<div
			class="flex flex-wrap items-center justify-between gap-3 rounded-md border border-kumo-hairline bg-kumo-base px-4 py-3 text-[13px] text-kumo-subtle"
		>
			<span>No connected GitHub App yet. Connect one to browse private repositories.</span>
			<a href="/credentials?tab=github" class="font-medium text-[var(--accent)] hover:underline">
				Connect GitHub App →
			</a>
		</div>
	{:else}
		<div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
			<Select
				label="GitHub App"
				required={true}
				value={githubAppId}
				onValueChange={(v: unknown) => {
					if (typeof v === 'string') {
						githubAppId = v;
						githubOwner = '';
						githubRepo = '';
					}
				}}
				options={githubApps.map((a) => ({
					value: a.id,
					label: a.ownerLogin ? `${a.name} (${a.ownerLogin})` : a.name
				}))}
				size="base"
			/>

			<Select
				label="Repository"
				required={true}
				value={githubOwner && githubRepo ? `${githubOwner}/${githubRepo}` : ''}
				onValueChange={(v: unknown) => {
					if (typeof v === 'string') handleSelectRepo(v);
				}}
				disabled={loadingRepos}
				placeholder={loadingRepos ? 'Loading repositories…' : 'Select repository'}
				options={repos.map((r) => ({
					value: r.fullName,
					label: r.private ? `${r.fullName} (private)` : r.fullName
				}))}
				size="base"
			/>

			{#if branches.length > 0}
				<Select
					label="Branch"
					required={true}
					value={branch}
					onValueChange={(v: unknown) => {
						if (typeof v === 'string') branch = v;
					}}
					disabled={loadingBranches}
					options={branches.map((b) => ({ value: b.name, label: b.name }))}
					size="base"
				/>
			{:else}
				<Field label="Branch">
					<Input bind:value={branch} placeholder="main" class="text-[13px]" />
				</Field>
			{/if}
		</div>
	{/if}
{:else}
	<div class="grid grid-cols-1 gap-4 sm:grid-cols-[minmax(0,1fr)_180px]">
		<Field label="Repository URL" required={true}>
			<Input
				id="repo-url"
				bind:value={repoUrl}
				placeholder="https://github.com/org/repo"
				class="text-[13px]"
			/>
		</Field>

		<Field label="Branch">
			<Input id="repo-branch" bind:value={branch} placeholder="main" class="text-[13px]" />
		</Field>
	</div>

	<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
		<div class="flex flex-col gap-1.5">
			<Select
				label="SSH deploy key"
				required={true}
				value={sshKeyId}
				onValueChange={(v: unknown) => {
					if (typeof v === 'string') sshKeyId = v;
				}}
				options={[
					{ value: '', label: 'None (public repo)' },
					...dataStore.sshKeys.map((k) => ({ value: k.id, label: `${k.name} (${k.type})` }))
				]}
				size="base"
			/>
			{#if onOpenCredentialModal}
				<button
					type="button"
					onclick={() => onOpenCredentialModal('ssh')}
					class="cursor-pointer self-start border-0 bg-transparent p-0 text-xs text-[var(--accent)] hover:underline"
				>
					+ Add SSH key
				</button>
			{/if}
		</div>

		<div class="flex flex-col gap-1.5">
			<Select
				label="HTTPS access token"
				required={true}
				value={gitCredentialId}
				onValueChange={(v: unknown) => {
					if (typeof v === 'string') gitCredentialId = v;
				}}
				options={[
					{ value: '', label: 'None' },
					...dataStore.gitTokens.map((t) => ({
						value: t.id,
						label: `${t.name} (${t.provider})`
					}))
				]}
				size="base"
			/>
			{#if onOpenCredentialModal}
				<button
					type="button"
					onclick={() => onOpenCredentialModal('git')}
					class="cursor-pointer self-start border-0 bg-transparent p-0 text-xs text-[var(--accent)] hover:underline"
				>
					+ Add access token
				</button>
			{/if}
		</div>
	</div>
{/if}
