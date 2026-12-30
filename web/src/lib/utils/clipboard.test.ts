import { describe, expect, it } from 'bun:test';
import { copyToClipboard } from './clipboard';

describe('copyToClipboard', () => {
	it('returns false immediately for empty text', async () => {
		expect(await copyToClipboard('')).toBe(false);
	});

	it('uses navigator.clipboard.writeText in secure contexts', async () => {
		const origWindow = (globalThis as any).window;
		const origNavigator = (globalThis as any).navigator;
		let written = '';

		(globalThis as any).window = { isSecureContext: true };
		(globalThis as any).navigator = {
			clipboard: {
				writeText: async (v: string) => {
					written = v;
				}
			}
		};

		try {
			const ok = await copyToClipboard('https://example.com/webhook');
			expect(ok).toBe(true);
			expect(written).toBe('https://example.com/webhook');
		} finally {
			(globalThis as any).window = origWindow;
			(globalThis as any).navigator = origNavigator;
		}
	});

	it('falls back synchronously via copy event listener on insecure origins', async () => {
		const origWindow = (globalThis as any).window;
		const origNavigator = (globalThis as any).navigator;
		const origDocument = (globalThis as any).document;

		let listener: ((e: any) => void) | null = null;
		let captured = '';

		(globalThis as any).window = { isSecureContext: false };
		(globalThis as any).navigator = {};
		(globalThis as any).document = {
			addEventListener: (_type: string, fn: any) => {
				listener = fn;
			},
			removeEventListener: () => {
				listener = null;
			},
			execCommand: (cmd: string) => {
				if (cmd !== 'copy' || !listener) return false;
				listener({
					clipboardData: {
						setData: (_fmt: string, val: string) => {
							captured = val;
						}
					},
					preventDefault: () => {}
				});
				return true;
			}
		};

		try {
			const ok = await copyToClipboard('curl -X POST https://example.com');
			expect(ok).toBe(true);
			expect(captured).toBe('curl -X POST https://example.com');
		} finally {
			(globalThis as any).window = origWindow;
			(globalThis as any).navigator = origNavigator;
			(globalThis as any).document = origDocument;
		}
	});
});
