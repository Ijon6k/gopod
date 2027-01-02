export interface EngineEvent {
	id: string;
	ts: string;
	level: 'info' | 'warn' | 'error' | 'debug' | string;
	scope: string;
	subsystem?: string;
	requestId?: string;
	serviceId?: string;
	projectId?: string;
	actor?: string;
	action?: string;
	message: string;
	data?: Record<string, unknown> | string;
}

export interface EngineEventsParams {
	level?: string;
	subsystem?: string;
	serviceId?: string;
	projectId?: string;
	requestId?: string;
	q?: string;
	since?: string;
	limit?: number;
}

export interface EngineEventsResponse {
	items: EngineEvent[];
	total: number;
}
