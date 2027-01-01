import type { PermissionKey, UserPermissions } from '../auth/types';

export type TokenPreset = 'observer' | 'operator' | 'sysadmin' | 'custom';

export interface APIToken {
	id: string;
	userId: string;
	userName?: string;
	userEmail?: string;
	name: string;
	prefix: string;
	preset: TokenPreset;
	permissions: UserPermissions;
	projectScope?: string;
	expiresAt?: string;
	lastUsedAt?: string;
	lastIp?: string;
	lastClient?: string;
	lastTool?: string;
	callCount: number;
	enabledTools?: number;
	totalTools?: number;
	revokedAt?: string;
	createdAt: string;
	isExpired: boolean;
	isRevoked: boolean;
}

export interface ToolCounts {
	enabled: number;
	total: number;
}

export interface ToolCountsResponse {
	total: number;
	presets: {
		observer: ToolCounts;
		operator: ToolCounts;
		sysadmin: ToolCounts;
		sysadminWithSecretReveal: ToolCounts;
	};
}

export interface CreateAPITokenPayload {
	name: string;
	preset: TokenPreset;
	permissions?: UserPermissions;
	projectScope?: string;
	expiresInDays?: number;
}

export interface CreateAPITokenResponse {
	token: string;
	apiToken: APIToken;
}

export interface UpdateAPITokenPayload {
	name?: string;
	preset?: TokenPreset;
	permissions?: UserPermissions;
	projectScope?: string;
}

export const TOKEN_PRESET_PERMISSIONS: Record<Exclude<TokenPreset, 'custom'>, UserPermissions> = {
	observer: {
		canCreateProjects: false,
		canDeleteProjects: false,
		canCreateServices: false,
		canDeployServices: false,
		canDeleteServices: false,
		canRevealSecrets: false,
		canExecContainers: false,
		canManageDomains: false,
		canManageBackups: false,
		canAccessRuntime: true,
		canControlRuntime: false,
		canViewMonitoring: true,
		canViewActivity: true
	},
	operator: {
		canCreateProjects: false,
		canDeleteProjects: false,
		canCreateServices: false,
		canDeployServices: true,
		canDeleteServices: false,
		canRevealSecrets: false,
		canExecContainers: false,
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

export interface PermissionOption {
	key: PermissionKey;
	label: string;
	hint: string;
	sensitive?: boolean;
}

export const TOKEN_PERMISSION_OPTIONS: PermissionOption[] = [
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
		hint: 'Run non-interactive commands inside GOPOD-managed workload containers with bounded output and audit logging (disabled by default)',
		sensitive: true
	}
];
