import { apiClient } from '$lib/api/client';

export interface ServiceSchedule {
	id: string;
	serviceId: string;
	projectId: string;
	containerName: string;
	name: string;
	cron: string;
	argv: string[];
	timeoutSec: number;
	enabled: boolean;
	lastRunAt?: string;
	lastExitCode?: number;
	lastStatus: string;
	lastOutput: string;
	createdAt: string;
	updatedAt: string;
}

export interface CreateScheduleRequest {
	name: string;
	cron: string;
	argv: string[];
	containerName?: string;
	timeoutSec?: number;
	enabled?: boolean;
}

export interface UpdateScheduleRequest {
	name?: string;
	cron?: string;
	argv?: string[];
	containerName?: string;
	timeoutSec?: number;
	enabled?: boolean;
}

export interface ScheduleRunResult {
	scheduleId: string;
	container: string;
	status: string;
	exitCode: number;
	output: string;
	durationMs: number;
	timedOut: boolean;
	truncated: boolean;
	ranAt: string;
}

export const schedulesApi = {
	list: async (serviceId: string): Promise<{ schedules: ServiceSchedule[] }> => {
		const res = await apiClient.get<{ schedules: ServiceSchedule[] }>(
			`/services/${encodeURIComponent(serviceId)}/schedules`
		);
		return res.data;
	},
	create: async (serviceId: string, body: CreateScheduleRequest): Promise<ServiceSchedule> => {
		const res = await apiClient.post<ServiceSchedule>(
			`/services/${encodeURIComponent(serviceId)}/schedules`,
			body
		);
		return res.data;
	},
	update: async (
		serviceId: string,
		scheduleId: string,
		body: UpdateScheduleRequest
	): Promise<ServiceSchedule> => {
		const res = await apiClient.put<ServiceSchedule>(
			`/services/${encodeURIComponent(serviceId)}/schedules/${encodeURIComponent(scheduleId)}`,
			body
		);
		return res.data;
	},
	delete: async (
		serviceId: string,
		scheduleId: string
	): Promise<{ deleted: boolean; id: string }> => {
		const res = await apiClient.delete<{ deleted: boolean; id: string }>(
			`/services/${encodeURIComponent(serviceId)}/schedules/${encodeURIComponent(scheduleId)}`
		);
		return res.data;
	},
	run: async (serviceId: string, scheduleId: string): Promise<ScheduleRunResult> => {
		const res = await apiClient.post<ScheduleRunResult>(
			`/services/${encodeURIComponent(serviceId)}/schedules/${encodeURIComponent(scheduleId)}/run`
		);
		return res.data;
	}
};
