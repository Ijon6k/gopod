import { describe, expect, it } from 'bun:test';
import { generateId } from './id';

const UUID_V4_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i;

describe('generateId', () => {
	it('returns a valid UUID v4 using native randomUUID when available', () => {
		const id = generateId();
		expect(id).toMatch(UUID_V4_RE);
		expect(generateId()).not.toBe(id);
	});

	it('falls back to crypto.getRandomValues when randomUUID is missing', () => {
		const desc = Object.getOwnPropertyDescriptor(globalThis, 'crypto');
		const origCrypto = globalThis.crypto;

		Object.defineProperty(globalThis, 'crypto', {
			configurable: true,
			value: {
				getRandomValues: (arr: Uint8Array) => origCrypto.getRandomValues(arr)
			}
		});

		try {
			const id = generateId();
			expect(id).toMatch(UUID_V4_RE);
			expect(generateId()).not.toBe(id);
		} finally {
			if (desc) {
				Object.defineProperty(globalThis, 'crypto', desc);
			}
		}
	});

	it('falls back to Math.random hex segments when crypto is undefined', () => {
		const desc = Object.getOwnPropertyDescriptor(globalThis, 'crypto');

		Object.defineProperty(globalThis, 'crypto', {
			configurable: true,
			value: undefined
		});

		try {
			const id = generateId();
			expect(id).toMatch(UUID_V4_RE);
			expect(generateId()).not.toBe(id);
		} finally {
			if (desc) {
				Object.defineProperty(globalThis, 'crypto', desc);
			}
		}
	});
});
