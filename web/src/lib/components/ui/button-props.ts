export function resolveTitleLabel(title: string | number | undefined): string | undefined {
	if (typeof title === 'string') {
		return title.trim() ? title : undefined;
	}
	if (title !== undefined) {
		return String(title);
	}
	return undefined;
}

export function resolveButtonAriaLabel(opts: {
	ariaLabel?: string;
	ariaLabelledby?: string;
	hasChildren: boolean;
	titleLabel?: string;
}): string | undefined {
	return (
		opts.ariaLabel ?? (!opts.hasChildren && !opts.ariaLabelledby ? opts.titleLabel : undefined)
	);
}

export function resolveButtonWrapperClass(className?: string): string {
	return [
		'inline-flex',
		className && /\bw-full\b/.test(className) ? 'w-full' : '',
		className && /\bflex-1\b/.test(className) ? 'flex-1' : ''
	]
		.filter(Boolean)
		.join(' ');
}
