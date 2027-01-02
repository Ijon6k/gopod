import apiClient from '../client';
import type { DNSCheckResult, Domain, DomainUptime, DomainUptimeIncident } from './types';

export const domainsApi = {
	async list(): Promise<Domain[]> {
		const res = await apiClient.get<Domain[]>('/domains');
		return res.data;
	},

	async create(domain: Partial<Domain>): Promise<Domain> {
		const res = await apiClient.post<Domain>('/domains', domain);
		return res.data;
	},

	async update(id: string, domain: Partial<Domain>): Promise<Domain> {
		const res = await apiClient.put<Domain>(`/domains/${id}`, domain);
		return res.data;
	},

	async delete(id: string, deleteDnsRecord = false): Promise<{ message: string }> {
		const res = await apiClient.delete<{ message: string }>(
			`/domains/${id}${deleteDnsRecord ? '?deleteDnsRecord=true' : ''}`
		);
		return res.data;
	},

	async verifyDns(hostname: string): Promise<DNSCheckResult> {
		const res = await apiClient.post<DNSCheckResult>('/domains/verify-dns', { hostname });
		return res.data;
	},

	async revalidate(id: string): Promise<Domain> {
		const res = await apiClient.post<Domain>(`/domains/${id}/revalidate`);
		return res.data;
	},

	async setMaintenance(id: string, enabled: boolean, html?: string): Promise<Domain> {
		const res = await apiClient.post<Domain>(
			`/domains/${encodeURIComponent(id)}/maintenance`,
			html === undefined ? { enabled } : { enabled, html }
		);
		return res.data;
	},

	async getUptime(projectId?: string): Promise<DomainUptime[]> {
		const res = await apiClient.get<DomainUptime[]>('/domains/uptime', {
			params: projectId ? { projectId } : undefined
		});
		return res.data;
	},

	async getUptimeIncidents(id: string, limit = 25): Promise<DomainUptimeIncident[]> {
		const res = await apiClient.get<DomainUptimeIncident[]>(
			`/domains/${encodeURIComponent(id)}/uptime/incidents`,
			{ params: { limit } }
		);
		return res.data;
	},

	async getCaddyfile(): Promise<{
		caddyfile: string;
		customCaddyfile?: string;
		status: string;
		adminUrl: string;
		httpPort?: number;
		httpsPort?: number;
	}> {
		const res = await apiClient.get<{
			caddyfile: string;
			customCaddyfile?: string;
			status: string;
			adminUrl: string;
			httpPort?: number;
			httpsPort?: number;
		}>('/ingress/caddyfile');
		return res.data;
	},

	async saveCustomCaddyfile(customCaddyfile: string): Promise<{
		message: string;
		caddyfile: string;
		customCaddyfile: string;
	}> {
		const res = await apiClient.put<{
			message: string;
			caddyfile: string;
			customCaddyfile: string;
		}>('/ingress/caddyfile', { customCaddyfile });
		return res.data;
	},

	async reload(): Promise<{ message: string }> {
		const res = await apiClient.post<{ message: string }>('/ingress/reload');
		return res.data;
	}
};

export default domainsApi;
