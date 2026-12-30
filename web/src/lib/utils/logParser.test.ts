import { describe, expect, it } from 'bun:test';
import { collapseProgressLines, extractDiagnostics, parseLogLine } from './logParser';

describe('parseLogLine', () => {
	it('parses structured level tags with timestamp', () => {
		const res = parseLogLine('[03:24:45] [ERROR] restricted volume mount');
		expect(res.timestamp).toBe('03:24:45');
		expect(res.level).toBe('error');
		expect(res.message).toBe('restricted volume mount');
	});

	it('strips legacy emojis from older logs and classifies severity', () => {
		const err = parseLogLine(
			'[03:45:10] ❌ Compose rollout failed: Error: statfs /foo: no such file or directory'
		);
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

describe('collapseProgressLines', () => {
	it('updates repeated layer pull progress lines in-place while keeping order', () => {
		const raw = [
			'[04:59:49] [STEP] Pulling images...',
			...Array.from(
				{ length: 25 },
				(_, i) => `[04:59:50] cc89de294495 Downloading [===>] ${i + 1}MB/25MB`
			),
			...Array.from(
				{ length: 25 },
				(_, i) => `[04:59:50] cf2e4a2e1c3a Downloading [===>] ${i + 1}MB/25MB`
			),
			'[04:59:52] cc89de294495 Pull complete',
			'[04:59:52] cf2e4a2e1c3a Download complete',
			'[04:59:53] [OK] Stack deployed.'
		];
		const collapsed = collapseProgressLines(raw.map(parseLogLine));
		expect(collapsed).toHaveLength(4);
		expect(collapsed[0].message).toBe('Pulling images...');
		expect(collapsed[1].message).toBe('cc89de294495 Pull complete');
		expect(collapsed[2].message).toBe('cf2e4a2e1c3a Download complete');
		expect(collapsed[3].message).toBe('Stack deployed.');
	});
});
