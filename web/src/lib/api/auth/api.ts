import apiClient from '../client';
import type {
	User,
	AuthStatus,
	AuthResponse,
	SetupPayload,
	LoginPayload,
	SessionSummary,
	MFASetupResponse,
	Invitation,
	CreateInvitationPayload,
	CreateInvitationResponse,
	InvitationPreview
} from './types';

export const authApi = {
	async getStatus(): Promise<AuthStatus> {
		const res = await apiClient.get<AuthStatus>('/auth/status');
		return res.data;
	},

	async setup(payload: SetupPayload): Promise<AuthResponse> {
		const res = await apiClient.post<AuthResponse>('/auth/setup', payload);
		return res.data;
	},

	async login(payload: LoginPayload): Promise<AuthResponse> {
		const res = await apiClient.post<AuthResponse>('/auth/login', payload);
		return res.data;
	},

	async verifyLoginMfa(mfaToken: string, code: string): Promise<AuthResponse> {
		const res = await apiClient.post<AuthResponse>('/auth/login/mfa', { mfaToken, code });
		return res.data;
	},

	async setupMfa(): Promise<MFASetupResponse> {
		const res = await apiClient.post<MFASetupResponse>('/auth/mfa/setup');
		return res.data;
	},

	async verifyMfa(code: string): Promise<{ enabled: boolean; recoveryCodes: string[] }> {
		const res = await apiClient.post<{ enabled: boolean; recoveryCodes: string[] }>(
			'/auth/mfa/verify',
			{ code }
		);
		return res.data;
	},

	async disableMfa(password: string, code: string): Promise<{ enabled: boolean }> {
		const res = await apiClient.post<{ enabled: boolean }>('/auth/mfa/disable', { password, code });
		return res.data;
	},

	async logout(): Promise<void> {
		await apiClient.post('/auth/logout');
	},

	async getMe(): Promise<{ user: User }> {
		const res = await apiClient.get<{ user: User }>('/auth/me');
		return res.data;
	},

	async changePassword(payload: {
		currentPassword: string;
		newPassword: string;
	}): Promise<{ message: string }> {
		const res = await apiClient.post<{ message: string }>('/auth/password', payload);
		return res.data;
	},

	async listMySessions(): Promise<SessionSummary[]> {
		const res = await apiClient.get<SessionSummary[]>('/auth/sessions');
		return res.data;
	},

	async revokeMySession(id: string): Promise<{ success: boolean; revokedCurrent: boolean }> {
		const res = await apiClient.delete<{ success: boolean; revokedCurrent: boolean }>(
			`/auth/sessions/${encodeURIComponent(id)}`
		);
		return res.data;
	},

	async revokeOtherSessions(): Promise<{ success: boolean; revokedCount: number }> {
		const res = await apiClient.post<{ success: boolean; revokedCount: number }>(
			'/auth/sessions/revoke-others'
		);
		return res.data;
	},

	async listInvitations(): Promise<Invitation[]> {
		const res = await apiClient.get<{ invitations: Invitation[] }>('/auth/invitations');
		return res.data.invitations ?? [];
	},

	async createInvitation(payload: CreateInvitationPayload): Promise<CreateInvitationResponse> {
		const res = await apiClient.post<CreateInvitationResponse>('/auth/invitations', payload);
		return res.data;
	},

	async revokeInvitation(id: string): Promise<{ deleted: boolean; id: string }> {
		const res = await apiClient.delete<{ deleted: boolean; id: string }>(
			`/auth/invitations/${encodeURIComponent(id)}`
		);
		return res.data;
	},

	async previewInvitation(token: string): Promise<InvitationPreview> {
		const res = await apiClient.get<InvitationPreview>(
			`/auth/invitations/${encodeURIComponent(token)}`
		);
		return res.data;
	},

	async acceptInvitation(
		token: string,
		payload: { name: string; password: string }
	): Promise<AuthResponse> {
		const res = await apiClient.post<AuthResponse>(
			`/auth/invitations/${encodeURIComponent(token)}/accept`,
			payload
		);
		return res.data;
	}
};

export default authApi;
