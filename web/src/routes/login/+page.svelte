<script lang="ts">
	import { goto } from '$app/navigation';
	import { authStore } from '$lib/stores/auth.svelte';
	import { LayerCard, Input, Banner } from 'kumo-svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import { PasswordInput } from '$lib/components/ui';
	import { CircleNotch, WarningCircle } from 'phosphor-svelte';

	import { loginSchema } from '$lib/schemas';

	let email = $state('');
	let password = $state('');
	let mfaToken = $state<string | null>(null);
	let mfaCode = $state('');
	let validationError = $state<string | null>(null);
	let isSubmitting = $state(false);

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		validationError = null;

		if (mfaToken) {
			if (!mfaCode.trim()) {
				validationError = 'Enter your 6-digit authenticator code or a recovery code.';
				return;
			}
			isSubmitting = true;
			try {
				await authStore.verifyLoginMfa(mfaToken, mfaCode.trim());
				await goto('/', { replace: true });
			} catch (err: any) {
				validationError = err.message || 'Invalid verification code.';
			} finally {
				isSubmitting = false;
			}
			return;
		}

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
		} catch (err: any) {
			validationError = err.message || 'Invalid email or password.';
		} finally {
			isSubmitting = false;
		}
	}
</script>

<svelte:head>
	<title>Sign In — GOPOD</title>
</svelte:head>

<main class="mx-auto flex w-full max-w-[400px] flex-col items-center py-20">
	<!-- Brand -->
	<div class="mb-8 flex items-center gap-3">
		<img
			src="/logo-96.webp"
			alt="GOPOD logo"
			width="36"
			height="36"
			draggable="false"
			class="h-9 w-9 rounded-lg select-none"
		/>
		<span class="font-mono text-lg font-semibold text-[var(--text-primary)]">GOPOD</span>
	</div>

	<LayerCard class="w-full p-6">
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
				<div class="flex flex-col gap-1">
					<h1 class="m-0 text-sm font-semibold text-[var(--text-primary)]">
						Two-factor verification
					</h1>
					<p class="m-0 text-xs text-[var(--text-secondary)]">
						Enter the 6-digit code from your authenticator app or a single-use recovery code.
					</p>
				</div>

				<Input
					id="login-mfa-code"
					type="text"
					label="Verification or recovery code"
					bind:value={mfaCode}
					placeholder="123456 or XXXX-XXXX"
					required
					autocomplete="one-time-code"
					class="w-full font-mono text-sm tracking-wider"
				/>

				<Button
					variant="primary"
					type="submit"
					disabled={isSubmitting}
					class="mt-1 w-full justify-center text-sm"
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
					onclick={() => {
						mfaToken = null;
						mfaCode = '';
						validationError = null;
					}}
					class="cursor-pointer border-0 bg-transparent p-1 text-xs text-[var(--text-tertiary)] hover:text-[var(--text-primary)]"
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
					class="mt-1 w-full justify-center text-sm"
				>
					{#if isSubmitting}
						<CircleNotch size={16} class="animate-spin" />
						<span>Signing in…</span>
					{:else}
						<span>Sign in</span>
					{/if}
				</Button>
			{/if}
		</form>
	</LayerCard>

	<!-- Initial setup link: only shown before the administrator account exists -->
	{#if authStore.isInitialized === false}
		<p class="mt-6 text-xs text-[var(--text-tertiary)]">
			No administrator account yet.
			<a href="/setup" class="ml-1 font-medium text-[var(--accent)] hover:underline">
				Run first-time setup
			</a>
		</p>
	{/if}
</main>
