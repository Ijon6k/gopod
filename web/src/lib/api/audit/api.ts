import apiClient from '../client';
import type { AuditCursorParams, AuditCursorResponse, AuditLog } from './types';

export const auditApi = {
	async listCursor(params?: AuditCursorParams): Promise<AuditCursorResponse> {
		const query: Record<string, string> = {};
		if (params) {
			for (const [key, value] of Object.entries(params)) {
				if (value !== undefined && value !== '') query[key] = String(value);
			}
		}
		const res = await apiClient.get<AuditCursorResponse>('/audit-log', { params: query });
		return {
			items: res.data?.items ?? [],
			nextCursor: res.data?.nextCursor ?? '',
			hasMore: Boolean(res.data?.hasMore)
		};
	},
	async get(id: string): Promise<AuditLog> {
		const res = await apiClient.get<AuditLog>(`/audit-log/${encodeURIComponent(id)}`);
		return res.data;
	},
	// Legacy helper retained for callers that still want a flat list.
	async list(category?: string, limit = 100): Promise<AuditLog[]> {
		const res = await this.listCursor({ category, limit });
		return res.items;
	}
};

export default auditApi;
