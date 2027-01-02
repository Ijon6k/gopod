const RELOAD_KEY = 'gopod.chunkReloadAt';
const RELOAD_COOLDOWN_MS = 15_000;

function isChunkLoadError(err: unknown): boolean {
	const msg =
		err instanceof Error
			? err.message
			: typeof err === 'string'
				? err
				: err && typeof err === 'object' && 'message' in err
					? String((err as { message?: unknown }).message ?? '')
					: '';
	return (
		msg.includes('Failed to fetch dynamically imported module') ||
		msg.includes('Importing a module script failed') ||
		msg.includes('error loading dynamically imported module') ||
		msg.includes('ChunkLoadError') ||
		msg.includes('Unable to preload CSS')
	);
}

function reloadOnceForStaleChunk(): boolean {
	if (typeof window === 'undefined') return false;
	try {
		const last = Number(sessionStorage.getItem(RELOAD_KEY) || '0');
		const now = Date.now();
		if (now - last < RELOAD_COOLDOWN_MS) return false;
		sessionStorage.setItem(RELOAD_KEY, String(now));
		window.location.reload();
		return true;
	} catch {
		return false;
	}
}

if (typeof window !== 'undefined') {
	window.addEventListener('vite:preloadError', (event) => {
		if (reloadOnceForStaleChunk()) {
			event.preventDefault();
		}
	});
}

export const handleError = ({ error }: { error: unknown }) => {
	if (isChunkLoadError(error)) {
		reloadOnceForStaleChunk();
		return {
			message: 'A newer version of GOPOD is available. Reload the page to continue.'
		};
	}
	const message =
		error instanceof Error && error.message ? error.message : 'An unexpected error occurred.';
	return { message };
};
