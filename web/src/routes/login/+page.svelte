<script lang="ts">
	import { goto } from '$app/navigation';
	import { authStore } from '$lib/stores/auth.svelte';
	import { Input, Banner } from 'kumo-svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import { PasswordInput } from '$lib/components/ui';
	import AuthSplitLayout from '$lib/components/features/auth/AuthSplitLayout.svelte';
	import { CaretRight, CircleNotch, WarningCircle } from 'phosphor-svelte';
	import { loginSchema } from '$lib/schemas';

	let email = $state('');
	let password = $state('');
	let mfaToken = $state<string | null>(null);
	let mfaCode = $state('');
	let validationError = $state<string | null>(null);
	let isSubmitting = $state(false);

	function backToCredentials() {
		mfaToken = null;
		mfaCode = '';
		validationError = null;
	}

	async function handleMfaSubmit() {
		if (!mfaToken) return;
		if (!mfaCode.trim()) {
			validationError = 'Enter your 6-digit authenticator code or a recovery code.';
			return;
		}
		isSubmitting = true;
		try {
			await authStore.verifyLoginMfa(mfaToken, mfaCode.trim());
			await goto('/', { replace: true });
		} catch (err: unknown) {
			const message = err instanceof Error ? err.message : '';
			validationError = message || 'Invalid verification code.';
		} finally {
			isSubmitting = false;
		}
	}

	async function handleLogin() {
		const result = loginSchema.safeParse({ email, password });
		if (!result.success) {
			validationError = result.error.issues[0]?.message || 'Please check your inputs.';
			return;
		}

		isSubmitting = true;
		try {
			const res = await authStore.login(result.data);
			if (res.mfaRequired && res.mfaToken) {
				mfaToken = res.mfaToken;
				mfaCode = '';
				return;
			}
			await goto('/', { replace: true });
		} catch (err: unknown) {
			const message = err instanceof Error ? err.message : '';
			validationError = message || 'Invalid email or password.';
		} finally {
			isSubmitting = false;
		}
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		validationError = null;
		if (mfaToken) {
			await handleMfaSubmit();
		} else {
			await handleLogin();
		}
	}
</script>

<svelte:head>
	<title>Sign In — GOPOD</title>
</svelte:head>

<AuthSplitLayout
	title={mfaToken ? 'Two-factor verification' : 'Sign in'}
	subtitle={mfaToken
		? 'Enter the 6-digit code from your authenticator app or a single-use recovery code.'
		: 'Access your control plane and running stacks.'}
>
	{#if validationError}
		<Banner variant="error" size="sm" class="mb-4">
			{#snippet icon()}
				<WarningCircle size={16} weight="fill" class="shrink-0" />
			{/snippet}
			{validationError}
		</Banner>
	{/if}

	<form onsubmit={handleSubmit} class="flex flex-col gap-4">
		{#if mfaToken}
			<Input
				id="login-mfa-code"
				type="text"
				label="Verification or recovery code"
				bind:value={mfaCode}
				placeholder="123456 or XXXX-XXXX"
				required
				autocomplete="one-time-code"
				class="w-full text-center text-base font-medium tracking-[0.22em] tabular-nums"
			/>

			<Button
				variant="primary"
				type="submit"
				disabled={isSubmitting}
				class="mt-1.5 w-full justify-center text-sm"
			>
				{#if isSubmitting}
					<CircleNotch size={16} class="animate-spin" />
					<span>Verifying…</span>
				{:else}
					<span>Verify and sign in</span>
				{/if}
			</Button>

			<button
				type="button"
				onclick={backToCredentials}
				class="cursor-pointer border-0 bg-transparent p-1.5 text-[12.5px] text-[var(--text-tertiary)] transition-colors hover:text-[var(--text-primary)]"
			>
				← Back to email sign-in
			</button>
		{:else}
			<Input
				id="login-email"
				type="email"
				label="Email"
				bind:value={email}
				placeholder="you@example.com"
				required
				autocomplete="username"
				class="w-full text-sm"
			/>

			<PasswordInput
				id="login-password"
				label="Password"
				bind:value={password}
				required
				autocomplete="current-password"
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
					<span>Signing in…</span>
				{:else}
					<span>Sign in</span>
					<CaretRight size={14} weight="bold" />
				{/if}
			</Button>
		{/if}
	</form>

	{#snippet belowCard()}
		{#if authStore.isInitialized === false}
			<p class="m-0">
				No administrator account yet.
				<a href="/setup" class="ml-1 font-medium text-[var(--accent-text)] hover:underline">
					Run first-time setup
				</a>
			</p>
		{/if}
	{/snippet}
</AuthSplitLayout>
