// ──────────────────────────────────────────────
// GOPOD Topology — Container Port Parser
// ──────────────────────────────────────────────

export interface ParsedPortMapping {
	hostIp: string;
	hostPort: number;
	containerPort: number;
	protocol: 'tcp' | 'udp';
}

export function validPort(port: number): boolean {
	return Number.isInteger(port) && port >= 1 && port <= 65535;
}

/**
 * Parses Podman/Docker port binding strings or arrays (e.g. "18401:80/tcp, 18403:6379/tcp"
 * or "127.0.0.1:8080->80/tcp") into structured, deduplicated mappings.
 */
export function parseContainerPorts(ports?: string | string[] | null): ParsedPortMapping[] {
	if (!ports) return [];

	const tokens = (Array.isArray(ports) ? ports : [ports])
		.flatMap((entry) => String(entry).split(/[\s,]+/))
		.map((token) => token.trim())
		.filter(Boolean);

	const result: ParsedPortMapping[] = [];
	const seen = new Set<string>();

	for (const token of tokens) {
		const match = token.match(/(?:([0-9a-fA-F.:[\]]+):)?([0-9]+)(?:->|:)([0-9]+)(?:\/(tcp|udp))?/i);
		if (!match) continue;

		const rawIp = (match[1] || '0.0.0.0').replace(/^\[|\]$/g, '');
		const hostIp = rawIp || '0.0.0.0';
		const hostPort = parseInt(match[2], 10);
		const containerPort = parseInt(match[3], 10);
		const protocol = match[4]?.toLowerCase() === 'udp' ? 'udp' : 'tcp';

		if (!validPort(hostPort) || !validPort(containerPort)) continue;

		const key = `${hostIp}:${hostPort}/${protocol}`;
		if (seen.has(key)) continue;
		seen.add(key);

		result.push({ hostIp, hostPort, containerPort, protocol });
	}

	return result;
}
