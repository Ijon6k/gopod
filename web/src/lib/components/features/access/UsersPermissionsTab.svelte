<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import { projects, services } from '$lib/data';
	import { authStore } from '$lib/stores/auth.svelte';
	import type { AdminUserSummary } from '$lib/api/system/types';
	import type { PermissionKey, ProjectScope, UserPermissions } from '$lib/api/auth/types';
	import {
		EMPTY_PERMISSIONS,
		PRESET_META,
		PRESET_PERMISSIONS,
		ROLE_PRESET_ORDER
	} from '$lib/api/auth/presets';
	import {
		Badge,
		Button,
		Checkbox,
		ConfirmDialog,
		DataTable,
		Field,
		PasswordInput,
		Input,
		Modal,
		RowActionsMenu,
		SearchInput,
		Select
	} from '$lib/components/ui';
	import { useKumoToastManager } from 'kumo-svelte';
	import { errorToastOptions } from '$lib/utils/toast';
	import { Plus, ShieldCheck, UserCircle, UsersThree } from 'phosphor-svelte';

	const toast = useKumoToastManager();

	const EMPTY_PERMS: UserPermissions = EMPTY_PERMISSIONS;

	const PRESETS: Record<string, { label: string; perms: UserPermissions }> = {
		...Object.fromEntries(
			ROLE_PRESET_ORDER.map((k) => [
				k,
				{ label: PRESET_META[k].label, perms: PRESET_PERMISSIONS[k] }
			])
		),
		clear: {
			label: 'Minimal',
			perms: { ...EMPTY_PERMISSIONS }
		}
	};

	const PERM_GROUPS: {
		title: string;
		items: { key: PermissionKey; label: string; hint: string }[];
	}[] = [
		{
			title: 'Projects & services',
			items: [
				{
					key: 'canCreateProjects',
					label: 'Create projects',
					hint: 'Create new project workspaces'
				},
				{ key: 'canDeleteProjects', label: 'Delete projects', hint: 'Remove assigned projects' },
				{
					key: 'canCreateServices',
					label: 'Create services',
					hint: 'Add services inside assigned projects'
				},
				{
					key: 'canDeployServices',
					label: 'Deploy & manage',
					hint: 'Build, deploy, start/stop, edit env'
				},
				{
					key: 'canDeleteServices',
					label: 'Delete services',
					hint: 'Destroy services and workloads'
				}
			]
		},
		{
			title: 'Secrets, domains & backups',
			items: [
				{
					key: 'canRevealSecrets',
					label: 'Reveal secrets',
					hint: 'View secret env vars & webhook tokens'
				},
				{
					key: 'canManageDomains',
					label: 'Manage domains',
					hint: 'Configure Caddy routes & TLS'
				},
				{
					key: 'canManageBackups',
					label: 'Manage backups',
					hint: 'Create, restore & schedule snapshots'
				}
			]
		},
		{
			title: 'Engine & observability',
			items: [
				{
					key: 'canViewMonitoring',
					label: 'View monitoring',
					hint: 'Telemetry charts & HTTP traffic'
				},
				{
					key: 'canViewActivity',
					label: 'View activity',
					hint: 'Deployment activity & engine events'
				},
				{
					key: 'canAccessRuntime',
					label: 'Read host runtime',
					hint: 'Inspect containers, images & volumes'
				},
				{
					key: 'canControlRuntime',
					label: 'Control runtime',
					hint: 'Start/stop containers & open terminal'
				},
				{
					key: 'canExecContainers',
					label: 'Execute in containers',
					hint: 'Run non-interactive commands via MCP (opt-in, audited)'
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

	// Form state
	let formName = $state('');
	let formEmail = $state('');
	let formPassword = $state('');
	let formRole = $state<'admin' | 'member'>('member');
	let formPerms = $state<UserPermissions>({ ...EMPTY_PERMS });
	let formScopes = $state<Record<string, { enabled: boolean; serviceIds: string[] }>>({});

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

	let activePresetKey = $derived.by(() => {
		const keys = Object.keys(EMPTY_PERMS) as PermissionKey[];
		for (const [presetKey, preset] of Object.entries(PRESETS)) {
			if (keys.every((k) => Boolean(formPerms[k]) === Boolean(preset.perms[k]))) {
				return presetKey;
			}
		}
		return 'custom';
	});

	let enabledProjectCount = $derived(Object.values(formScopes).filter((sc) => sc.enabled).length);

	let passwordError = $derived(
		formPassword.length > 0 && formPassword.length < 8
			? 'Password must be at least 8 characters'
			: undefined
	);

	let isFormValid = $derived(
		formName.trim().length > 0 &&
			(editingUser !== null || formEmail.trim().length > 0) &&
			(editingUser !== null
				? formPassword.length === 0 || formPassword.length >= 8
				: formPassword.length >= 8)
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

	function openCreate() {
		editingUser = null;
		formName = '';
		formEmail = '';
		formPassword = '';
		formRole = 'member';
		formPerms = { ...EMPTY_PERMS };
		formScopes = buildScopeMap();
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
		showUserModal = true;
	}

	function applyPreset(key: string) {
		const preset = PRESETS[key];
		if (!preset) return;
		formPerms = { ...preset.perms };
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
		const nextSvcs = exists
			? cur.serviceIds.filter((s) => s !== serviceId)
			: [...cur.serviceIds, serviceId];
		formScopes = {
			...formScopes,
			[projectId]: { enabled: true, serviceIds: nextSvcs }
		};
	}

	function serializeScopes(): ProjectScope[] {
		const scopes: ProjectScope[] = [];
		for (const [projectId, entry] of Object.entries(formScopes)) {
			if (entry.enabled) {
				scopes.push({ projectId, serviceIds: entry.serviceIds });
			}
		}
		return scopes;
	}

	async function handleSubmit() {
		if (isSaving) return;
		isSaving = true;
		try {
			const scopes = formRole === 'admin' ? [] : serializeScopes();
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
					...(formPassword ? { password: formPassword } : {}),
					projectIds,
					projectScopes: scopes
				});
				users = users.map((u) => (u.id === updated.id ? updated : u));
				toast.add({
					title: 'Permissions updated',
					description: `Saved role and capabilities for ${updated.name}.`,
					variant: 'success'
				});
			} else {
				const created = await api.system.createUser({
					name: formName.trim(),
					email: formEmail.trim(),
					password: formPassword,
					role: formRole,
					permissions: effectiveFormPerms,
					projectIds,
					projectScopes: scopes
				});
				users = [...users, created];
				toast.add({
					title: 'User created',
					description: `${created.name} added to access control.`,
					variant: 'success'
				});
			}
			showUserModal = false;
		} catch (err: unknown) {
			toast.add(
				errorToastOptions('Failed to save user', err instanceof Error ? err.message : undefined)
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
		const perms = u.permissions;
		if (!perms) return 0;
		return Object.values(perms).filter(Boolean).length;
	}
</script>

<div class="flex flex-col gap-4">
	<!-- Toolbar -->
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

		<Button variant="primary" size="sm" onclick={openCreate}>
			<Plus size={14} />
			<span>Add user</span>
		</Button>
	</div>

	<!-- Standard Kumo DataTable -->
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
		{#if u.role === 'admin'}
			<ShieldCheck size={16} class="shrink-0 text-[var(--status-green)]" />
		{:else}
			<UserCircle size={16} class="shrink-0 text-[var(--text-tertiary)]" />
		{/if}
		<div class="flex min-w-0 flex-col">
			<div class="flex items-center gap-1.5">
				<span class="truncate font-medium text-[var(--text-primary)]">{u.name}</span>
				{#if authStore.user?.id === u.id}
					<Badge variant="secondary">You</Badge>
				{/if}
			</div>
			<span class="truncate text-xs text-[var(--text-tertiary)]">{u.email}</span>
		</div>
	</div>
{/snippet}

{#snippet roleCol(u: AdminUserSummary)}
	<Badge variant={u.role === 'admin' ? 'success' : 'secondary'}>
		{u.role === 'admin' ? 'Admin' : 'Member'}
	</Badge>
{/snippet}

{#snippet capabilitiesCol(u: AdminUserSummary)}
	{#if u.role === 'admin'}
		<span class="text-[13px] text-[var(--text-secondary)]">Full access (12/12)</span>
	{:else}
		<span class="text-[13px] text-[var(--text-secondary)] tabular-nums">
			{permissionCount(u)} / 12 granted
		</span>
	{/if}
{/snippet}

{#snippet scopeCol(u: AdminUserSummary)}
	<span class="block max-w-md truncate text-[13px] text-[var(--text-secondary)]">
		{scopeSummary(u)}
	</span>
{/snippet}

{#snippet userActions(u: AdminUserSummary)}
	<RowActionsMenu
		itemName={u.name}
		actions={[
			{
				label: 'Edit permissions',
				onselect: () => openEdit(u)
			},
			...(authStore.user?.id !== u.id
				? [
						{
							label: 'Remove user',
							danger: true,
							onselect: () => (deletingUser = u)
						}
					]
				: [])
		]}
	/>
{/snippet}

<!-- Create / Edit User Modal -->
<Modal
	open={showUserModal}
	onclose={() => (showUserModal = false)}
	size="2xl"
	icon={UsersThree}
	title={editingUser ? `Edit permissions — ${editingUser.name}` : 'Create user account'}
	subtitle="Changing roles or permissions revokes existing sessions automatically."
>
	<div class="grid grid-cols-1 gap-x-5 gap-y-4 sm:grid-cols-2">
		<Field label="Display name">
			<Input bind:value={formName} placeholder="Alex" class="text-[13px]" />
		</Field>
		<Field label="Email address">
			<Input
				bind:value={formEmail}
				type="email"
				placeholder="alex@homelab.local"
				disabled={Boolean(editingUser)}
				class="text-[13px]"
			/>
		</Field>
		<Field
			label={editingUser ? 'New password' : 'Password (min 8 characters)'}
			error={passwordError}
		>
			<PasswordInput
				bind:value={formPassword}
				size="sm"
				placeholder={editingUser ? 'Leave blank to keep current password' : 'Enter password'}
				class="text-[13px]"
			/>
		</Field>
		<Select
			label="Account role"
			required={true}
			value={formRole}
			onValueChange={(v: unknown) => {
				if (v === 'admin' || v === 'member') formRole = v;
			}}
			options={[
				{ label: 'Member (scoped capabilities & projects)', value: 'member' },
				{ label: 'Administrator (full cluster access)', value: 'admin' }
			]}
			size="base"
		/>
	</div>

	{#if formRole === 'admin'}
		<div class="flex flex-col gap-3">
			<div
				class="flex items-start gap-2.5 rounded-lg border border-[var(--border)] bg-[var(--bg-panel)] px-4 py-3 text-[13px] text-[var(--text-secondary)]"
			>
				<ShieldCheck size={16} class="mt-0.5 shrink-0 text-[var(--status-green)]" />
				<span class="leading-relaxed">
					Administrators hold all 12 standard capabilities across every project workspace and the
					host Podman runtime.
				</span>
			</div>
			<label
				class="flex cursor-pointer items-start gap-2.5 rounded-lg border border-[var(--border)] bg-[var(--bg-panel)] px-4 py-3 text-[13px] transition-colors hover:bg-[var(--bg-surface)]"
			>
				<Checkbox
					checked={formPerms.canExecContainers}
					onCheckedChange={() => togglePerm('canExecContainers')}
					class="mt-0.5 shrink-0"
				/>
				<div class="flex min-w-0 flex-col gap-0.5">
					<span class="flex items-center gap-2 font-medium text-[var(--text-primary)]">
						Allow non-interactive container exec (opt-in)
						<Badge variant="error">Sensitive</Badge>
					</span>
					<span class="text-xs leading-snug text-[var(--text-tertiary)]">
						Enables MCP/CLI <code>container_exec</code> on GOPOD-managed workloads. Commands can read
						that container&apos;s environment and secrets; redaction only masks exact plaintext matches.
					</span>
				</div>
			</label>
		</div>
	{:else}
		<div class="flex flex-col gap-3.5 border-t border-[var(--border-subtle)] pt-5">
			<div class="flex flex-wrap items-center justify-between gap-3">
				<div class="flex flex-col gap-0.5">
					<div class="flex items-center gap-2">
						<span class="text-[13px] font-medium text-[var(--text-primary)]">
							Capability permissions
						</span>
						<span class="text-xs text-[var(--text-tertiary)] tabular-nums">
							{enabledPermCount} / 13 enabled
						</span>
						{#if activePresetKey === 'custom'}
							<Badge variant="secondary">Custom</Badge>
						{/if}
					</div>
					<span class="text-xs text-[var(--text-tertiary)]">
						Default is deny-all. Start from a preset or grant only the capabilities this member
						needs.
					</span>
				</div>

				<div
					class="inline-flex flex-wrap items-center gap-1 rounded-lg border border-[var(--border)] bg-[var(--bg-panel)] p-1"
					role="group"
					aria-label="Permission presets"
				>
					{#each Object.entries(PRESETS) as [key, preset] (key)}
						{@const isActive = activePresetKey === key}
						<button
							type="button"
							onclick={() => applyPreset(key)}
							class="cursor-pointer rounded-md px-2.5 py-1 text-xs transition-colors {isActive
								? 'bg-[var(--accent-muted)] font-medium text-[var(--accent-text)] ring-1 ring-[var(--accent)]/40'
								: 'text-[var(--text-secondary)] hover:bg-[var(--bg-surface)] hover:text-[var(--text-primary)]'}"
						>
							{preset.label}
						</button>
					{/each}
				</div>
			</div>

			<div class="grid grid-cols-1 gap-3.5 lg:grid-cols-3">
				{#each PERM_GROUPS as group (group.title)}
					{@const groupEnabled = group.items.filter((i) => formPerms[i.key]).length}
					<div
						class="flex flex-col gap-1.5 rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-panel)] p-3"
					>
						<div class="flex items-center justify-between gap-2 px-1.5 pb-1">
							<span class="text-xs font-medium text-[var(--text-secondary)]">
								{group.title}
							</span>
							<span class="text-[11px] text-[var(--text-tertiary)] tabular-nums">
								{groupEnabled}/{group.items.length}
							</span>
						</div>
						{#each group.items as item (item.key)}
							{@const checked = formPerms[item.key]}
							<label
								class="flex cursor-pointer items-start gap-2.5 rounded-md border px-2 py-1.5 transition-colors select-none {checked
									? 'border-[var(--accent)]/30 bg-[var(--bg-surface)]'
									: 'border-transparent hover:bg-[var(--bg-surface)]/60'}"
							>
								<Checkbox
									{checked}
									onCheckedChange={() => togglePerm(item.key)}
									class="mt-0.5 shrink-0"
								/>
								<div class="flex min-w-0 flex-col gap-0.5">
									<span class="text-[13px] leading-snug font-medium text-[var(--text-primary)]">
										{item.label}
									</span>
									<span class="text-xs leading-snug text-[var(--text-tertiary)]">{item.hint}</span>
								</div>
							</label>
						{/each}
					</div>
				{/each}
			</div>
		</div>

		<div class="flex flex-col gap-3 border-t border-[var(--border-subtle)] pt-5">
			<div class="flex flex-wrap items-center justify-between gap-2">
				<div class="flex flex-col gap-0.5">
					<div class="flex items-center gap-2">
						<span class="text-[13px] font-medium text-[var(--text-primary)]">
							Project &amp; service workspace scope
						</span>
						{#if projects.length > 0}
							<span class="text-xs text-[var(--text-tertiary)] tabular-nums">
								{enabledProjectCount} / {projects.length} projects
							</span>
						{/if}
					</div>
					<span class="text-xs text-[var(--text-tertiary)]">
						Enable a project to grant access. Leave individual services unselected to allow the
						whole project.
					</span>
				</div>
			</div>

			{#if projects.length === 0}
				<span class="text-[13px] text-[var(--text-tertiary)]">No user projects exist yet.</span>
			{:else}
				<div class="grid grid-cols-1 gap-3 md:grid-cols-2">
					{#each projects as proj (proj.id)}
						{@const sc = formScopes[proj.id] || { enabled: false, serviceIds: [] }}
						{@const projServices = services.filter((s) => s.projectId === proj.id)}
						<div
							class="flex flex-col gap-2.5 rounded-lg border p-3.5 transition-colors {sc.enabled
								? 'border-[var(--accent)]/40 bg-[var(--bg-surface)]'
								: 'border-[var(--border-subtle)] bg-[var(--bg-panel)]'}"
						>
							<label class="flex cursor-pointer items-center justify-between gap-2 select-none">
								<div class="flex min-w-0 items-center gap-2.5">
									<Checkbox
										checked={sc.enabled}
										onCheckedChange={() => toggleProjectScope(proj.id)}
									/>
									<span class="truncate text-[13px] font-medium text-[var(--text-primary)]">
										{proj.name}
									</span>
								</div>
								{#if sc.enabled}
									<Badge variant="secondary">
										{sc.serviceIds.length === 0
											? 'All services'
											: `${sc.serviceIds.length} selected`}
									</Badge>
								{/if}
							</label>

							{#if sc.enabled && projServices.length > 0}
								<div class="flex flex-wrap gap-1.5 border-t border-[var(--border-subtle)] pt-2.5">
									{#each projServices as svc (svc.id)}
										{@const svcActive = sc.serviceIds.includes(svc.id)}
										<button
											type="button"
											onclick={() => toggleServiceScope(proj.id, svc.id)}
											class="cursor-pointer rounded-md border px-2.5 py-1 text-xs transition-colors {svcActive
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
		</div>
	{/if}

	{#snippet footer()}
		<Button variant="secondary" size="sm" onclick={() => (showUserModal = false)}>Cancel</Button>
		<Button variant="primary" size="sm" onclick={handleSubmit} disabled={isSaving || !isFormValid}>
			{isSaving ? 'Saving...' : editingUser ? 'Save changes' : 'Create user'}
		</Button>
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
