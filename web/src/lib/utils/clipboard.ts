// Bulletproof clipboard helper that works on HTTPS/localhost AND plain HTTP LAN
// origins, including inside focus-trapped dialogs (LayerDialog / bits-ui) and
// privacy-hardened Chromium/Brave browsers.

function copySyncFallback(text: string): boolean {
	if (typeof document === 'undefined') return false;

	let handled = false;
	const onCopy = (e: ClipboardEvent) => {
		if (!e.clipboardData) return;
		e.clipboardData.setData('text/plain', text);
		e.preventDefault();
		handled = true;
	};

	document.addEventListener('copy', onCopy, { capture: true });
	try {
		// Tier 2: direct copy event interception (zero focus-trap interference)
		try {
			const directOk = document.execCommand('copy');
			if (handled) return true;
			if (directOk && !handled) {
				// Some browsers return true without firing the listener if nothing is selected;
				// proceed to Tier 3 to guarantee our exact text lands in the clipboard.
			}
		} catch {
			// Fall through to Tier 3 below.
		}

		// Tier 3: selection-backed textarea attached inside the active dialog
		const prevActive = document.activeElement as HTMLElement | null;
		const host =
			(prevActive?.closest(
				'[role="dialog"], [role="alertdialog"], [data-dialog-content], dialog'
			) as HTMLElement | null) ?? document.body;

		const textarea = document.createElement('textarea');
		textarea.value = text;
		textarea.setAttribute('readonly', '');
		textarea.style.position = 'fixed';
		textarea.style.top = '0';
		textarea.style.left = '0';
		textarea.style.width = '2em';
		textarea.style.height = '2em';
		textarea.style.padding = '0';
		textarea.style.border = '0';
		textarea.style.outline = '0';
		textarea.style.background = 'transparent';
		textarea.style.opacity = '0';
		textarea.style.fontSize = '16px';
		host.appendChild(textarea);

		let execOk = false;
		try {
			textarea.focus({ preventScroll: true });
			textarea.select();
			textarea.setSelectionRange(0, text.length);

			execOk = document.execCommand('copy');
		} finally {
			if (textarea.parentNode === host) {
				host.removeChild(textarea);
			}
			prevActive?.focus?.({ preventScroll: true });
		}

		return handled || execOk;
	} finally {
		document.removeEventListener('copy', onCopy, { capture: true });
	}
}

/**
 * Copies text to the system clipboard.
 * Runs synchronously when called on insecure HTTP origins so the browser
 * preserves the active user click gesture.
 */
export function copyToClipboard(text: string): Promise<boolean> {
	if (!text) return Promise.resolve(false);

	// Secure contexts (HTTPS / localhost): prefer async Clipboard API with sync fallback
	if (
		typeof navigator !== 'undefined' &&
		typeof window !== 'undefined' &&
		window.isSecureContext &&
		navigator.clipboard?.writeText
	) {
		return navigator.clipboard.writeText(text).then(
			() => true,
			() => copySyncFallback(text)
		);
	}

	// Insecure HTTP LAN origins: run synchronously inside the click gesture
	return Promise.resolve(copySyncFallback(text));
}

/**
 * Synchronous copy helper for click handlers that already have the string value.
 * Preserves the exact user gesture without yielding to a microtask.
 */
export function copyTextSync(text: string): boolean {
	if (!text) return false;
	return copySyncFallback(text);
}
