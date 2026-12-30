// Clipboard utility that works on both HTTPS secure contexts and plain HTTP LAN origins.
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
		const textarea = document.createElement('textarea');
		textarea.value = text;
		textarea.setAttribute('readonly', '');
		textarea.style.position = 'fixed';
		textarea.style.top = '0';
		textarea.style.left = '-9999px';
		textarea.style.opacity = '0';
		textarea.style.pointerEvents = 'none';
		document.body.appendChild(textarea);
		textarea.focus();
		textarea.select();
		textarea.setSelectionRange(0, text.length);
		const ok = document.execCommand('copy');
		document.body.removeChild(textarea);
		return ok;
	} catch {
		return false;
	}
}
