export interface AuditLog {
	id: string;
	action: string;
	actor: string;
	target: string;
	category: string;
	ip: string;
	status: string;
	outcome: string;
	actorUserId?: string;
	actorEmail?: string;
	actorName?: string;
	actorRole?: string;
	actorType?: string;
	authMethod?: string;
	source: string;
	tokenId?: string;
	tokenName?: string;
	tokenPrefix?: string;
	tokenPreset?: string;
	clientName?: string;
	clientVersion?: string;
	clientLabel?: string;
	userAgent?: string;
	requestId?: string;
	projectId?: string;
	serviceId?: string;
	targetType?: string;
	targetId?: string;
	targetLabel?: string;
	summary?: string;
	detail?: string;
	error?: string;
	legacy?: boolean;
	createdAt: string;
	timeAgo?: string;
}

export interface AuditCursorParams {
	q?: string;
	category?: string;
	action?: string;
	actor?: string;
	source?: string;
	status?: string;
	projectId?: string;
	serviceId?: string;
	from?: string;
	to?: string;
	limit?: number;
	cursor?: string;
}

export interface AuditCursorResponse {
	items: AuditLog[];
	nextCursor: string;
	hasMore: boolean;
}
