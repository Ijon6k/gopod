<script lang="ts">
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
	let sizeClasses = $derived(size === 'sm' ? 'h-8 text-xs' : 'h-9 text-sm');
</script>

{#if label}
	<div class="flex flex-col gap-1.5">
		<label
			for={id}
			class="text-xs font-medium text-[var(--text-primary)]"
		>
			{label}{#if required}<span class="ml-0.5 text-[var(--status-red)]">*</span>{/if}
		</label>
		<div class="relative flex w-full items-center">
			<input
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
				class="w-full rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-surface)] pr-10 pl-3 text-[var(--text-primary)] placeholder:text-[var(--text-muted)] transition-colors outline-none focus:border-[var(--accent)] focus:ring-1 focus:ring-[var(--accent)]/40 disabled:cursor-not-allowed disabled:opacity-50 {sizeClasses} {className}"
			/>
			<button
				type="button"
				onclick={() => (visible = !visible)}
				{disabled}
				tabindex="-1"
				aria-label={visible ? 'Hide password' : 'Show password'}
				title={visible ? 'Hide password' : 'Show password'}
				class="absolute right-1 flex h-7 w-7 cursor-pointer items-center justify-center rounded-[var(--radius-sm)] border-0 bg-transparent text-[var(--text-tertiary)] transition-colors hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)] disabled:pointer-events-none disabled:opacity-40"
			>
				{#if visible}
					<EyeSlash size={15} />
				{:else}
					<Eye size={15} />
				{/if}
			</button>
		</div>
		{#if description}
			<p class="m-0 text-[11px] text-[var(--text-tertiary)]">{description}</p>
		{/if}
	</div>
{:else}
	<div class="relative flex w-full items-center">
		<input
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
			class="w-full rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-surface)] pr-10 pl-3 text-[var(--text-primary)] placeholder:text-[var(--text-muted)] transition-colors outline-none focus:border-[var(--accent)] focus:ring-1 focus:ring-[var(--accent)]/40 disabled:cursor-not-allowed disabled:opacity-50 {sizeClasses} {className}"
		/>
		<button
			type="button"
			onclick={() => (visible = !visible)}
			{disabled}
			tabindex="-1"
			aria-label={visible ? 'Hide password' : 'Show password'}
			title={visible ? 'Hide password' : 'Show password'}
			class="absolute right-1 flex h-7 w-7 cursor-pointer items-center justify-center rounded-[var(--radius-sm)] border-0 bg-transparent text-[var(--text-tertiary)] transition-colors hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)] disabled:pointer-events-none disabled:opacity-40"
		>
			{#if visible}
				<EyeSlash size={15} />
			{:else}
				<Eye size={15} />
			{/if}
		</button>
	</div>
{/if}
