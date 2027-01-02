export type ErrorBadgeVariant = 'warning' | 'error' | 'neutral';
export type ErrorPrimaryAction = 'login' | 'overview' | 'reload';

export interface ErrorPageMeta {
	code: number;
	badge: string;
	badgeVariant: ErrorBadgeVariant;
	title: string;
	description: string;
	detail: string | null;
	primaryAction: ErrorPrimaryAction;
}

const GENERIC_MESSAGES = new Set([
	'internal error',
	'internal server error',
	'not found',
	'error',
	'bad request',
	'forbidden',
	'unauthorized',
	'bad gateway',
	'service unavailable',
	'gateway timeout',
	'http version not supported',
	'an unexpected error occurred.',
	'an unexpected error occurred'
]);

const CATALOG: Record<number, Omit<ErrorPageMeta, 'code' | 'detail'>> = {
	400: {
		badge: 'Bad Request',
		badgeVariant: 'warning',
		title: 'Invalid request',
		description:
			'The link or request parameters could not be processed. Check the URL and try again.',
		primaryAction: 'overview'
	},
	401: {
		badge: 'Session Expired',
		badgeVariant: 'warning',
		title: 'Authentication required',
		description: 'Your session has expired or you are signed out. Sign in again to continue.',
		primaryAction: 'login'
	},
	403: {
		badge: 'Access Denied',
		badgeVariant: 'warning',
		title: 'You do not have access',
		description:
			'Your current account role does not allow viewing this page. Contact an administrator if you need access.',
		primaryAction: 'overview'
	},
	404: {
		badge: 'Not Found',
		badgeVariant: 'neutral',
		title: 'Page not found',
		description:
			'This page or resource may have been moved, deleted, or the URL might be misspelled.',
		primaryAction: 'overview'
	},
	408: {
		badge: 'Timeout',
		badgeVariant: 'warning',
		title: 'Request timed out',
		description:
			'The server took too long to respond. Check your network connection and try reloading.',
		primaryAction: 'reload'
	},
	429: {
		badge: 'Rate Limited',
		badgeVariant: 'warning',
		title: 'Too many requests',
		description: 'Please wait a moment before trying again.',
		primaryAction: 'reload'
	},
	500: {
		badge: 'Server Error',
		badgeVariant: 'error',
		title: 'Something went wrong',
		description:
			'An unexpected error occurred while loading this page. Reloading usually resolves stale sessions or updates.',
		primaryAction: 'reload'
	},
	502: {
		badge: 'Bad Gateway',
		badgeVariant: 'error',
		title: 'Control plane unreachable',
		description:
			'The reverse proxy could not reach the GOPOD backend. Wait a few seconds and reload.',
		primaryAction: 'reload'
	},
	503: {
		badge: 'Unavailable',
		badgeVariant: 'error',
		title: 'Service temporarily unavailable',
		description: 'GOPOD may be restarting or applying an update. Try reloading shortly.',
		primaryAction: 'reload'
	},
	504: {
		badge: 'Gateway Timeout',
		badgeVariant: 'error',
		title: 'Upstream response timed out',
		description:
			'The backend took too long to respond behind the reverse proxy. Please try reloading.',
		primaryAction: 'reload'
	},
	505: {
		badge: 'Protocol Error',
		badgeVariant: 'error',
		title: 'HTTP version not supported',
		description:
			'The server does not support the HTTP protocol version used by this request. Check your proxy configuration.',
		primaryAction: 'reload'
	}
};

function sanitizeDetail(rawMessage?: string | null): string | null {
	if (!rawMessage) return null;
	const trimmed = rawMessage.trim();
	if (!trimmed) return null;
	if (GENERIC_MESSAGES.has(trimmed.toLowerCase())) return null;
	return trimmed.length > 280 ? `${trimmed.slice(0, 280)}…` : trimmed;
}

export function resolveErrorPageMeta(status: number, rawMessage?: string | null): ErrorPageMeta {
	const code = Number.isInteger(status) && status >= 400 && status <= 599 ? status : 500;
	const entry = CATALOG[code];
	if (entry) {
		return {
			code,
			...entry,
			detail: sanitizeDetail(rawMessage)
		};
	}
	if (code >= 500) {
		return {
			code,
			badge: 'Server Error',
			badgeVariant: 'error',
			title: 'Unexpected server error',
			description: 'GOPOD encountered an unexpected server issue. Try reloading the page.',
			detail: sanitizeDetail(rawMessage),
			primaryAction: 'reload'
		};
	}
	return {
		code,
		badge: 'Request Error',
		badgeVariant: 'warning',
		title: 'Unable to open this page',
		description: 'The request could not be completed. Return to Overview or try again.',
		detail: sanitizeDetail(rawMessage),
		primaryAction: 'overview'
	};
}
