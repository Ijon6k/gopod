<script lang="ts">
	import type { Component, Snippet } from 'svelte';
	import { Button as KumoButton, Tooltip, TooltipProvider } from 'kumo-svelte';
	import {
		resolveButtonAriaLabel,
		resolveButtonWrapperClass,
		resolveTitleLabel
	} from './button-props';

	interface Props {
		children?: Snippet;
		class?: string;
		icon?: Component;
		href?: string;
		external?: boolean;
		type?: 'button' | 'submit' | 'reset';
		disabled?: boolean;
		shape?: 'base' | 'circle' | 'square';
		size?: 'base' | 'xs' | 'sm' | 'lg';
		variant?:
			'secondary' | 'primary' | 'ghost' | 'destructive' | 'secondary-destructive' | 'outline';
		loading?: boolean;
		title?: string | number;
		componentName?: 'Button' | 'LinkButton' | 'Toolbar.Button';
		'aria-label'?: string;
		'aria-labelledby'?: string;
		[key: string]: unknown;
	}

	let {
		children,
		title,
		class: className,
		'aria-label': ariaLabel,
		'aria-labelledby': ariaLabelledby,
		...rest
	}: Props = $props();

	const titleLabel = $derived(resolveTitleLabel(title));
	const resolvedAriaLabel = $derived(
		resolveButtonAriaLabel({
			ariaLabel,
			ariaLabelledby,
			hasChildren: Boolean(children),
			titleLabel
		})
	);
	const wrapperClass = $derived(resolveButtonWrapperClass(className));
</script>

{#snippet triggerWrapper(triggerProps: Record<string, unknown>)}
	<span {...triggerProps} class={wrapperClass}>
		<KumoButton
			class={className}
			aria-label={resolvedAriaLabel}
			aria-labelledby={ariaLabelledby}
			{...rest}
		>
			{#if children}
				{@render children()}
			{/if}
		</KumoButton>
	</span>
{/snippet}

{#if titleLabel}
	<TooltipProvider>
		<Tooltip trigger={triggerWrapper}>{titleLabel}</Tooltip>
	</TooltipProvider>
{:else}
	<KumoButton
		class={className}
		aria-label={resolvedAriaLabel}
		aria-labelledby={ariaLabelledby}
		{...rest}
	>
		{#if children}
			{@render children()}
		{/if}
	</KumoButton>
{/if}
