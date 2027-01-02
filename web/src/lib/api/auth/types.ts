export interface UserPermissions {
	canCreateProjects: boolean;
	canDeleteProjects: boolean;
	canCreateServices: boolean;
	canDeployServices: boolean;
	canDeleteServices: boolean;
	canRevealSecrets: boolean;
	canExecContainers: boolean;
	canManageDomains: boolean;
	canManageBackups: boolean;
	canAccessRuntime: boolean;
	canControlRuntime: boolean;
	canViewMonitoring: boolean;
	canViewActivity: boolean;
}

export type PermissionKey = keyof UserPermissions;

export interface ProjectScope {
	projectId: string;
	serviceIds: string[];
}

export interface User {
	id: string;
	email: string;
	name: string;
	role: string;
	permissions?: UserPermissions;
	totpEnabled?: boolean;
	createdAt: string;
}

export interface SessionSummary {
	id: string;
	userId: string;
	userName?: string;
	userEmail?: string;
	userRole?: string;
	ipAddress: string;
	userAgent: string;
	device: string;
	isCurrent: boolean;
	lastSeenAt: string;
	expiresAt: string;
	createdAt: string;
}

export interface AuthStatus {
	initialized: boolean;
	authenticated: boolean;
	user?: User;
}

export interface AuthResponse {
	user?: User;
	token?: string;
	mfaRequired?: boolean;
	mfaToken?: string;
	usedRecovery?: boolean;
}

export interface MFASetupResponse {
	secret: string;
	uri: string;
	account: string;
	issuer: string;
}

export interface SetupPayload {
	name: string;
	email: string;
	password: string;
}

export interface LoginPayload {
	email: string;
	password: string;
}

export interface Invitation {
	id: string;
	email: string;
	role: 'admin' | 'member';
	permissions: UserPermissions;
	projectScopes: ProjectScope[];
	invitedBy: string;
	status: 'pending' | 'accepted' | 'expired';
	expiresAt: string;
	acceptedAt?: string;
	createdAt: string;
}

export interface CreateInvitationPayload {
	email: string;
	role: 'admin' | 'member';
	permissions?: UserPermissions;
	projectScopes?: ProjectScope[];
	expiresInHours?: number;
}

export interface CreateInvitationResponse {
	invitation: Invitation;
	token: string;
	invitePath: string;
}

export interface InvitationPreview {
	email: string;
	role: 'admin' | 'member';
	expiresAt: string;
	status: 'pending' | 'accepted' | 'expired';
	valid: boolean;
}
