<script lang="ts">
	import { goto } from '$app/navigation';
	import { authStore } from '$lib/stores/auth.svelte';
	import { Input, Banner } from 'kumo-svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import { CopyButton, PasswordInput } from '$lib/components/ui';
	import AuthSplitLayout from '$lib/components/features/auth/AuthSplitLayout.svelte';
	import { CaretRight, CircleNotch, WarningCircle } from 'phosphor-svelte';
	import { loginSchema } from '$lib/schemas';

	const RESET_CMD_CONTAINER = 'podman exec -it gopod gopod reset-password --email you@example.com';
	const RESET_CMD_DIRECT = 'gopod reset-password --email you@example.com';

	let email = $state('');
	let password = $state('');
	let mfaToken = $state<string | null>(null);
	let mfaCode = $state('');
	let showRecovery = $state(false);
	let validationError = $state<string | null>(null);
	let isSubmitting = $state(false);

	function backToCredentials() {
		mfaToken = null;
		mfaCode = '';
		showRecovery = false;
		validationError = null;
	}

	function openRecovery() {
		validationError = null;
		showRecovery = true;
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

	let cardTitle = $derived(
		showRecovery ? 'Reset your password' : mfaToken ? 'Two-factor verification' : 'Sign in'
	);

	let cardSubtitle = $derived(
		showRecovery
			? 'Passwords are stored locally and recovered through an administrator or the host CLI.'
			: mfaToken
				? 'Enter the 6-digit code from your authenticator app or a single-use recovery code.'
				: 'Access your control plane and running stacks.'
	);
</script>

<svelte:head>
	<title>{showRecovery ? 'Password Recovery' : 'Sign In'} — GOPOD</title>
</svelte:head>

<AuthSplitLayout title={cardTitle} subtitle={cardSubtitle}>
	{#if showRecovery}
		<div class="flex flex-col gap-5 text-[13px] leading-relaxed text-[var(--text-secondary)]">
			<div class="flex flex-col gap-1.5">
				<h3 class="m-0 text-[13px] font-semibold text-[var(--text-primary)]">Team member</h3>
				<p class="m-0 text-[var(--text-tertiary)]">
					Ask an instance administrator to reset your password in Access Control → Users.
				</p>
			</div>

			<div class="h-px bg-[var(--border-subtle)]"></div>

			<div class="flex flex-col gap-2.5">
				<h3 class="m-0 text-[13px] font-semibold text-[var(--text-primary)]">Administrator</h3>
				<p class="m-0 text-[var(--text-tertiary)]">
					Run this command on your host server (or inside the GOPOD container) and follow the
					interactive prompt:
				</p>

				<div
					class="flex items-center gap-2 rounded-lg border border-[var(--border)] bg-[var(--bg-canvas)] px-3 py-2"
				>
					<code
						class="min-w-0 flex-1 overflow-x-auto font-mono text-[12px] text-[var(--text-primary)]"
					>
						{RESET_CMD_CONTAINER}
					</code>
					<CopyButton text={RESET_CMD_CONTAINER} variant="icon" title="Copy command" />
				</div>

				<p class="m-0 text-[12px] text-[var(--text-muted)]">
					Direct binary alternative:
					<code class="ml-1 font-mono text-[11.5px] text-[var(--text-secondary)]">
						{RESET_CMD_DIRECT}
					</code>
				</p>

				<p class="m-0 text-[12px] text-[var(--text-tertiary)]">
					Resetting a password immediately revokes all existing sessions for that account.
				</p>
			</div>

			<button
				type="button"
				onclick={backToCredentials}
				class="mt-1 cursor-pointer self-center border-0 bg-transparent p-1.5 text-[12.5px] font-medium text-[var(--text-tertiary)] transition-colors hover:text-[var(--text-primary)]"
			>
				← Back to sign in
			</button>
		</div>
	{:else}
		{#if validationError}
			<Banner variant="error" size="sm" class="mb-4">
				{#snippet icon()}
					<WarningCircle size={16} weight="fill" class="shrink-0" />
				{/snippet}
				<span>{validationError}</span>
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

				<div class="flex flex-col gap-1.5">
					<PasswordInput
						id="login-password"
						label="Password"
						bind:value={password}
						required
						autocomplete="current-password"
						class="w-full text-sm"
					/>
					<div class="flex justify-end">
						<button
							type="button"
							onclick={openRecovery}
							class="cursor-pointer border-0 bg-transparent p-0 text-[12px] font-medium text-[var(--accent-text)] transition-colors hover:text-[var(--accent-text-hover)] hover:underline"
						>
							Forgot password?
						</button>
					</div>
				</div>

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
						<CaretRight size={14} weight="bold" />
					{/if}
				</Button>
			{/if}
		</form>
	{/if}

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
