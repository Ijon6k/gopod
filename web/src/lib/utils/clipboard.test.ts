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

	it('preserves textarea selection without wiping it via selectNodeContents on Tier 3 fallback', async () => {
		const origWindow = (globalThis as any).window;
		const origNavigator = (globalThis as any).navigator;
		const origDocument = (globalThis as any).document;

		let execCalls = 0;
		let selectedRange = false;
		let selectCalled = false;
		let readonlySet = false;
		let selectionWiped = false;
		let appendedEl: any = null;
		const body = {
			appendChild: (el: any) => {
				appendedEl = el;
				el.parentNode = body;
			},
			removeChild: (el: any) => {
				if (appendedEl === el) appendedEl = null;
				el.parentNode = null;
			}
		};

		(globalThis as any).window = {
			isSecureContext: false,
			getSelection: () => ({
				removeAllRanges: () => {
					selectionWiped = true;
				},
				addRange: () => {
					selectionWiped = true;
				}
			})
		};
		(globalThis as any).navigator = {};
		(globalThis as any).document = {
			activeElement: null,
			body,
			addEventListener: () => {},
			removeEventListener: () => {},
			createElement: () => ({
				value: '',
				style: {},
				parentNode: null,
				setAttribute: (name: string) => {
					if (name === 'readonly') readonlySet = true;
				},
				focus: () => {},
				select: () => {
					selectCalled = true;
				},
				setSelectionRange: (start: number, end: number) => {
					selectedRange = start === 0 && end === '103.108.130.174'.length;
				}
			}),
			execCommand: (cmd: string) => {
				if (cmd !== 'copy') return false;
				execCalls += 1;
				return execCalls === 2;
			}
		};

		try {
			const ok = await copyToClipboard('103.108.130.174');
			expect(ok).toBe(true);
			expect(execCalls).toBe(2);
			expect(readonlySet).toBe(true);
			expect(selectCalled).toBe(true);
			expect(selectedRange).toBe(true);
			expect(selectionWiped).toBe(false);
			expect(appendedEl).toBeNull();
		} finally {
			(globalThis as any).window = origWindow;
			(globalThis as any).navigator = origNavigator;
			(globalThis as any).document = origDocument;
		}
	});
});
