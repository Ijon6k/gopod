/**
 * Generates an RFC 4122 UUID v4 string that works on both HTTPS/localhost
 * and insecure HTTP LAN origins where `crypto.randomUUID()` is unavailable.
 */
export function generateId(): string {
	const c = typeof globalThis !== 'undefined' ? globalThis.crypto : undefined;

	if (c && typeof c.randomUUID === 'function') {
		return c.randomUUID();
	}

	if (c && typeof c.getRandomValues === 'function') {
		const bytes = new Uint8Array(16);
		c.getRandomValues(bytes);
		bytes[6] = (bytes[6] & 0x0f) | 0x40;
		bytes[8] = (bytes[8] & 0x3f) | 0x80;
		const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0'));
		return `${hex[0]}${hex[1]}${hex[2]}${hex[3]}-${hex[4]}${hex[5]}-${hex[6]}${hex[7]}-${hex[8]}${hex[9]}-${hex[10]}${hex[11]}${hex[12]}${hex[13]}${hex[14]}${hex[15]}`;
	}

	// Final fallback when Web Crypto is completely unavailable.
	return 'xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx'.replace(/[xy]/g, (ch) => {
		const r = (Math.random() * 16) | 0;
		const v = ch === 'x' ? r : (r & 0x3) | 0x8;
		return v.toString(16);
	});
}
