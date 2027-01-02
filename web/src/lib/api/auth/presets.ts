import type { PermissionKey, UserPermissions } from './types';

export type RolePreset = 'observer' | 'operator' | 'sysadmin';
export type TokenPreset = RolePreset | 'custom';

export interface PermissionOption {
	key: PermissionKey;
	label: string;
	hint: string;
	sensitive?: boolean;
}

export const EMPTY_PERMISSIONS: UserPermissions = {
	canCreateProjects: false,
	canDeleteProjects: false,
	canCreateServices: false,
	canDeployServices: false,
	canDeleteServices: false,
	canRevealSecrets: false,
	canExecContainers: false,
	canManageDomains: false,
	canManageBackups: false,
	canAccessRuntime: false,
	canControlRuntime: false,
	canViewMonitoring: false,
	canViewActivity: false
};

export const PRESET_PERMISSIONS: Record<RolePreset, UserPermissions> = {
	observer: {
		...EMPTY_PERMISSIONS,
		canAccessRuntime: true,
		canViewMonitoring: true,
		canViewActivity: true
	},
	operator: {
		...EMPTY_PERMISSIONS,
		canDeployServices: true,
		canManageDomains: true,
		canManageBackups: true,
		canAccessRuntime: true,
		canControlRuntime: true,
		canViewMonitoring: true,
		canViewActivity: true
	},
	sysadmin: {
		canCreateProjects: true,
		canDeleteProjects: true,
		canCreateServices: true,
		canDeployServices: true,
		canDeleteServices: true,
		canRevealSecrets: false, // Always OFF by default — requires explicit opt-in
		canExecContainers: false, // Always OFF by default — requires explicit opt-in
		canManageDomains: true,
		canManageBackups: true,
		canAccessRuntime: true,
		canControlRuntime: true,
		canViewMonitoring: true,
		canViewActivity: true
	}
};

export const PRESET_META: Record<
	RolePreset,
	{ label: string; tokenLabel: string; description: string }
> = {
	observer: {
		label: 'Observer',
		tokenLabel: 'Observer (read-only)',
		description: 'Read monitoring, activity logs, and runtime inventory.'
	},
	operator: {
		label: 'Operator',
		tokenLabel: 'Operator (deploy & ops, no deletes)',
		description: 'Deploy services, manage domains/backups, and control runtime without deletes.'
	},
	sysadmin: {
		label: 'Sysadmin',
		tokenLabel: 'Sysadmin (full, secret reveal OFF)',
		description: 'Full management capabilities; secret reveal and container exec remain opt-in.'
	}
};

export const ROLE_PRESET_ORDER: RolePreset[] = ['observer', 'operator', 'sysadmin'];

export const PERMISSION_OPTIONS: PermissionOption[] = [
	{
		key: 'canViewMonitoring',
		label: 'View Monitoring & Resources',
		hint: 'Read projects, services, logs, domains, and metrics'
	},
	{
		key: 'canViewActivity',
		label: 'View Activity & Audit',
		hint: 'Read security audit logs and operational events'
	},
	{
		key: 'canAccessRuntime',
		label: 'Inspect Runtime',
		hint: 'List containers, images, volumes, networks, pods, and quadlets'
	},
	{
		key: 'canDeployServices',
		label: 'Deploy & Update Services',
		hint: 'Start, stop, restart, deploy, rollback, update env, and manage quadlets'
	},
	{
		key: 'canControlRuntime',
		label: 'Control Runtime & GC',
		hint: 'Start, stop, restart, remove runtime artifacts and run GC'
	},
	{
		key: 'canManageDomains',
		label: 'Manage Domains & Ingress',
		hint: 'Create, update, delete domains, revalidate DNS, reload Caddy'
	},
	{
		key: 'canManageBackups',
		label: 'Manage Backups',
		hint: 'List, create, delete, and restore volume snapshots'
	},
	{ key: 'canCreateProjects', label: 'Create Projects', hint: 'Create new project workspaces' },
	{ key: 'canDeleteProjects', label: 'Delete Projects', hint: 'Delete empty project workspaces' },
	{
		key: 'canCreateServices',
		label: 'Create Services',
		hint: 'Create new services in accessible projects'
	},
	{
		key: 'canDeleteServices',
		label: 'Delete Services',
		hint: 'Delete services and optionally their volumes'
	},
	{
		key: 'canRevealSecrets',
		label: 'Reveal Secret Values',
		hint: 'Decrypt and return secret environment variables (disabled by default)',
		sensitive: true
	},
	{
		key: 'canExecContainers',
		label: 'Execute in Containers',
		hint: 'Run non-interactive commands inside GOPOD-managed workload containers (disabled by default). Commands can read that container environment and secrets; redaction only masks exact plaintext matches.',
		sensitive: true
	}
];

export const PERMISSION_KEYS = Object.keys(EMPTY_PERMISSIONS) as PermissionKey[];

export function exceedsPermissions(
	requested: UserPermissions,
	ceiling: UserPermissions
): PermissionKey[] {
	return PERMISSION_KEYS.filter((k) => Boolean(requested[k]) && !ceiling[k]);
}

export function presetAllowedFor(preset: RolePreset, ceiling: UserPermissions): boolean {
	return exceedsPermissions(PRESET_PERMISSIONS[preset], ceiling).length === 0;
}

export function inferPreset(perms: UserPermissions): TokenPreset {
	for (const preset of ROLE_PRESET_ORDER) {
		const target = PRESET_PERMISSIONS[preset];
		if (PERMISSION_KEYS.every((k) => Boolean(perms[k]) === Boolean(target[k]))) {
			return preset;
		}
	}
	return 'custom';
}

export function clampPermissionsToCeiling(
	perms: UserPermissions,
	ceiling: UserPermissions
): UserPermissions {
	const out = { ...EMPTY_PERMISSIONS };
	for (const k of PERMISSION_KEYS) {
		out[k] = Boolean(perms[k]) && Boolean(ceiling[k]);
	}
	return out;
}
