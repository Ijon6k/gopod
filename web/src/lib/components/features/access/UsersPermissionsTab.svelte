<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import { authApi } from '$lib/api/auth/api';
	import { projects, services } from '$lib/data';
	import { authStore } from '$lib/stores/auth.svelte';
	import type { AdminUserSummary } from '$lib/api/system/types';
	import type { PermissionKey, ProjectScope, UserPermissions } from '$lib/api/auth/types';
	import { EMPTY_PERMISSIONS, PRESET_PERMISSIONS } from '$lib/api/auth/presets';
	import {
		Badge,
		Banner,
		Button,
		Checkbox,
		ConfirmDialog,
		CopyButton,
		DataTable,
		Field,
		Input,
		Modal,
		PasswordInput,
		RowActionsMenu,
		SearchInput
	} from '$lib/components/ui';
	import { useKumoToastManager } from 'kumo-svelte';
	import { errorToastOptions } from '$lib/utils/toast';
	import {
		CaretDown,
		CaretRight,
		LinkSimple,
		Plus,
		ShieldCheck,
		UserCircle,
		UsersThree
	} from 'phosphor-svelte';

	interface Props {
		onInvited?: () => void;
	}

	let { onInvited }: Props = $props();
	const toast = useKumoToastManager();

	const EMPTY_PERMS: UserPermissions = EMPTY_PERMISSIONS;

	const ROLE_CARDS: {
		id: 'observer' | 'operator' | 'sysadmin' | 'admin';
		label: string;
		desc: string;
		role: 'member' | 'admin';
		perms: UserPermissions;
	}[] = [
		{
			id: 'observer',
			label: 'Observer',
			desc: 'Read-only metrics, logs & services',
			role: 'member',
			perms: PRESET_PERMISSIONS.observer
		},
		{
			id: 'operator',
			label: 'Operator',
			desc: 'Deploy & manage assigned projects',
			role: 'member',
			perms: PRESET_PERMISSIONS.operator
		},
		{
			id: 'sysadmin',
			label: 'Sysadmin',
			desc: 'Full workloads, domains, runtime & backups',
			role: 'member',
			perms: PRESET_PERMISSIONS.sysadmin
		},
		{
			id: 'admin',
			label: 'Administrator',
			desc: 'Unrestricted access & user management',
			role: 'admin',
			perms: { ...EMPTY_PERMISSIONS }
		}
	];

	const PERM_GROUPS: {
		title: string;
		items: { key: PermissionKey; label: string; hint: string; sensitive?: boolean }[];
	}[] = [
		{
			title: 'Workloads',
			items: [
				{ key: 'canCreateProjects', label: 'Create projects', hint: 'New project workspaces' },
				{ key: 'canDeleteProjects', label: 'Delete projects', hint: 'Remove assigned projects' },
				{ key: 'canCreateServices', label: 'Create services', hint: 'Add services in projects' },
				{ key: 'canDeployServices', label: 'Deploy & manage', hint: 'Deploy, start/stop & env' },
				{ key: 'canDeleteServices', label: 'Delete services', hint: 'Remove workloads' }
			]
		},
		{
			title: 'Runtime & Ops',
			items: [
				{ key: 'canViewMonitoring', label: 'View monitoring', hint: 'Metrics & HTTP traffic' },
				{ key: 'canViewActivity', label: 'View activity', hint: 'Audit & engine events' },
				{ key: 'canManageDomains', label: 'Manage domains', hint: 'Caddy routes & TLS' },
				{ key: 'canManageBackups', label: 'Manage backups', hint: 'Snapshots & schedules' },
				{ key: 'canAccessRuntime', label: 'Read runtime', hint: 'Inspect Podman objects' },
				{ key: 'canControlRuntime', label: 'Control runtime', hint: 'Containers & networks' }
			]
		},
		{
			title: 'Sensitive',
			items: [
				{
					key: 'canRevealSecrets',
					label: 'Reveal secrets',
					hint: 'Decrypt env & webhook tokens',
					sensitive: true
				},
				{
					key: 'canExecContainers',
					label: 'Execute in containers',
					hint: 'Opt-in exec & cron jobs (audited)',
					sensitive: true
				}
			]
		}
	];

	let users = $state<AdminUserSummary[]>([]);
	let search = $state('');
	let isLoading = $state(true);
	let showUserModal = $state(false);
	let editingUser = $state<AdminUserSummary | null>(null);
	let deletingUser = $state<AdminUserSummary | null>(null);
	let isSaving = $state(false);

	// One-time invite link reveal state
	let revealOpen = $state(false);
	let revealedInviteUrl = $state('');
	let revealedInviteEmail = $state('');

	// Form state
	let formName = $state('');
	let formEmail = $state('');
	let formPassword = $state('');
	let formRole = $state<'admin' | 'member'>('member');
	let formPerms = $state<UserPermissions>({ ...PRESET_PERMISSIONS.observer });
	let formScopeMode = $state<'all' | 'selected'>('selected');
	let formScopes = $state<Record<string, { enabled: boolean; serviceIds: string[] }>>({});
	let expandedProjectServices = $state<Record<string, boolean>>({});
	let showCustomPerms = $state(false);
	let showPasswordReset = $state(false);
	let formExpiryHours = $state('72');

	let filteredUsers = $derived.by(() => {
		const q = search.trim().toLowerCase();
		if (!q) return users;
		return users.filter(
			(u) =>
				u.name.toLowerCase().includes(q) ||
				u.email.toLowerCase().includes(q) ||
				u.role.toLowerCase().includes(q)
		);
	});

	let enabledPermCount = $derived(Object.values(formPerms).filter(Boolean).length);

	let activeCardId = $derived.by(() => {
		if (formRole === 'admin') return 'admin';
		const keys = Object.keys(EMPTY_PERMS) as PermissionKey[];
		for (const c of ROLE_CARDS) {
			if (c.role !== 'member') continue;
			if (keys.every((k) => Boolean(formPerms[k]) === Boolean(c.perms[k]))) {
				return c.id;
			}
		}
		return 'custom';
	});

	let enabledProjectCount = $derived(Object.values(formScopes).filter((sc) => sc.enabled).length);
	let passwordError = $derived(
		editingUser && showPasswordReset && formPassword.length > 0 && formPassword.length < 8
			? 'Password must be at least 8 characters'
			: undefined
	);
	let isFormValid = $derived(
		editingUser !== null
			? formName.trim().length > 0 &&
					(!showPasswordReset || formPassword.length === 0 || formPassword.length >= 8)
			: formEmail.trim().length > 3 && formEmail.includes('@')
	);

	async function loadUsers() {
		isLoading = true;
		try {
			users = await api.system.listUsers();
		} catch (err: unknown) {
			toast.add(
				errorToastOptions('Failed to load users', err instanceof Error ? err.message : undefined)
			);
		} finally {
			isLoading = false;
		}
	}

	onMount(() => {
		void loadUsers();
	});

	function buildScopeMap(existingScopes?: ProjectScope[], fallbackProjectIds?: string[]) {
		const map: Record<string, { enabled: boolean; serviceIds: string[] }> = {};
		for (const p of projects) {
			map[p.id] = { enabled: false, serviceIds: [] };
		}
		if (existingScopes && existingScopes.length > 0) {
			for (const sc of existingScopes) {
				map[sc.projectId] = { enabled: true, serviceIds: [...(sc.serviceIds || [])] };
			}
		} else if (fallbackProjectIds) {
			for (const pid of fallbackProjectIds) {
				map[pid] = { enabled: true, serviceIds: [] };
			}
		}
		return map;
	}

	export function openInvite() {
		editingUser = null;
		formName = '';
		formEmail = '';
		formPassword = '';
		formRole = 'member';
		formPerms = { ...PRESET_PERMISSIONS.observer };
		formScopes = buildScopeMap();
		formScopeMode = projects.length > 0 ? 'selected' : 'all';
		expandedProjectServices = {};
		showCustomPerms = false;
		showPasswordReset = false;
		formExpiryHours = '72';
		showUserModal = true;
	}

	function openEdit(u: AdminUserSummary) {
		editingUser = u;
		formName = u.name;
		formEmail = u.email;
		formPassword = '';
		formRole = u.role;
		formPerms = { ...EMPTY_PERMS, ...(u.permissions || {}) };
		formScopes = buildScopeMap(u.projectScopes, u.projectIds);
		const enabledIds = Object.entries(formScopes)
			.filter(([, v]) => v.enabled)
			.map(([k]) => k);
		formScopeMode =
			projects.length > 0 &&
			enabledIds.length === projects.length &&
			enabledIds.every((id) => formScopes[id].serviceIds.length === 0)
				? 'all'
				: 'selected';
		expandedProjectServices = {};
		showCustomPerms = false;
		showPasswordReset = false;
		showUserModal = true;
	}

	function selectRoleCard(cardId: 'observer' | 'operator' | 'sysadmin' | 'admin') {
		const card = ROLE_CARDS.find((c) => c.id === cardId);
		if (!card) return;
		formRole = card.role;
		if (card.role === 'member') {
			formPerms = { ...card.perms };
		} else {
			formPerms = { ...EMPTY_PERMS, canExecContainers: formPerms.canExecContainers };
		}
	}

	function togglePerm(key: PermissionKey) {
		const next = !formPerms[key];
		formPerms = {
			...formPerms,
			[key]: next,
			...(key === 'canControlRuntime' && next ? { canAccessRuntime: true } : {})
		};
	}

	function toggleProjectScope(projectId: string) {
		const cur = formScopes[projectId] || { enabled: false, serviceIds: [] };
		formScopes = {
			...formScopes,
			[projectId]: { enabled: !cur.enabled, serviceIds: cur.enabled ? [] : cur.serviceIds }
		};
	}

	function toggleServiceScope(projectId: string, serviceId: string) {
		const cur = formScopes[projectId] || { enabled: true, serviceIds: [] };
		const exists = cur.serviceIds.includes(serviceId);
		formScopes = {
			...formScopes,
			[projectId]: {
				enabled: true,
				serviceIds: exists
					? cur.serviceIds.filter((s) => s !== serviceId)
					: [...cur.serviceIds, serviceId]
			}
		};
	}

	function serializeScopes(): ProjectScope[] {
		if (formRole === 'admin') return [];
		if (formScopeMode === 'all') {
			return projects.map((p) => ({ projectId: p.id, serviceIds: [] }));
		}
		const scopes: ProjectScope[] = [];
		for (const [projectId, entry] of Object.entries(formScopes)) {
			if (entry.enabled) {
				scopes.push({ projectId, serviceIds: entry.serviceIds });
			}
		}
		return scopes;
	}

	async function handleSubmit() {
		if (isSaving || !isFormValid) return;
		isSaving = true;
		try {
			const scopes = serializeScopes();
			const projectIds = scopes.map((s) => s.projectId);
			const effectiveFormPerms: UserPermissions =
				formRole === 'admin'
					? { ...EMPTY_PERMS, canExecContainers: Boolean(formPerms.canExecContainers) }
					: formPerms;
			if (editingUser) {
				const updated = await api.system.updateUser(editingUser.id, {
					name: formName.trim(),
					role: formRole,
					permissions: effectiveFormPerms,
					...(showPasswordReset && formPassword ? { password: formPassword } : {}),
					projectIds,
					projectScopes: scopes
				});
				users = users.map((u) => (u.id === updated.id ? updated : u));
				if (updated.id === authStore.user?.id) {
					await authStore.checkStatus();
				}
				toast.add({
					title: 'Permissions updated',
					description: `Saved role and capabilities for ${updated.name}.`,
					variant: 'success'
				});
				showUserModal = false;
			} else {
				const res = await authApi.createInvitation({
					email: formEmail.trim(),
					role: formRole,
					permissions: effectiveFormPerms,
					projectScopes: scopes,
					expiresInHours: Number(formExpiryHours) || 72
				});
				revealedInviteEmail = res.invitation.email;
				revealedInviteUrl = `${window.location.origin}${res.invitePath}`;
				showUserModal = false;
				revealOpen = true;
				onInvited?.();
			}
		} catch (err: unknown) {
			toast.add(
				errorToastOptions(
					editingUser ? 'Failed to save user' : 'Failed to create invitation',
					err instanceof Error ? err.message : undefined
				)
			);
		} finally {
			isSaving = false;
		}
	}

	async function confirmDelete() {
		if (!deletingUser) return;
		const target = deletingUser;
		deletingUser = null;
		try {
			await api.system.deleteUser(target.id);
			users = users.filter((u) => u.id !== target.id);
			toast.add({
				title: 'User removed',
				description: `Revoked sessions and removed ${target.email}.`,
				variant: 'default'
			});
		} catch (err: unknown) {
			toast.add(
				errorToastOptions('Failed to delete user', err instanceof Error ? err.message : undefined)
			);
		}
	}

	function scopeSummary(u: AdminUserSummary): string {
		if (u.role === 'admin') return 'All workspaces & host runtime';
		const scopes = u.projectScopes || [];
		if (scopes.length === 0) {
			if (!u.projectIds || u.projectIds.length === 0) return 'No projects assigned';
			return u.projectIds.map((id) => projects.find((p) => p.id === id)?.name || id).join(', ');
		}
		return scopes
			.map((sc) => {
				const pName = projects.find((p) => p.id === sc.projectId)?.name || sc.projectId;
				return sc.serviceIds && sc.serviceIds.length > 0
					? `${pName} (${sc.serviceIds.length} svc)`
					: pName;
			})
			.join(', ');
	}

	function permissionCount(u: AdminUserSummary): number {
		if (u.role === 'admin') return 12;
		if (!u.permissions) return 0;
		return Object.values(u.permissions).filter(Boolean).length;
	}
</script>

<div class="flex flex-col gap-4">
	<div class="flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 flex-1 items-center gap-3">
			<SearchInput
				bind:value={search}
				placeholder="Search users by name or email..."
				class="w-full max-w-xs"
			/>
			<span class="text-[13px] whitespace-nowrap text-[var(--text-tertiary)] tabular-nums">
				{filteredUsers.length}
				{filteredUsers.length === 1 ? 'account' : 'accounts'}
			</span>
		</div>

		<Button variant="primary" size="sm" onclick={openInvite}>
			<Plus size={14} />
			<span>Invite user</span>
		</Button>
	</div>

	<DataTable
		columns={[
			{ key: 'name', label: 'User', render: userCol },
			{ key: 'role', label: 'Role', render: roleCol },
			{ key: 'capabilities', label: 'Capabilities', render: capabilitiesCol },
			{ key: 'scope', label: 'Workspace scope', render: scopeCol }
		]}
		rows={filteredUsers}
		keyExtractor={(u) => u.id}
		loading={isLoading}
		skeletonRows={3}
		pageSize={10}
		itemName="users"
		stickyActions={true}
		emptyMessage={search ? 'No accounts match your filter.' : 'No user accounts found.'}
		actions={userActions}
	/>
</div>

{#snippet userCol(u: AdminUserSummary)}
	<div class="flex items-center gap-2.5">
		<UserCircle size={20} class="shrink-0 text-[var(--text-tertiary)]" />
		<div class="flex min-w-0 flex-col">
			<span class="truncate text-[13px] font-medium text-[var(--text-primary)]">{u.name}</span>
			<span class="truncate text-xs text-[var(--text-tertiary)]">{u.email}</span>
		</div>
	</div>
{/snippet}

{#snippet roleCol(u: AdminUserSummary)}
	<Badge variant={u.role === 'admin' ? 'info' : 'neutral'}>{u.role}</Badge>
{/snippet}

{#snippet capabilitiesCol(u: AdminUserSummary)}
	<span class="text-xs text-[var(--text-secondary)] tabular-nums">
		{u.role === 'admin' ? 'Full access' : `${permissionCount(u)} / 13 enabled`}
	</span>
{/snippet}

{#snippet scopeCol(u: AdminUserSummary)}
	<span class="text-xs text-[var(--text-secondary)]">{scopeSummary(u)}</span>
{/snippet}

{#snippet userActions(u: AdminUserSummary)}
	<RowActionsMenu
		itemName={u.email}
		actions={[
			{ label: 'Edit permissions', onselect: () => openEdit(u) },
			...(u.id !== authStore.user?.id
				? [{ label: 'Remove user', danger: true, onselect: () => (deletingUser = u) }]
				: [])
		]}
	/>
{/snippet}

<!-- Redesigned Progressive-Disclosure Invite / Edit Modal -->
<Modal
	open={showUserModal}
	onclose={() => (showUserModal = false)}
	size="lg"
	icon={UsersThree}
	title={editingUser ? `Edit access — ${editingUser.name}` : 'Invite user'}
	subtitle={editingUser
		? 'Changing roles or permissions revokes existing sessions automatically.'
		: 'Generate a single-use link. The invited user sets their own name and password.'}
>
	<div class="flex flex-col gap-5">
		<!-- 1. Identity & Role Preset -->
		<div class="flex flex-col gap-3">
			<div class="grid grid-cols-1 gap-3 {editingUser ? 'sm:grid-cols-2' : 'sm:grid-cols-3'}">
				{#if editingUser}
					<Field label="Display name" required={true}>
						<Input bind:value={formName} placeholder="Alex" />
					</Field>
				{/if}
				<div class={editingUser ? '' : 'sm:col-span-2'}>
					<Field label="Email address" required={true}>
						<Input
							bind:value={formEmail}
							type="email"
							placeholder="teammate@example.com"
							disabled={Boolean(editingUser)}
						/>
					</Field>
				</div>
				{#if !editingUser}
					<Field label="Expires in (hours)">
						<Input type="number" bind:value={formExpiryHours} min="1" max="168" />
					</Field>
				{/if}
			</div>

			<div class="flex flex-col gap-1.5">
				<span class="text-xs font-medium text-[var(--text-secondary)]">Role preset</span>
				<div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
					{#each ROLE_CARDS as card (card.id)}
						{@const active = activeCardId === card.id}
						<button
							type="button"
							onclick={() => selectRoleCard(card.id)}
							class="flex cursor-pointer flex-col gap-0.5 rounded-[var(--radius-sm)] border px-3 py-2.5 text-left transition-colors {active
								? 'border-[var(--accent)] bg-[var(--accent-muted)]'
								: 'border-[var(--border)] bg-[var(--bg-panel)] hover:bg-[var(--bg-surface)]'}"
						>
							<span class="text-[13px] font-semibold text-[var(--text-primary)]">{card.label}</span>
							<span class="text-xs text-[var(--text-tertiary)]">{card.desc}</span>
						</button>
					{/each}
				</div>
			</div>
		</div>

		<!-- 2. Workspace Scope (non-admin only) -->
		{#if formRole === 'admin'}
			<div
				class="flex items-start gap-2.5 rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-panel)] px-3.5 py-2.5 text-xs text-[var(--text-secondary)]"
			>
				<ShieldCheck size={16} class="mt-0.5 shrink-0 text-[var(--status-green)]" />
				<span>
					Administrators hold all 12 standard capabilities across every workspace. Container exec
					remains explicit opt-in below.
				</span>
			</div>
		{:else}
			<div class="flex flex-col gap-2.5 border-t border-[var(--border-subtle)] pt-4">
				<div class="flex flex-wrap items-center justify-between gap-2">
					<span class="text-[13px] font-medium text-[var(--text-primary)]">Workspace scope</span>
					<div
						class="inline-flex rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-panel)] p-0.5 text-xs"
					>
						<button
							type="button"
							onclick={() => (formScopeMode = 'all')}
							class="cursor-pointer rounded px-2.5 py-1 transition-colors {formScopeMode === 'all'
								? 'bg-[var(--accent-muted)] font-medium text-[var(--accent-text)]'
								: 'text-[var(--text-secondary)] hover:text-[var(--text-primary)]'}"
						>
							All projects
						</button>
						<button
							type="button"
							onclick={() => (formScopeMode = 'selected')}
							class="cursor-pointer rounded px-2.5 py-1 transition-colors {formScopeMode ===
							'selected'
								? 'bg-[var(--accent-muted)] font-medium text-[var(--accent-text)]'
								: 'text-[var(--text-secondary)] hover:text-[var(--text-primary)]'}"
						>
							Selected ({enabledProjectCount})
						</button>
					</div>
				</div>

				{#if formScopeMode === 'selected'}
					{#if projects.length === 0}
						<span class="text-xs text-[var(--text-tertiary)]">No projects created yet.</span>
					{:else}
						<div class="flex flex-col gap-2">
							{#each projects as proj (proj.id)}
								{@const sc = formScopes[proj.id] || { enabled: false, serviceIds: [] }}
								{@const projServices = services.filter((s) => s.projectId === proj.id)}
								<div
									class="rounded-[var(--radius-sm)] border px-3 py-2 {sc.enabled
										? 'border-[var(--accent)]/40 bg-[var(--bg-surface)]'
										: 'border-[var(--border-subtle)] bg-[var(--bg-panel)]'}"
								>
									<div class="flex items-center justify-between gap-2">
										<label class="flex min-w-0 cursor-pointer items-center gap-2">
											<Checkbox
												checked={sc.enabled}
												onCheckedChange={() => toggleProjectScope(proj.id)}
											/>
											<span class="truncate text-xs font-medium text-[var(--text-primary)]">
												{proj.name}
											</span>
										</label>
										{#if sc.enabled && projServices.length > 0}
											<button
												type="button"
												onclick={() =>
													(expandedProjectServices = {
														...expandedProjectServices,
														[proj.id]: !expandedProjectServices[proj.id]
													})}
												class="cursor-pointer border-0 bg-transparent text-[11px] font-medium text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
											>
												{sc.serviceIds.length === 0
													? 'All services'
													: `${sc.serviceIds.length} svc`}
											</button>
										{/if}
									</div>
									{#if sc.enabled && expandedProjectServices[proj.id] && projServices.length > 0}
										<div
											class="mt-2 flex flex-wrap gap-1.5 border-t border-[var(--border-subtle)] pt-2"
										>
											{#each projServices as svc (svc.id)}
												{@const svcActive = sc.serviceIds.includes(svc.id)}
												<button
													type="button"
													onclick={() => toggleServiceScope(proj.id, svc.id)}
													class="cursor-pointer rounded border px-2 py-0.5 text-[11px] {svcActive
														? 'border-[var(--accent)]/50 bg-[var(--accent-muted)] font-medium text-[var(--accent-text)]'
														: 'border-[var(--border)] bg-[var(--bg-panel)] text-[var(--text-tertiary)] hover:text-[var(--text-primary)]'}"
												>
													{svc.name}
												</button>
											{/each}
										</div>
									{/if}
								</div>
							{/each}
						</div>
					{/if}
				{/if}
			</div>
		{/if}

		<!-- 3. Fine-grained Permissions (Progressive Disclosure) -->
		<div class="rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-panel)]">
			<button
				type="button"
				onclick={() => (showCustomPerms = !showCustomPerms)}
				class="flex w-full cursor-pointer items-center justify-between border-0 bg-transparent px-3.5 py-2.5 text-left text-xs font-medium text-[var(--text-primary)]"
			>
				<span class="flex items-center gap-2">
					<ShieldCheck size={15} class="text-[var(--text-secondary)]" />
					{formRole === 'admin'
						? 'Optional container exec privilege'
						: `Customize permissions (${enabledPermCount}/13 enabled)`}
					{#if activeCardId === 'custom'}
						<Badge variant="secondary">Custom</Badge>
					{/if}
				</span>
				{#if showCustomPerms}
					<CaretDown size={14} />
				{:else}
					<CaretRight size={14} />
				{/if}
			</button>
			{#if showCustomPerms}
				<div class="border-t border-[var(--border-subtle)] p-3">
					{#if formRole === 'admin'}
						<label class="flex cursor-pointer items-start gap-2.5 text-xs">
							<Checkbox
								checked={formPerms.canExecContainers}
								onCheckedChange={() => togglePerm('canExecContainers')}
								class="mt-0.5 shrink-0"
							/>
							<div class="flex flex-col gap-0.5">
								<span class="flex items-center gap-1.5 font-medium text-[var(--text-primary)]">
									Execute in containers (opt-in)
									<Badge variant="error">Sensitive</Badge>
								</span>
								<span class="text-[var(--text-tertiary)]">
									Allows MCP/CLI container exec and scheduled cron jobs on owned workloads.
								</span>
							</div>
						</label>
					{:else}
						<div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
							{#each PERM_GROUPS as group (group.title)}
								<div class="flex flex-col gap-1.5">
									<span class="text-[11px] font-semibold text-[var(--text-secondary)]">
										{group.title}
									</span>
									{#each group.items as item (item.key)}
										<label class="flex cursor-pointer items-start gap-2 py-0.5 text-xs">
											<Checkbox
												checked={formPerms[item.key]}
												onCheckedChange={() => togglePerm(item.key)}
												class="mt-0.5 shrink-0"
											/>
											<div class="flex min-w-0 flex-col">
												<span class="font-medium text-[var(--text-primary)]">{item.label}</span>
												<span class="text-[11px] text-[var(--text-tertiary)]">{item.hint}</span>
											</div>
										</label>
									{/each}
								</div>
							{/each}
						</div>
					{/if}
				</div>
			{/if}
		</div>

		<!-- Optional password reset on existing user edit -->
		{#if editingUser}
			<div class="rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-panel)]">
				<button
					type="button"
					onclick={() => (showPasswordReset = !showPasswordReset)}
					class="flex w-full cursor-pointer items-center justify-between border-0 bg-transparent px-3.5 py-2.5 text-left text-xs font-medium text-[var(--text-secondary)]"
				>
					<span>Reset password (optional)</span>
					{#if showPasswordReset}
						<CaretDown size={14} />
					{:else}
						<CaretRight size={14} />
					{/if}
				</button>
				{#if showPasswordReset}
					<div class="border-t border-[var(--border-subtle)] p-3">
						<Field label="New password (min 8 characters)" error={passwordError}>
							<PasswordInput
								bind:value={formPassword}
								size="sm"
								placeholder="Leave blank to keep current password"
							/>
						</Field>
					</div>
				{/if}
			</div>
		{/if}
	</div>

	{#snippet footer()}
		<Button variant="secondary" size="sm" onclick={() => (showUserModal = false)}>Cancel</Button>
		<Button variant="primary" size="sm" onclick={handleSubmit} disabled={isSaving || !isFormValid}>
			{isSaving ? 'Saving…' : editingUser ? 'Save changes' : 'Create invite link'}
		</Button>
	{/snippet}
</Modal>

<!-- One-Time Invite Link Reveal Modal -->
<Modal
	open={revealOpen}
	onclose={() => (revealOpen = false)}
	icon={LinkSimple}
	title="Share Invitation Link"
	subtitle="This single-use link is shown once and stored as a SHA-256 hash."
	size="md"
>
	<div class="flex flex-col gap-3">
		<Banner variant="alert" size="sm">
			<span>
				Send this link securely to <strong>{revealedInviteEmail}</strong>. They will choose their
				own display name and password.
			</span>
		</Banner>
		<div
			class="flex items-center gap-2 rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-shell)] p-2.5"
		>
			<code class="min-w-0 flex-1 truncate font-mono text-xs text-[var(--text-primary)]">
				{revealedInviteUrl}
			</code>
			<CopyButton text={revealedInviteUrl} label="Copy link" variant="button" />
		</div>
	</div>
	{#snippet footer()}
		<Button variant="primary" size="sm" onclick={() => (revealOpen = false)}>Done</Button>
	{/snippet}
</Modal>

<ConfirmDialog
	open={deletingUser !== null}
	title="Remove user account?"
	description={deletingUser
		? `Removing "${deletingUser.email}" revokes all active sessions and project access immediately.`
		: ''}
	confirmText="Remove user"
	variant="danger"
	oncancel={() => (deletingUser = null)}
	onconfirm={confirmDelete}
/>
