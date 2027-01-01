import apiClient from '../client';

export interface TemplateEnvVar {
	key: string;
	label: string;
	description: string;
	default: string;
	placeholder: string;
	required: boolean;
	secret: boolean;
}

export interface TemplateItem {
	id: string;
	name: string;
	description: string;
	category: string;
	icon: string;
	tags: string[];
	version: string;
	source: 'builtin' | 'custom' | string;
	origin: string;
	iconUrl: string;
	compose: string;
	env: TemplateEnvVar[];
	notes: string;
	createdAt?: string;
	updatedAt?: string;
}

export interface TemplatePreview {
	compose: string;
	diff: string;
	warnings: string[];
	changes: string[];
	missing: string[];
	socket: string;
}

export const templatesApi = {
	async list(params?: {
		category?: string;
		source?: string;
		q?: string;
	}): Promise<{ templates: TemplateItem[]; categories: string[] }> {
		const res = await apiClient.get<{ templates: TemplateItem[]; categories: string[] }>(
			'/templates',
			{ params: params ?? {} }
		);
		return {
			templates: res.data?.templates ?? [],
			categories: res.data?.categories ?? ['All']
		};
	},
	async save(t: Partial<TemplateItem>): Promise<TemplateItem> {
		const res = await apiClient.post<TemplateItem>('/templates', t);
		return res.data;
	},
	async update(id: string, t: Partial<TemplateItem>): Promise<TemplateItem> {
		const res = await apiClient.put<TemplateItem>(`/templates/${encodeURIComponent(id)}`, t);
		return res.data;
	},
	async remove(id: string): Promise<void> {
		await apiClient.delete(`/templates/${encodeURIComponent(id)}`);
	},
	async preview(input: {
		templateId?: string;
		compose?: string;
		env?: Record<string, string>;
	}): Promise<TemplatePreview> {
		const res = await apiClient.post<TemplatePreview>('/templates/preview', input);
		return res.data;
	},
	async importUrl(input: {
		url: string;
		origin?: string;
	}): Promise<{ templates: TemplateItem[]; count: number }> {
		const res = await apiClient.post<{ templates: TemplateItem[]; count: number }>(
			'/templates/import-url',
			input
		);
		return {
			templates: res.data?.templates ?? [],
			count: res.data?.count ?? 0
		};
	}
};

export default templatesApi;
