<script lang="ts">
	import { Copy, Check } from 'phosphor-svelte';
	import { Button } from 'kumo-svelte';
	import { copyTextSync, copyToClipboard } from '$lib/utils/clipboard';

	export type CopyButtonVariant = 'icon' | 'inline' | 'button' | 'ghost' | 'chip';

	interface Props {
		/** Text string to copy, or a sync/async getter invoked on click. */
		text: string | (() => string | Promise<string>);
		label?: string;
		copiedLabel?: string;
		variant?: CopyButtonVariant;
		size?: number;
		disabled?: boolean;
		hideLabelOnMobile?: boolean;
		class?: string;
		title?: string;
		oncopied?: () => void;
	}

	let {
		text,
		label,
		copiedLabel = 'Copied',
		variant = 'icon',
		size = 13,
		disabled = false,
		hideLabelOnMobile = false,
		class: className = '',
		title = 'Copy to clipboard',
		oncopied
	}: Props = $props();

	let copied = $state(false);
	let busy = $state(false);
	let timeoutId: ReturnType<typeof setTimeout> | null = null;

	function markCopied() {
		copied = true;
		oncopied?.();
		if (timeoutId) clearTimeout(timeoutId);
		timeoutId = setTimeout(() => {
			copied = false;
		}, 1800);
	}

	function isSecure(): boolean {
		return (
			typeof window !== 'undefined' &&
			typeof navigator !== 'undefined' &&
			Boolean(window.isSecureContext && navigator.clipboard?.writeText)
		);
	}

	async function handleCopy(e: MouseEvent) {
		e.stopPropagation();
		if (disabled || busy) return;

		if (typeof text === 'string') {
			if (!text) return;
			// On insecure HTTP LAN origins, copy synchronously inside the click gesture
			// so focus-trapped modals and strict browsers accept execCommand('copy').
			if (!isSecure()) {
				if (copyTextSync(text)) markCopied();
				else console.error('Failed to copy to clipboard');
				return;
			}
			const ok = await copyToClipboard(text);
			if (ok) markCopied();
			else console.error('Failed to copy to clipboard');
			return;
		}

		// Getter path (supports lazy/async values such as revealed secrets)
		busy = true;
		try {
			const resolved = text();
			if (typeof resolved === 'string') {
				if (!resolved) return;
				if (!isSecure()) {
					if (copyTextSync(resolved)) markCopied();
					else console.error('Failed to copy to clipboard');
					return;
				}
				if (await copyToClipboard(resolved)) markCopied();
				else console.error('Failed to copy to clipboard');
			} else {
				const value = await resolved;
				if (!value) return;
				if (await copyToClipboard(value)) markCopied();
				else console.error('Failed to copy to clipboard');
			}
		} finally {
			busy = false;
		}
	}

	let resolvedAriaLabel = $derived(copied ? copiedLabel : label || title);
</script>

{#if variant === 'inline'}
	<button
		type="button"
		onclick={handleCopy}
		disabled={disabled || busy}
		{title}
		aria-label={resolvedAriaLabel}
		class="inline-flex cursor-pointer items-center gap-1 border-0 bg-transparent p-0 text-[11px] font-medium whitespace-nowrap text-[var(--accent)] transition-colors hover:underline disabled:cursor-not-allowed disabled:opacity-50 {className}"
	>
		{#if copied}
			<Check {size} class="shrink-0 text-[var(--status-green)]" />
			<span class="text-[var(--status-green)]">{copiedLabel}</span>
		{:else}
			<Copy {size} class="shrink-0" />
			{#if label}
				<span class={hideLabelOnMobile ? 'hidden sm:inline' : ''}>{label}</span>
			{/if}
		{/if}
	</button>
{:else if variant === 'chip'}
	<button
		type="button"
		onclick={handleCopy}
		disabled={disabled || busy}
		{title}
		aria-label={resolvedAriaLabel}
		class="inline-flex cursor-pointer items-center gap-1 rounded-[var(--radius-sm)] border border-kumo-line bg-kumo-base px-2 py-0.5 font-[var(--font-mono)] text-[11px] whitespace-nowrap text-kumo-subtle transition-colors hover:border-[var(--accent)] hover:text-kumo-default disabled:cursor-not-allowed disabled:opacity-50 {className}"
	>
		{#if copied}
			<Check {size} class="shrink-0 text-[var(--status-green)]" />
			<span class="text-[var(--status-green)]">{copiedLabel}</span>
		{:else}
			<Copy {size} class="shrink-0" />
			{#if label}
				<span>{label}</span>
			{/if}
		{/if}
	</button>
{:else if variant === 'button'}
	<Button
		variant="secondary"
		size="sm"
		disabled={disabled || busy}
		onclick={handleCopy}
		{title}
		aria-label={resolvedAriaLabel}
		class="gap-1.5 whitespace-nowrap {className}"
	>
		{#if copied}
			<Check {size} class="shrink-0 text-[var(--status-green)]" />
			<span class="text-[var(--status-green)]">{copiedLabel}</span>
		{:else}
			<Copy {size} class="shrink-0" />
			{#if label}
				<span class={hideLabelOnMobile ? 'hidden sm:inline' : ''}>{label}</span>
			{/if}
		{/if}
	</Button>
{:else if variant === 'ghost'}
	<Button
		variant="ghost"
		size="sm"
		disabled={disabled || busy}
		onclick={handleCopy}
		{title}
		aria-label={resolvedAriaLabel}
		class="gap-1.5 whitespace-nowrap {className}"
	>
		{#if copied}
			<Check {size} class="shrink-0 text-[var(--status-green)]" />
			<span class="font-medium text-[var(--status-green)]">{copiedLabel}</span>
		{:else}
			<Copy {size} class="shrink-0" />
			{#if label}
				<span class={hideLabelOnMobile ? 'hidden sm:inline' : ''}>{label}</span>
			{/if}
		{/if}
	</Button>
{:else}
	<Button
		variant="ghost"
		size="sm"
		shape={label ? 'base' : 'square'}
		disabled={disabled || busy}
		onclick={handleCopy}
		{title}
		aria-label={resolvedAriaLabel}
		class="text-kumo-subtle hover:text-kumo-default {className}"
	>
		{#if copied}
			<Check {size} class="shrink-0 text-[var(--status-green)]" />
			{#if label}
				<span class="text-xs text-[var(--status-green)]">{copiedLabel}</span>
			{/if}
		{:else}
			<Copy {size} class="shrink-0" />
			{#if label}
				<span class="text-xs {hideLabelOnMobile ? 'hidden sm:inline' : ''}">{label}</span>
			{/if}
		{/if}
	</Button>
{/if}
