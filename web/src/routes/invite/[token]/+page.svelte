<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { authApi } from '$lib/api/auth/api';
	import type { InvitationPreview } from '$lib/api/auth/types';
	import { authStore } from '$lib/stores/auth.svelte';
	import { Badge, Banner, Button, Field, Input, PasswordInput } from '$lib/components/ui';
	import { SpinnerGap, UserPlus } from 'phosphor-svelte';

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

<div class="flex min-h-screen w-full items-center justify-center bg-[var(--bg-canvas)] p-4">
	<div
		class="w-full max-w-md rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-panel)] p-6"
	>
		<div class="mb-5 flex items-center gap-3">
			<div
				class="flex h-10 w-10 items-center justify-center rounded-lg border border-[var(--border)] bg-[var(--bg-surface)] text-[var(--accent)]"
			>
				<UserPlus size={20} />
			</div>
			<div>
				<h1 class="m-0 text-base font-semibold text-[var(--text-primary)]">Join GOPOD</h1>
				<p class="m-0 text-xs text-[var(--text-tertiary)]">
					Set up your display name and password to activate your account.
				</p>
			</div>
		</div>

		{#if loading}
			<div class="flex items-center justify-center gap-2 py-10 text-xs text-[var(--text-tertiary)]">
				<SpinnerGap size={16} class="animate-spin text-[var(--accent)]" />
				Validating invitation…
			</div>
		{:else if loadError || !preview}
			<div class="flex flex-col gap-4">
				<Banner variant="error" size="sm">
					{loadError || 'This invitation link is invalid or has been revoked.'}
				</Banner>
				<Button variant="secondary" size="sm" onclick={() => goto('/login')}>Go to sign in</Button>
			</div>
		{:else if !preview.valid}
			<div class="flex flex-col gap-4">
				<Banner variant="alert" size="sm">
					This invitation for <strong>{preview.email}</strong> has
					{preview.status === 'accepted' ? 'already been accepted.' : 'expired.'}
				</Banner>
				<Button variant="secondary" size="sm" onclick={() => goto('/login')}>Go to sign in</Button>
			</div>
		{:else}
			<form class="flex flex-col gap-4" onsubmit={handleAccept}>
				<div
					class="flex items-center justify-between rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2 text-xs"
				>
					<span class="font-medium text-[var(--text-primary)]">{preview.email}</span>
					<Badge variant={preview.role === 'admin' ? 'info' : 'neutral'}>{preview.role}</Badge>
				</div>

				<Field label="Display name" required={true}>
					<Input bind:value={name} placeholder="Alex" />
				</Field>

				<Field label="Password (min 8 characters)" required={true} error={passwordError}>
					<PasswordInput bind:value={password} size="sm" placeholder="Choose a password" />
				</Field>

				<Field label="Confirm password" required={true} error={confirmError}>
					<PasswordInput bind:value={confirmPassword} size="sm" placeholder="Repeat password" />
				</Field>

				{#if submitError}
					<Banner variant="error" size="sm">{submitError}</Banner>
				{/if}

				<Button type="submit" variant="primary" size="sm" disabled={!canSubmit}>
					{submitting ? 'Creating account…' : 'Accept & Sign In'}
				</Button>
			</form>
		{/if}
	</div>
</div>
