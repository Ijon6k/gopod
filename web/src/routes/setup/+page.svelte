<script lang="ts">
	import { goto } from '$app/navigation';
	import { authStore } from '$lib/stores/auth.svelte';
	import { Input, Banner } from 'kumo-svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import { PasswordInput } from '$lib/components/ui';
	import AuthSplitLayout from '$lib/components/features/auth/AuthSplitLayout.svelte';
	import { CaretRight, CircleNotch, WarningCircle } from 'phosphor-svelte';
	import { setupSchema } from '$lib/schemas';

	let name = $state('');
	let email = $state('');
	let password = $state('');
	let confirmPassword = $state('');
	let validationError = $state<string | null>(null);
	let isSubmitting = $state(false);

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		validationError = null;

		const result = setupSchema.safeParse({
			name,
			email,
			password,
			confirmPassword
		});

		if (!result.success) {
			validationError = result.error.issues[0]?.message || 'Please check your inputs.';
			return;
		}

		isSubmitting = true;
		try {
			await authStore.setup({
				name: result.data.name,
				email: result.data.email,
				password: result.data.password
			});
			await goto('/', { replace: true });
		} catch (err: unknown) {
			const message = err instanceof Error ? err.message : '';
			validationError = message || 'Setup failed. Please check your details and try again.';
		} finally {
			isSubmitting = false;
		}
	}
</script>

<svelte:head>
	<title>Administrator Setup — GOPOD</title>
</svelte:head>

<AuthSplitLayout
	title="Create administrator account"
	subtitle="Run first-time setup to initialize your GOPOD control plane."
>
	{#if validationError}
		<Banner variant="error" size="sm" class="mb-4">
			{#snippet icon()}
				<WarningCircle size={16} weight="fill" class="shrink-0" />
			{/snippet}
			<span>{validationError}</span>
		</Banner>
	{/if}

	<form onsubmit={handleSubmit} class="flex flex-col gap-4">
		<Input
			id="setup-name"
			type="text"
			label="Name"
			bind:value={name}
			placeholder="Administrator"
			required
			autocomplete="name"
			class="w-full text-sm"
		/>

		<Input
			id="setup-email"
			type="email"
			label="Email"
			bind:value={email}
			placeholder="you@example.com"
			required
			autocomplete="email"
			class="w-full text-sm"
		/>

		<PasswordInput
			id="setup-password"
			label="Password"
			description="At least 8 characters."
			bind:value={password}
			required
			autocomplete="new-password"
			class="w-full text-sm"
		/>

		<PasswordInput
			id="setup-confirm-password"
			label="Confirm password"
			bind:value={confirmPassword}
			required
			autocomplete="new-password"
			class="w-full text-sm"
		/>

		<Button
			variant="primary"
			type="submit"
			disabled={isSubmitting}
			class="mt-1.5 w-full justify-center text-sm"
		>
			{#if isSubmitting}
				<CircleNotch size={16} class="animate-spin" />
				<span>Creating account…</span>
			{:else}
				<span>Create administrator account</span>
				<CaretRight size={14} weight="bold" />
			{/if}
		</Button>
	</form>

	{#snippet belowCard()}
		<p class="m-0 leading-relaxed">
			Setup runs once. Additional users can be invited from Access Control.
		</p>
	{/snippet}
</AuthSplitLayout>
