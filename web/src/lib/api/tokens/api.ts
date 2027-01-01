import apiClient from '../client';
import type {
	APIToken,
	CreateAPITokenPayload,
	CreateAPITokenResponse,
	ToolCountsResponse,
	UpdateAPITokenPayload
} from './types';

export const tokensApi = {
	async list(): Promise<APIToken[]> {
		const res = await apiClient.get<{ tokens: APIToken[] }>('/auth/tokens');
		return res.data.tokens ?? [];
	},

	async toolCounts(): Promise<ToolCountsResponse> {
		const res = await apiClient.get<ToolCountsResponse>('/auth/tool-counts');
		return res.data;
	},

	async create(payload: CreateAPITokenPayload): Promise<CreateAPITokenResponse> {
		const res = await apiClient.post<CreateAPITokenResponse>('/auth/tokens', payload);
		return res.data;
	},

	async update(id: string, payload: UpdateAPITokenPayload): Promise<APIToken> {
		const res = await apiClient.patch<{ apiToken: APIToken }>(
			`/auth/tokens/${encodeURIComponent(id)}`,
			payload
		);
		return res.data.apiToken;
	},

	async revoke(id: string, hard = false): Promise<void> {
		const query = hard ? '?hard=true' : '';
		await apiClient.delete(`/auth/tokens/${encodeURIComponent(id)}${query}`);
	}
};

export default tokensApi;
