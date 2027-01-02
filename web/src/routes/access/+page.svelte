<script lang="ts">
	import { page } from '$app/state';
	import { PageHeader, Tabs } from '$lib/components/ui';
	import { authStore } from '$lib/stores/auth.svelte';
	import UsersPermissionsTab from '$lib/components/features/access/UsersPermissionsTab.svelte';
	import InvitationsTab from '$lib/components/features/access/InvitationsTab.svelte';
	import ActiveSessionsTab from '$lib/components/features/access/ActiveSessionsTab.svelte';

	let activeTab = $state('users');
	let usersTabRef = $state<UsersPermissionsTab | null>(null);
	let invitesTabRef = $state<InvitationsTab | null>(null);

	const tabs = [
		{ id: 'users', label: 'Users & Permissions' },
		{ id: 'invitations', label: 'Invitations' },
		{ id: 'sessions', label: 'Active Sessions' }
	];

	$effect(() => {
		const requested = page.url.searchParams.get('tab');
		if (requested && tabs.some((t) => t.id === requested)) {
			activeTab = requested;
		}
	});
</script>

<svelte:head>
	<title>Access Control — GOPOD</title>
</svelte:head>

<div class="flex w-full flex-col gap-6">
	<PageHeader
		title="Access Control & Sessions"
		subtitle="Invite teammates via single-use links, assign role presets, and manage active sessions (3-day sliding expiry)."
	/>

	{#if authStore.isAdmin}
		<Tabs {tabs} bind:active={activeTab} />
		{#if activeTab === 'users'}
			<UsersPermissionsTab bind:this={usersTabRef} onInvited={() => invitesTabRef?.refresh()} />
		{:else if activeTab === 'invitations'}
			<InvitationsTab
				bind:this={invitesTabRef}
				onInviteClick={() => {
					activeTab = 'users';
					setTimeout(() => usersTabRef?.openInvite(), 0);
				}}
			/>
		{:else}
			<ActiveSessionsTab scope="admin" />
		{/if}
	{:else}
		<ActiveSessionsTab scope="self" />
	{/if}
</div>
