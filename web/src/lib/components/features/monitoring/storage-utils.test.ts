import { describe, expect, it } from 'bun:test';
import {
	clampReclaimable,
	clampStorageSize,
	formatReclaimableDisplay,
	roundStorageGB
} from './storage-utils';

describe('storage-utils sanitization', () => {
	it('clamps negative and non-finite raw sizes to 0', () => {
		expect(clampStorageSize(-179400000)).toBe(0);
		expect(clampStorageSize(Number.NaN)).toBe(0);
		expect(clampStorageSize(Number.POSITIVE_INFINITY)).toBe(0);
		expect(clampStorageSize(1024)).toBe(1024);
	});

	it('clamps reclaimable bytes to [0, rawSize]', () => {
		expect(clampReclaimable(-179400000, 1600000000)).toBe(0);
		expect(clampReclaimable(2000000000, 1600000000)).toBe(1600000000);
		expect(clampReclaimable(500000000, 1600000000)).toBe(500000000);
		expect(clampReclaimable(500, 0)).toBe(0);
		expect(clampReclaimable(500, -100)).toBe(0);
	});

	it('formats reclaimable display cleanly without negative or scientific notation', () => {
		expect(formatReclaimableDisplay(-179400000, 1600000000)).toBe('0 B');
		expect(formatReclaimableDisplay(0, 1600000000)).toBe('0 B');
		const disp = formatReclaimableDisplay(800 * 1024 * 1024, 1600 * 1024 * 1024);
		expect(disp).toBe('800 MB (50%)');
		expect(disp).not.toContain('e+');
	});

	it('rounds GB values to at most 2 decimals', () => {
		expect(roundStorageGB(-500)).toBe(0);
		expect(roundStorageGB(1.56789 * 1024 * 1024 * 1024)).toBe(1.57);
	});
});
