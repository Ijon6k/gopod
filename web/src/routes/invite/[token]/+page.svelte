<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { authApi } from '$lib/api/auth/api';
	import type { InvitationPreview } from '$lib/api/auth/types';
	import { authStore } from '$lib/stores/auth.svelte';
	import { Banner, Button, Field, Input, PasswordInput } from '$lib/components/ui';
	import AuthSplitLayout from '$lib/components/features/auth/AuthSplitLayout.svelte';
	import { CaretRight, CircleNotch, WarningCircle } from 'phosphor-svelte';

	let token = $derived(page.params.token ?? '');
	let loading = $state(true);
	let preview = $state<InvitationPreview | null>(null);
	let loadError = $state('');

	let name = $state('');
	let password = $state('');
	let confirmPassword = $state('');
	let submitting = $state(false);
	let submitError = $state('');

	let passwordError = $derived(
		password.length > 0 && password.length < 8
			? 'Password must be at least 8 characters'
			: undefined
	);
	let confirmError = $derived(
		confirmPassword.length > 0 && confirmPassword !== password
			? 'Passwords do not match'
			: undefined
	);
	let canSubmit = $derived(
		Boolean(preview?.valid) &&
			name.trim().length > 0 &&
			password.length >= 8 &&
			confirmPassword === password &&
			!submitting
	);

	$effect(() => {
		const t = token;
		if (!t) return;
		loading = true;
		loadError = '';
		authApi
			.previewInvitation(t)
			.then((res) => {
				preview = res;
			})
			.catch((err: unknown) => {
				preview = null;
				loadError = (err as { message?: string })?.message || 'Invitation link is invalid.';
			})
			.finally(() => {
				loading = false;
			});
	});

	async function handleAccept(ev: SubmitEvent) {
		ev.preventDefault();
		if (!canSubmit) return;
		submitting = true;
		submitError = '';
		try {
			await authApi.acceptInvitation(token, {
				name: name.trim(),
				password
			});
			await authStore.checkStatus();
			await goto('/');
		} catch (err: unknown) {
			submitError =
				(err as { message?: string })?.message || 'Could not accept invitation. Please retry.';
		} finally {
			submitting = false;
		}
	}
</script>

<svelte:head>
	<title>Accept Invitation — GOPOD</title>
</svelte:head>

<AuthSplitLayout
	title="Join GOPOD"
	subtitle="Set up your display name and password to activate your account."
>
	{#if loading}
		<div
			class="flex items-center justify-center gap-2 py-10 text-[13px] text-[var(--text-tertiary)]"
		>
			<CircleNotch size={16} class="animate-spin text-[var(--accent-text)]" />
			<span>Validating invitation…</span>
		</div>
	{:else if loadError || !preview}
		<div class="flex flex-col gap-4">
			<Banner variant="error" size="sm">
				{#snippet icon()}
					<WarningCircle size={16} weight="fill" class="shrink-0" />
				{/snippet}
				<span>{loadError || 'This invitation link is invalid or has been revoked.'}</span>
			</Banner>
			<Button
				variant="secondary"
				size="sm"
				class="w-full justify-center"
				onclick={() => goto('/login')}
			>
				Go to sign in
			</Button>
		</div>
	{:else if !preview.valid}
		<div class="flex flex-col gap-4">
			<Banner variant="alert" size="sm">
				<span>
					This invitation for <strong>{preview.email}</strong> has
					{preview.status === 'accepted' ? 'already been accepted.' : 'expired.'}
				</span>
			</Banner>
			<Button
				variant="secondary"
				size="sm"
				class="w-full justify-center"
				onclick={() => goto('/login')}
			>
				Go to sign in
			</Button>
		</div>
	{:else}
		<form class="flex flex-col gap-4" onsubmit={handleAccept}>
			<div
				class="flex items-center justify-between gap-2 rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2 text-[13px]"
			>
				<span class="min-w-0 truncate font-medium text-[var(--text-primary)]">{preview.email}</span>
				<span class="shrink-0 text-[12px] font-medium text-[var(--accent-text)] capitalize">
					{preview.role}
				</span>
			</div>

			<Field label="Display name" required={true}>
				<Input bind:value={name} placeholder="Alex" autocomplete="name" class="w-full text-sm" />
			</Field>

			<Field label="Password (min 8 characters)" required={true} error={passwordError}>
				<PasswordInput
					bind:value={password}
					placeholder="Choose a password"
					autocomplete="new-password"
					class="w-full text-sm"
				/>
			</Field>

			<Field label="Confirm password" required={true} error={confirmError}>
				<PasswordInput
					bind:value={confirmPassword}
					placeholder="Repeat password"
					autocomplete="new-password"
					class="w-full text-sm"
				/>
			</Field>

			{#if submitError}
				<Banner variant="error" size="sm">
					{#snippet icon()}
						<WarningCircle size={16} weight="fill" class="shrink-0" />
					{/snippet}
					<span>{submitError}</span>
				</Banner>
			{/if}

			<Button
				type="submit"
				variant="primary"
				disabled={!canSubmit}
				class="mt-1.5 w-full justify-center text-sm"
			>
				{#if submitting}
					<CircleNotch size={16} class="animate-spin" />
					<span>Creating account…</span>
				{:else}
					<span>Accept & sign in</span>
					<CaretRight size={14} weight="bold" />
				{/if}
			</Button>
		</form>
	{/if}

	{#snippet belowCard()}
		<p class="m-0">
			Already have an account?
			<a href="/login" class="ml-1 font-medium text-[var(--accent-text)] hover:underline">
				Sign in
			</a>
		</p>
	{/snippet}
</AuthSplitLayout>
