import { describe, expect, it } from 'bun:test';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import {
	resolveButtonAriaLabel,
	resolveButtonWrapperClass,
	resolveTitleLabel
} from './button-props';

describe('Button wrapper & CopyButton title/onclick safety', () => {
	it('resolves non-empty title labels and trims whitespace-only titles', () => {
		expect(resolveTitleLabel('Copy IP')).toBe('Copy IP');
		expect(resolveTitleLabel('   ')).toBeUndefined();
		expect(resolveTitleLabel(42)).toBe('42');
		expect(resolveTitleLabel(undefined)).toBeUndefined();
	});

	it('falls back to title for icon-only button aria-label', () => {
		expect(
			resolveButtonAriaLabel({
				hasChildren: false,
				titleLabel: 'Copy to clipboard'
			})
		).toBe('Copy to clipboard');

		expect(
			resolveButtonAriaLabel({
				ariaLabel: 'Custom label',
				hasChildren: false,
				titleLabel: 'Copy to clipboard'
			})
		).toBe('Custom label');

		expect(
			resolveButtonAriaLabel({
				hasChildren: true,
				titleLabel: 'Copy to clipboard'
			})
		).toBeUndefined();
	});

	it('preserves w-full and flex-1 on tooltip trigger wrapper', () => {
		expect(resolveButtonWrapperClass('gap-1')).toBe('inline-flex');
		expect(resolveButtonWrapperClass('w-full justify-center')).toBe('inline-flex w-full');
		expect(resolveButtonWrapperClass('flex-1 w-full')).toBe('inline-flex w-full flex-1');
	});

	it('strips title from KumoButton so bits-ui triggerProps never overwrite onclick', () => {
		const btnSrc = readFileSync(resolve(import.meta.dir, './Button.svelte'), 'utf8');
		expect(btnSrc).toContain('title,');
		expect(btnSrc).toContain('...rest');
		expect(btnSrc).not.toMatch(/<KumoButton[^>]*\btitle=/);

		const copySrc = readFileSync(resolve(import.meta.dir, './CopyButton.svelte'), 'utf8');
		expect(copySrc).toContain("import Button from './Button.svelte'");
		expect(copySrc).not.toContain("from 'kumo-svelte'");

		const passwordSrc = readFileSync(resolve(import.meta.dir, './PasswordInput.svelte'), 'utf8');
		expect(passwordSrc).not.toMatch(/<InputGroupButton[^>]*\btitle=/);
	});
});
