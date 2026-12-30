<script lang="ts">
	import {
		Field,
		InputGroup,
		InputGroupInput,
		InputGroupAddon,
		InputGroupButton
	} from '$lib/components/ui';
	import { Eye, EyeSlash } from 'phosphor-svelte';

	interface Props {
		value?: string;
		id?: string;
		name?: string;
		label?: string;
		description?: string;
		placeholder?: string;
		autocomplete?: string;
		required?: boolean;
		disabled?: boolean;
		size?: 'sm' | 'base';
		class?: string;
		onkeydown?: (e: KeyboardEvent) => void;
		oninput?: (e: Event) => void;
	}

	let {
		value = $bindable(''),
		id,
		name,
		label,
		description,
		placeholder = '',
		autocomplete,
		required = false,
		disabled = false,
		size = 'base',
		class: className = '',
		onkeydown,
		oninput
	}: Props = $props();

	let visible = $state(false);
</script>

{#snippet inputGroupControl()}
	<InputGroup class="w-full" {size}>
		<InputGroupInput
			{id}
			{name}
			type={visible ? 'text' : 'password'}
			bind:value
			{placeholder}
			autocomplete={autocomplete as any}
			{required}
			{disabled}
			{onkeydown}
			{oninput}
			class={className}
		/>
		<InputGroupAddon align="end">
			<InputGroupButton
				icon={visible ? EyeSlash : Eye}
				{disabled}
				tabindex={-1}
				aria-label={visible ? 'Hide password' : 'Show password'}
				title={visible ? 'Hide password' : 'Show password'}
				onclick={() => (visible = !visible)}
			/>
		</InputGroupAddon>
	</InputGroup>
{/snippet}

{#if label}
	<Field {label} {description} {required}>
		{@render inputGroupControl()}
	</Field>
{:else}
	{@render inputGroupControl()}
{/if}
