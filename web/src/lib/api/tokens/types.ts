import type { UserPermissions } from '../auth/types';
import {
	PERMISSION_OPTIONS,
	PRESET_PERMISSIONS,
	type PermissionOption,
	type RolePreset,
	type TokenPreset
} from '../auth/presets';

export type { PermissionOption, RolePreset, TokenPreset };
export const TOKEN_PRESET_PERMISSIONS = PRESET_PERMISSIONS;
export const TOKEN_PERMISSION_OPTIONS = PERMISSION_OPTIONS;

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
