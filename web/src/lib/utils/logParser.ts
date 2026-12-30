export type LogLevel = 'error' | 'warn' | 'ok' | 'step' | 'hint' | 'info';

export interface ParsedLogLine {
	timestamp?: string;
	level: LogLevel;
	message: string;
	raw: string;
}

export interface LogDiagnostic {
	code: string;
	title: string;
	summary: string;
	action: string;
}

const TIMESTAMP_RE = /^\[(\d{2}:\d{2}:\d{2})\]\s*(.*)$/;
const LEVEL_TAG_RE = /^\[(ERROR|WARN|OK|STEP|HINT|INFO)\]\s*(.*)$/i;
const LEGACY_EMOJI_PREFIX_RE =
	/^(?:[\u{1F300}-\u{1FAFF}\u{2600}-\u{27BF}\u{2300}-\u{23FF}\u2B50\u2139\u25B6\u23F9\u2B06\u2B07]+\ufe0f?\s*)+/u;

export function parseLogLine(raw: string): ParsedLogLine {
	let rest = raw.trimEnd();
	let timestamp: string | undefined;

	const tsMatch = TIMESTAMP_RE.exec(rest);
	if (tsMatch) {
		timestamp = tsMatch[1];
		rest = tsMatch[2] ?? '';
	}

	// Detect severity from legacy emojis in older stored logs before stripping them.
	let legacyLevel: LogLevel | null = null;
	if (/^(?:❌|🚨)/.test(rest)) legacyLevel = 'error';
	else if (/^(?:⚠️|🛑)/.test(rest)) legacyLevel = 'warn';
	else if (/^(?:✅|💚)/.test(rest)) legacyLevel = 'ok';
	else if (/^(?:🚀|🔨|📦|📥|⏳|🧹|🔄|🔁|⏪|🌐|🚂|⚙️)/.test(rest)) legacyLevel = 'step';
	else if (/^💡/.test(rest)) legacyLevel = 'hint';

	// Clean up any legacy leading emojis from older stored deployment logs.
	rest = rest.replace(LEGACY_EMOJI_PREFIX_RE, '');

	let level: LogLevel | null = null;
	const tagMatch = LEVEL_TAG_RE.exec(rest);
	if (tagMatch) {
		const tag = tagMatch[1].toUpperCase();
		rest = tagMatch[2] ?? '';
		if (tag === 'ERROR') level = 'error';
		else if (tag === 'WARN') level = 'warn';
		else if (tag === 'OK') level = 'ok';
		else if (tag === 'STEP') level = 'step';
		else if (tag === 'HINT') level = 'hint';
		else level = 'info';
	} else if (legacyLevel) {
		level = legacyLevel;
	}

	if (!level) {
		const lower = rest.toLowerCase();
		if (
			lower.includes('[error]') ||
			lower.startsWith('error:') ||
			lower.includes('error: initializing') ||
			lower.includes('error: statfs') ||
			lower.startsWith('runtimeerror:') ||
			lower.startsWith('traceback (most recent call last):') ||
			lower.includes('failed') ||
			lower.includes('sigterm') ||
			lower.includes('fatal:') ||
			lower.includes('exited with error')
		) {
			level = 'error';
		} else if (lower.startsWith('warning:') || lower.includes('[warn]')) {
			level = 'warn';
		} else if (
			lower.includes('deployed successfully') ||
			lower.includes('http 200 ok') ||
			lower.includes('passed healthcheck') ||
			lower.includes('completed successfully')
		) {
			level = 'ok';
		} else if (
			lower.startsWith('executing:') ||
			lower.startsWith('cloning ') ||
			lower.startsWith('trying to pull ') ||
			lower.startsWith('building ')
		) {
			level = 'step';
		} else {
			level = 'info';
		}
	}

	return {
		timestamp,
		level,
		message: rest,
		raw
	};
}

function shortenComposePath(full: string): string {
	const idx = full.indexOf('/code/');
	if (idx >= 0 && idx + 6 < full.length) {
		return `./${full.slice(idx + 6)}`;
	}
	return full;
}

function extractRegistryHost(imageRef: string): string {
	const parts = imageRef.trim().split('/');
	if (
		parts.length >= 2 &&
		(parts[0].includes('.') || parts[0].includes(':') || parts[0] === 'localhost')
	) {
		return parts[0];
	}
	return '';
}

// Extracts structured troubleshooting tips from [HINT] lines emitted by the backend.
// Only falls back to deterministic client-side pattern matching for older stored
// logs when deploymentFailed is strictly true and no [HINT] lines are present.
const LAYER_PROGRESS_RE =
	/^([0-9a-f]{12})\s+(?:Waiting|Pulling fs layer|Downloading|Verifying Checksum|Download complete|Extracting|Pull complete|Already exists)\b/i;

// Collapses repeated per-layer container pull progress lines (e.g. Compose v2
// Downloading [...] / Extracting [...]) in-place by 12-hex layer ID, matching
// terminal progress behavior without rendering hundreds of duplicate DOM rows.
export function collapseProgressLines(lines: ParsedLogLine[]): ParsedLogLine[] {
	const out: ParsedLogLine[] = [];
	const layerIndex = new Map<string, number>();

	for (const entry of lines) {
		const m = LAYER_PROGRESS_RE.exec(entry.message.trim());
		if (!m) {
			out.push(entry);
			continue;
		}
		const layerID = m[1].toLowerCase();
		const existingIdx = layerIndex.get(layerID);
		if (existingIdx !== undefined) {
			out[existingIdx] = entry;
		} else {
			layerIndex.set(layerID, out.length);
			out.push(entry);
		}
	}

	return out;
}

export function extractDiagnostics(lines: string[], deploymentFailed: boolean): LogDiagnostic[] {
	if (!deploymentFailed || lines.length === 0) return [];

	const parsed = lines.map(parseLogLine);
	const fromHints: LogDiagnostic[] = [];

	for (const item of parsed) {
		if (item.level !== 'hint') continue;
		const colonIdx = item.message.indexOf(':');
		if (colonIdx > 0) {
			const title = item.message.slice(0, colonIdx).trim();
			const body = item.message.slice(colonIdx + 1).trim();
			fromHints.push({
				code: 'HINT',
				title,
				summary: body,
				action: ''
			});
		} else {
			fromHints.push({
				code: 'HINT',
				title: 'Troubleshooting Tip',
				summary: item.message,
				action: ''
			});
		}
	}

	if (fromHints.length > 0) {
		return fromHints;
	}

	// Fallback for pre-diagnostic stored logs on failed deployments.
	const diags: LogDiagnostic[] = [];
	const seen = new Set<string>();
	const add = (d: LogDiagnostic, detail = '') => {
		const key = `${d.code}\0${detail}`;
		if (seen.has(key)) return;
		seen.add(key);
		diags.push(d);
	};

	let lastPulled = '';
	for (const item of parsed) {
		const line = item.message;
		const lower = line.toLowerCase();

		const pullMatch = /(?:trying to pull|pulling)\s+([a-zA-Z0-9._/-]+(?::[a-zA-Z0-9._-]+)?)/i.exec(
			line
		);
		if (pullMatch?.[1]) {
			lastPulled = pullMatch[1].replace(/\.+$/, '');
		}

		const statfsMatch = /statfs\s+([^:]+):\s*no such file or directory/i.exec(line);
		if (statfsMatch?.[1]) {
			const shortPath = shortenComposePath(statfsMatch[1].trim());
			add(
				{
					code: 'MISSING_BIND_MOUNT',
					title: 'Missing bind-mount file or directory',
					summary: `Host path '${shortPath}' does not exist. Podman does not auto-create missing bind-mount targets.`,
					action:
						'Verify the file is committed to your Git repository (check .gitignore), or switch this mount to a named volume.'
				},
				shortPath
			);
			continue;
		}

		const envPyMatch = /RuntimeError:\s*([A-Z][A-Z0-9_]*)\s+is required/.exec(line);
		if (envPyMatch?.[1]) {
			const v = envPyMatch[1];
			add(
				{
					code: 'MISSING_ENV_VAR',
					title: 'Missing required environment variable',
					summary: `Variable '${v}' is required by your Compose manifest but is not defined.`,
					action: `Add '${v}' in the service Environment tab and redeploy.`
				},
				v
			);
			continue;
		}

		if (
			lower.includes('unable to retrieve auth token') ||
			lower.includes('invalid username/password: unauthorized') ||
			lower.includes('requested access to the resource is denied') ||
			lower.includes('authentication required')
		) {
			const host = lastPulled ? extractRegistryHost(lastPulled) : '';
			add(
				{
					code: 'REGISTRY_UNAUTHORIZED',
					title: 'Registry authentication failed',
					summary: host
						? `Registry '${host}' rejected the image pull as unauthorized.`
						: 'Registry rejected the image pull as unauthorized.',
					action:
						'Add or update valid credentials under Credentials -> Container Registries and verify token read permissions.'
				},
				host
			);
			continue;
		}

		if (
			lower.includes('address already in use') ||
			lower.includes('cannot listen on the tcp port')
		) {
			add({
				code: 'PORT_CONFLICT',
				title: 'Host port conflict',
				summary: 'The requested host port is already bound by another process or container.',
				action: 'Remap the published host port or stop the conflicting workload.'
			});
			continue;
		}

		if (
			lower.includes('repository not found') ||
			lower.includes('permission denied (publickey)') ||
			lower.includes('could not read username') ||
			lower.includes('fatal: unable to access')
		) {
			add({
				code: 'GIT_AUTH_FAILED',
				title: 'Git repository access failed',
				summary: 'Unable to authenticate or reach the configured Git repository.',
				action:
					'Check your GitHub App installation, SSH Deploy Key, or Git Access Token under Credentials.'
			});
			continue;
		}

		if (
			lower.includes('manifest unknown') ||
			lower.includes('image not known') ||
			lower.includes('not found: manifest')
		) {
			add(
				{
					code: 'IMAGE_NOT_FOUND',
					title: 'Container image not found',
					summary: lastPulled
						? `Image '${lastPulled}' was not found in the registry.`
						: 'The requested container image or tag does not exist in the registry.',
					action: 'Verify the image name, tag, and CPU architecture (amd64/arm64).'
				},
				lastPulled
			);
			continue;
		}

		if (
			lower.includes('oomkilled') ||
			lower.includes('exit code 137') ||
			lower.includes('exit status 137')
		) {
			add({
				code: 'OOM_KILLED',
				title: 'Container terminated due to memory limit',
				summary: 'The process exited with code 137 (OOMKilled).',
				action: 'Increase the container memory limit or review application memory usage.'
			});
			continue;
		}

		if (
			lower.includes('healthcheck failed') ||
			lower.includes('readiness probe timed out') ||
			lower.includes('did not become healthy')
		) {
			add({
				code: 'HEALTHCHECK_TIMEOUT',
				title: 'Service healthcheck did not pass',
				summary: 'The workload started but failed to report healthy before the timeout expired.',
				action: 'Open the service Containers and Logs tabs to inspect startup errors.'
			});
		}
	}

	return diags;
}
