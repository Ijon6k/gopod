import { describe, expect, test } from 'bun:test';
import { resolveErrorPageMeta } from './error-page';

describe('resolveErrorPageMeta', () => {
	test('maps common 4xx and 5xx codes to human-readable copy and actions', () => {
		expect(resolveErrorPageMeta(401).primaryAction).toBe('login');
		expect(resolveErrorPageMeta(403).badge).toBe('Access Denied');
		expect(resolveErrorPageMeta(404).title).toBe('Page not found');
		expect(resolveErrorPageMeta(404).primaryAction).toBe('overview');
		expect(resolveErrorPageMeta(500).badge).toBe('Server Error');
		expect(resolveErrorPageMeta(502).title).toBe('Control plane unreachable');
		expect(resolveErrorPageMeta(503).badge).toBe('Unavailable');
		expect(resolveErrorPageMeta(504).badge).toBe('Gateway Timeout');
		expect(resolveErrorPageMeta(505).title).toBe('HTTP version not supported');
	});

	test('suppresses generic raw framework messages and preserves actionable detail', () => {
		expect(resolveErrorPageMeta(500, 'Internal Error').detail).toBeNull();
		expect(resolveErrorPageMeta(404, 'Not Found').detail).toBeNull();
		expect(resolveErrorPageMeta(500, '   ').detail).toBeNull();
		expect(resolveErrorPageMeta(500, 'Database migration failed').detail).toBe(
			'Database migration failed'
		);
	});

	test('handles unknown statuses safely', () => {
		expect(resolveErrorPageMeta(0).code).toBe(500);
		expect(resolveErrorPageMeta(418).badge).toBe('Request Error');
		expect(resolveErrorPageMeta(520).badge).toBe('Server Error');
	});
});
