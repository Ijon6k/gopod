import { describe, expect, it } from 'bun:test';
import { formatCpu, getCpuColor } from './format';

describe('formatCpu and getCpuColor', () => {
	it('handles NaN, Infinity, and negative CPU values safely', () => {
		expect(formatCpu(Number.NaN)).toBe('0.0%');
		expect(formatCpu(Number.POSITIVE_INFINITY)).toBe('0.0%');
		expect(formatCpu(-15.2)).toBe('0.0%');
		expect(formatCpu(0)).toBe('0.0%');
		expect(formatCpu(116.84)).toBe('116.8%');
	});

	it('applies calibrated CPU color thresholds (50% amber, 80% red)', () => {
		expect(getCpuColor(0)).toBe('bg-[var(--accent)]');
		expect(getCpuColor(12.5)).toBe('bg-[var(--accent)]');
		expect(getCpuColor(49.9)).toBe('bg-[var(--accent)]');
		expect(getCpuColor(50)).toBe('bg-[var(--status-amber)]');
		expect(getCpuColor(79.9)).toBe('bg-[var(--status-amber)]');
		expect(getCpuColor(80)).toBe('bg-[var(--status-red)]');
		expect(getCpuColor(240)).toBe('bg-[var(--status-red)]');
	});
});
