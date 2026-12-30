// Clipboard utility that works on both HTTPS secure contexts and plain HTTP LAN origins,
// including inside focus-trapped modals (LayerDialog / bits-ui).
export async function copyToClipboard(text: string): Promise<boolean> {
	if (!text) return false;

	if (
		typeof navigator !== 'undefined' &&
		typeof window !== 'undefined' &&
		window.isSecureContext &&
		navigator.clipboard?.writeText
	) {
		try {
			await navigator.clipboard.writeText(text);
			return true;
		} catch {
			// Fall through to legacy textarea copy below.
		}
	}

	if (typeof document === 'undefined') return false;

	try {
		const prevActive = document.activeElement as HTMLElement | null;
		// Append inside the active focus-trapped dialog if present; otherwise a
		// modal focus trap (LayerDialog / bits-ui) can block focus/selection on a
		// textarea attached to document.body.
		const host =
			(prevActive?.closest(
				'[role="dialog"], [role="alertdialog"], [data-dialog-content], dialog'
			) as HTMLElement | null) ?? document.body;

		const textarea = document.createElement('textarea');
		textarea.value = text;
		textarea.setAttribute('readonly', '');
		textarea.style.position = 'fixed';
		textarea.style.top = '0';
		textarea.style.left = '-9999px';
		textarea.style.opacity = '0';
		textarea.style.pointerEvents = 'none';
		host.appendChild(textarea);
		textarea.focus({ preventScroll: true });
		textarea.select();
		textarea.setSelectionRange(0, text.length);
		const ok = document.execCommand('copy');
		host.removeChild(textarea);
		prevActive?.focus?.({ preventScroll: true });
		return ok;
	} catch {
		return false;
	}
}
