import { describe, expect, it } from 'bun:test';
import {
	hasSensitiveQuadletInlineEnv,
	isSensitiveQuadletEnvKey,
	maskQuadletRawSecrets,
	QUADLET_SECRET_MASK
} from './quadlet-secrets';
import { inferQuadletSourceType } from '../components/features/services/detail/quadlet-promotion';
import type { Service } from '$lib/types';

describe('quadlet secret masking and promotion sourceType preservation', () => {
	it('identifies sensitive environment keys', () => {
		expect(isSensitiveQuadletEnvKey('DB_PASSWORD')).toBe(true);
		expect(isSensitiveQuadletEnvKey('RUSTFS_SECRET_KEY')).toBe(true);
		expect(isSensitiveQuadletEnvKey('GITHUB_TOKEN')).toBe(true);
		expect(isSensitiveQuadletEnvKey('APP_ENV')).toBe(false);
		expect(isSensitiveQuadletEnvKey('PORT')).toBe(false);
	});

	it('masks only sensitive Environment= directives in raw Quadlet INI', () => {
		const raw = `[Unit]
Description=RustFS
[Container]
Image=rustfs/rustfs:latest
Environment="APP_ENV=production"
Environment="RUSTFS_SECRET_KEY=my-real-secret"
Environment=API_TOKEN=tok_12345
`;
		expect(hasSensitiveQuadletInlineEnv(raw)).toBe(true);
		const masked = maskQuadletRawSecrets(raw);
		expect(masked).toContain('Environment="APP_ENV=production"');
		expect(masked).toContain(`Environment="RUSTFS_SECRET_KEY=${QUADLET_SECRET_MASK}"`);
		expect(masked).toContain(`Environment=API_TOKEN=${QUADLET_SECRET_MASK}`);
		expect(masked).not.toContain('my-real-secret');
		expect(masked).not.toContain('tok_12345');
	});

	it('matches backend EnvSecretMask sentinel length (6 bullets)', () => {
		expect(QUADLET_SECRET_MASK).toBe('••••••');
	});

	it('preserves sourceType="git" when promoting Git-backed Compose services', () => {
		const svc = {
			id: 'svc-1',
			name: 'rustfs',
			type: 'compose',
			sourceType: 'git',
			composeYaml: 'services:\n  app:\n    image: nginx:alpine\n'
		} as unknown as Service;
		expect(inferQuadletSourceType(svc, 'compose')).toBe('git');
	});
});
