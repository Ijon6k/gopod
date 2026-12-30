import type { Domain } from '$lib/types';

/**
 * Normalizes a user-entered hostname by trimming whitespace, lowercasing,
 * and stripping any URL scheme, path, or trailing port.
 */
export function cleanHostname(raw: string): string {
	const trimmed = raw
		.trim()
		.toLowerCase()
		.replace(/^https?:\/\//, '')
		.replace(/\/.*$/, '');
	// Preserve bare IPv6 loopback literals such as "::1".
	if (trimmed === '::1' || trimmed === '[::1]') return '::1';
	return trimmed.replace(/:\d+$/, '');
}

/**
 * Returns true if the hostname refers to a local loopback or mDNS `.local` address.
 */
export function isLoopbackHost(raw: string): boolean {
	const host = cleanHostname(raw);
	return (
		host === 'localhost' ||
		host.endsWith('.localhost') ||
		host.endsWith('.local') ||
		host === '127.0.0.1' ||
		host === '::1'
	);
}

/**
 * Builds the clickable URL for a configured domain route, honoring custom
 * Caddy HTTP/HTTPS ports for local loopback domains.
 */
export function getDomainUrl(
	domain: Pick<Domain, 'hostname' | 'tls' | 'pathPrefix'>,
	caddyHttpPort = 80,
	caddyHttpsPort = 443,
	includePath = false
): string {
	const host = cleanHostname(domain.hostname);
	const path =
		includePath && domain.pathPrefix && domain.pathPrefix !== '/' ? domain.pathPrefix : '';
	const proto = domain.tls ? 'https' : 'http';
	if (isLoopbackHost(host)) {
		const port = domain.tls
			? caddyHttpsPort !== 443
				? `:${caddyHttpsPort}`
				: ''
			: caddyHttpPort !== 80
				? `:${caddyHttpPort}`
				: '';
		return `${proto}://${host}${port}${path}`;
	}
	return `${proto}://${host}${path}`;
}
