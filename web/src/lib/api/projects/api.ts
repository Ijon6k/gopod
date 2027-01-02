import apiClient from '../client';
import type { Project, ProjectEnv } from './types';

export const projectsApi = {
	async list(): Promise<Project[]> {
		const res = await apiClient.get<Project[]>('/projects');
		return res.data;
	},

	async get(id: string): Promise<Project> {
		const res = await apiClient.get<Project>(`/projects/${id}`);
		return res.data;
	},

	async create(project: Partial<Project>): Promise<Project> {
		const res = await apiClient.post<Project>('/projects', project);
		return res.data;
	},

	async delete(id: string): Promise<{ message: string }> {
		const res = await apiClient.delete<{ message: string }>(`/projects/${id}`);
		return res.data;
	},

	async getEnv(id: string): Promise<ProjectEnv> {
		const res = await apiClient.get<ProjectEnv>(`/projects/${encodeURIComponent(id)}/env`);
		return res.data;
	},

	async updateEnv(id: string, payload: ProjectEnv): Promise<ProjectEnv> {
		const res = await apiClient.put<ProjectEnv>(`/projects/${encodeURIComponent(id)}/env`, payload);
		return res.data;
	}
};

export default projectsApi;
