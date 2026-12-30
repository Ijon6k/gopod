import { formatBytes } from '../../../utils/format';

export function clampStorageSize(rawSize: number | undefined): number {
	if (typeof rawSize !== 'number' || !Number.isFinite(rawSize) || rawSize <= 0) {
		return 0;
	}
	return rawSize;
}

export function clampReclaimable(rawReclaimable: number | undefined, rawSize: number): number {
	const safeSize = clampStorageSize(rawSize);
	if (
		typeof rawReclaimable !== 'number' ||
		!Number.isFinite(rawReclaimable) ||
		rawReclaimable <= 0
	) {
		return 0;
	}
	return Math.min(safeSize, rawReclaimable);
}

export function formatReclaimableDisplay(rawReclaimable: number, rawSize: number): string {
	const safeReclaim = clampReclaimable(rawReclaimable, rawSize);
	if (safeReclaim <= 0) return '0 B';
	const safeSize = clampStorageSize(rawSize);
	if (safeSize <= 0) return formatBytes(safeReclaim);
	const pct = Math.min(100, Math.max(0, Math.round((safeReclaim / safeSize) * 100)));
	return `${formatBytes(safeReclaim)} (${pct}%)`;
}

export function roundStorageGB(bytes: number): number {
	const safe = clampStorageSize(bytes);
	return Number((safe / (1024 * 1024 * 1024)).toFixed(2));
}
