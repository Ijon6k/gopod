const SECRET_KEY_TOKENS = [
	'SECRET',
	'PASSWORD',
	'PASSWD',
	'TOKEN',
	'API_KEY',
	'APIKEY',
	'PRIVATE_KEY',
	'ACCESS_KEY',
	'AUTH',
	'CREDENTIAL',
	'DSN',
	'DATABASE_URL'
];

export const QUADLET_SECRET_MASK = '••••••';

export function isSensitiveQuadletEnvKey(key: string): boolean {
	const upper = (key || '').trim().toUpperCase();
	if (!upper) return false;
	return SECRET_KEY_TOKENS.some((tok) => upper.includes(tok));
}

export function maskQuadletRawSecrets(ini: string): string {
	if (!ini) return ini;
	return ini
		.split('\n')
		.map((line) => {
			const trimmed = line.trim();
			if (!/^environment\s*=/i.test(trimmed)) return line;
			const eqIdx = line.indexOf('=');
			if (eqIdx < 0) return line;
			const prefix = line.slice(0, eqIdx + 1);
			const rawVal = line.slice(eqIdx + 1).trim();
			let quote = '';
			let unquoted = rawVal;
			if (
				rawVal.length >= 2 &&
				((rawVal.startsWith('"') && rawVal.endsWith('"')) ||
					(rawVal.startsWith("'") && rawVal.endsWith("'")))
			) {
				quote = rawVal[0];
				unquoted = rawVal.slice(1, -1);
			}
			const innerEq = unquoted.indexOf('=');
			if (innerEq <= 0) return line;
			const envKey = unquoted.slice(0, innerEq).trim();
			const envVal = unquoted.slice(innerEq + 1);
			if (!envVal || envVal === QUADLET_SECRET_MASK) return line;
			if (isSensitiveQuadletEnvKey(envKey)) {
				return `${prefix}${quote}${envKey}=${QUADLET_SECRET_MASK}${quote}`;
			}
			return line;
		})
		.join('\n');
}

export function hasSensitiveQuadletInlineEnv(ini: string): boolean {
	if (!ini) return false;
	return ini.split('\n').some((line) => {
		const trimmed = line.trim();
		if (!/^environment\s*=/i.test(trimmed)) return false;
		const eqIdx = trimmed.indexOf('=');
		if (eqIdx < 0) return false;
		const rawVal = trimmed
			.slice(eqIdx + 1)
			.trim()
			.replace(/^["']|["']$/g, '');
		const innerEq = rawVal.indexOf('=');
		if (innerEq <= 0) return false;
		return isSensitiveQuadletEnvKey(rawVal.slice(0, innerEq).trim());
	});
}
