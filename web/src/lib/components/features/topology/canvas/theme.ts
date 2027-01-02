import type { TopologyEdge } from '../types';

export interface CanvasTheme {
	bgCanvas: string;
	bgPanel: string;
	bgHeader: string;
	border: string;
	borderSubtle: string;
	textPrimary: string;
	textSecondary: string;
	textTertiary: string;
	accent: string;
	green: string;
	amber: string;
	red: string;
	blue: string;
}

export function readCanvasTheme(el: Element | null): CanvasTheme {
	const cs = getComputedStyle(el ?? document.documentElement);
	const get = (name: string, fb: string) => cs.getPropertyValue(name).trim() || fb;
	return {
		bgCanvas: get('--bg-canvas', '#0b0c0f'),
		bgPanel: get('--bg-panel', '#14161b'),
		bgHeader: get('--bg-table-header', '#181b21'),
		border: get('--border', '#2a2f3a'),
		borderSubtle: get('--border-subtle', '#1f232c'),
		textPrimary: get('--text-primary', '#f4f4f5'),
		textSecondary: get('--text-secondary', '#a1a1aa'),
		textTertiary: get('--text-tertiary', '#71717a'),
		accent: get('--accent', '#6366f1'),
		green: get('--status-green', '#22c55e'),
		amber: get('--status-amber', '#f59e0b'),
		red: get('--status-red', '#ef4444'),
		blue: get('--status-blue', '#3b82f6')
	};
}

export function statusColor(status: string | undefined, theme: CanvasTheme): string {
	const s = (status || '').toLowerCase();
	if (s === 'running' || s === 'healthy' || s === 'active') return theme.green;
	if (s === 'degraded' || s === 'unhealthy' || s === 'starting' || s === 'warning') {
		return theme.amber;
	}
	if (s === 'failed' || s === 'error' || s === 'exited' || s === 'stopped') return theme.red;
	return theme.textTertiary;
}

export function edgeColor(
	kind: TopologyEdge['kind'],
	stopped: boolean,
	theme: CanvasTheme
): string {
	if (stopped) return theme.textTertiary;
	if (kind === 'direct-port' || kind === 'storage') return theme.amber;
	if (kind === 'localhost-port' || kind === 'localhost') return theme.blue;
	return theme.accent;
}
