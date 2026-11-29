import apiClient from '../client';
import type { GitHubApp, GitHubAppManifestSetup, GitHubBranch, GitHubRepository } from './types';

export const githubAppsApi = {
	async list(): Promise<GitHubApp[]> {
		const res = await apiClient.get<GitHubApp[]>('/github-apps');
		return res.data;
	},

	async createManifest(payload: {
		origin: string;
		name?: string;
		organization?: string;
	}): Promise<GitHubAppManifestSetup> {
		const res = await apiClient.post<GitHubAppManifestSetup>('/github-apps/manifest', payload);
		return res.data;
	},

	async sync(id: string, installationId?: number): Promise<GitHubApp> {
		const res = await apiClient.post<GitHubApp>(`/github-apps/${id}/sync`, {
			installationId: installationId ?? 0
		});
		return res.data;
	},

	async delete(id: string): Promise<{ status: string }> {
		const res = await apiClient.delete<{ status: string }>(`/github-apps/${id}`);
		return res.data;
	},

	async listRepositories(id: string): Promise<GitHubRepository[]> {
		const res = await apiClient.get<GitHubRepository[]>(`/github-apps/${id}/repositories`);
		return res.data;
	},

	async listBranches(id: string, owner: string, repo: string): Promise<GitHubBranch[]> {
		const params = new URLSearchParams({ owner, repo });
		const res = await apiClient.get<GitHubBranch[]>(
			`/github-apps/${id}/branches?${params.toString()}`
		);
		return res.data;
	}
};

export default githubAppsApi;
