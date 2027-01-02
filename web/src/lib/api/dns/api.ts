import apiClient from '../client';
import type { DNSProvider, DNSProviderInput, DNSProviderSummary, DNSZone } from './types';

export const dnsApi = {
	async list(): Promise<DNSProvider[]> {
		const res = await apiClient.get<DNSProvider[]>('/credentials/dns-providers');
		return res.data;
	},

	async listSummaries(): Promise<DNSProviderSummary[]> {
		const res = await apiClient.get<DNSProviderSummary[]>('/domains/dns-providers');
		return res.data;
	},

	async create(data: DNSProviderInput): Promise<DNSProvider> {
		const res = await apiClient.post<DNSProvider>('/credentials/dns-providers', data);
		return res.data;
	},

	async update(id: string, data: DNSProviderInput): Promise<DNSProvider> {
		const res = await apiClient.put<DNSProvider>(
			`/credentials/dns-providers/${encodeURIComponent(id)}`,
			data
		);
		return res.data;
	},

	async delete(id: string): Promise<{ message: string }> {
		const res = await apiClient.delete<{ message: string }>(
			`/credentials/dns-providers/${encodeURIComponent(id)}`
		);
		return res.data;
	},

	async test(id: string): Promise<{ ok: boolean; error?: string }> {
		const res = await apiClient.post<{ ok: boolean; error?: string }>(
			`/credentials/dns-providers/${encodeURIComponent(id)}/test`
		);
		return res.data;
	},

	async zones(id: string): Promise<DNSZone[]> {
		const res = await apiClient.get<DNSZone[]>(
			`/credentials/dns-providers/${encodeURIComponent(id)}/zones`
		);
		return res.data;
	}
};

export default dnsApi;
