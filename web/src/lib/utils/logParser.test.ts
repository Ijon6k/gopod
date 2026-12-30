import { describe, expect, it } from 'bun:test';
import { extractDiagnostics, parseLogLine } from './logParser';

describe('parseLogLine', () => {
	it('parses structured level tags with timestamp', () => {
		const res = parseLogLine('[03:24:45] [ERROR] restricted volume mount');
		expect(res.timestamp).toBe('03:24:45');
		expect(res.level).toBe('error');
		expect(res.message).toBe('restricted volume mount');
	});

	it('strips legacy emojis from older logs and classifies severity', () => {
		const err = parseLogLine('[03:45:10] ❌ Compose rollout failed: Error: statfs /foo: no such file or directory');
		expect(err.level).toBe('error');
		expect(err.message.includes('❌')).toBe(false);

		const warn = parseLogLine('[03:44:37] ⚠️ Relative file mount ./init.sql does not exist');
		expect(warn.level).toBe('warn');
		expect(warn.message.includes('⚠️')).toBe(false);

		const ok = parseLogLine('[03:45:20] ✅ Compose stack deployed successfully');
		expect(ok.level).toBe('ok');
	});
});

describe('extractDiagnostics', () => {
	it('returns empty array when deployment succeeded', () => {
		const lines = [
			'[03:45:10] [ERROR] statfs /home/pixy/data/compose/app/code/init.sql: no such file or directory'
		];
		expect(extractDiagnostics(lines, false)).toHaveLength(0);
	});

	it('prefers backend [HINT] lines when present', () => {
		const lines = [
			'[03:45:10] [ERROR] statfs /home/pixy/data/compose/app/code/init.sql: no such file or directory',
			'[03:45:10] [HINT] Missing bind-mount file: Commit ./init.sql to Git.'
		];
		const diags = extractDiagnostics(lines, true);
		expect(diags).toHaveLength(1);
		expect(diags[0].title).toBe('Missing bind-mount file');
		expect(diags[0].summary).toBe('Commit ./init.sql to Git.');
	});

	it('falls back to deterministic matching for older failed logs', () => {
		const lines = [
			'[03:44:37] Trying to pull ghcr.io/ijon6k/codeva-admin:sha-80afb36...',
			'[03:44:38] Error: unable to retrieve auth token: invalid username/password: unauthorized'
		];
		const diags = extractDiagnostics(lines, true);
		expect(diags).toHaveLength(1);
		expect(diags[0].code).toBe('REGISTRY_UNAUTHORIZED');
		expect(diags[0].summary).toContain('ghcr.io');
	});
});
