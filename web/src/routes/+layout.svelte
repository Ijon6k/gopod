<script lang="ts">
	import '../app.css';
	import { onMount } from 'svelte';
	import { AppShell } from '$lib/components/layout';
	import { dataStore } from '$lib/stores/data.svelte';
	import { authStore } from '$lib/stores/auth.svelte';
	import { api } from '$lib/api';
	import { setUnauthorizedHandler } from '$lib/api/client';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';

	let { children } = $props();
	let initialCheckDone = $state(false);

	// Session-expiry wiring: the API client funnels the first 401 of a dead
	// session here (single-flight, auth routes exempted). Clearing the flag is
	// enough — the routeGuard effect below redirects to /login.
	setUnauthorizedHandler(() => {
		authStore.sessionExpired();
	});

	function routeGuard(initialized: boolean | null, authenticated: boolean, pathname: string) {
		if (initialized === null) return;

		// Case 1: Fresh installation / no users exist -> redirect to /setup
		if (!initialized) {
			if (pathname !== '/setup') {
				goto('/setup', { replace: true });
			}
			return;
		}

		// Case 2: Cluster initialized but user is not authenticated
		if (!authenticated) {
			if (pathname !== '/login' && !pathname.startsWith('/invite/')) {
				goto('/login', { replace: true });
			}
			return;
		}

		// Case 3: Fully authenticated user trying to access /login or /setup
		if (pathname === '/login' || pathname === '/setup') {
			goto('/', { replace: true });
			return;
		}

		// Case 4: Enforce route visibility matching backend RBAC guards
		if (!authStore.isAdmin) {
			if (
				pathname.startsWith('/access') ||
				pathname.startsWith('/credentials') ||
				pathname.startsWith('/audit-log')
			) {
				goto('/', { replace: true });
				return;
			}
			if (pathname.startsWith('/runtime') && !authStore.can('canAccessRuntime')) {
				goto('/', { replace: true });
				return;
			}
			if (pathname.startsWith('/monitoring') && !authStore.can('canViewMonitoring')) {
				goto('/', { replace: true });
			}
		}
	}

	onMount(() => {
		let heartbeatTimer: ReturnType<typeof setInterval> | undefined;

		// PWA: production-only registration avoids caching dev modules while still
		// enabling installability and the offline shell from `static/sw.js`.
		if ('serviceWorker' in navigator && import.meta.env.PROD) {
			navigator.serviceWorker
				.register('/sw.js')
				.catch((err) => console.error('Service worker registration failed:', err));
		}

		(async () => {
			try {
				await authStore.checkStatus();
			} catch (e) {
				console.error('Failed to verify authentication status:', e);
			} finally {
				initialCheckDone = true;
			}

			// Check route upon mounting
			routeGuard(authStore.isInitialized, authStore.isAuthenticated, page.url.pathname);

			// Lightweight 60-second system status heartbeat, paused when tab hidden
			heartbeatTimer = setInterval(() => {
				if (
					authStore.isAuthenticated &&
					typeof document !== 'undefined' &&
					document.visibilityState === 'visible'
				) {
					api.system
						.info()
						.then((sys) => {
							if (sys) dataStore.applySystemUpdate(sys as unknown as import('$lib/types').Server);
						})
						.catch(() => {});
				}
			}, 60000);
		})();

		const handleVisibilityChange = () => {
			if (authStore.isAuthenticated && document.visibilityState === 'visible') {
				void authStore.checkStatus();
				void dataStore.fetchInitialData(15_000);
			}
		};
		document.addEventListener('visibilitychange', handleVisibilityChange);

		return () => {
			if (heartbeatTimer) clearInterval(heartbeatTimer);
			document.removeEventListener('visibilitychange', handleVisibilityChange);
		};
	});

	let lastAuthed = false;
	$effect(() => {
		if (initialCheckDone) {
			const authed = authStore.isAuthenticated;
			routeGuard(authStore.isInitialized, authed, page.url.pathname);
			// Every login transition (initial mount + post-expiry re-login) loads
			// fresh dashboard state once instead of firing back-to-back calls.
			if (authed && !lastAuthed) {
				dataStore.fetchInitialData();
			}
			lastAuthed = authed;
		}
	});
</script>

<svelte:head>
	<title>GOPOD — Infrastructure Dashboard</title>
	<meta name="description" content="Self-hosted container management dashboard powered by Podman" />
</svelte:head>

{#if !initialCheckDone && page.url.pathname !== '/login' && page.url.pathname !== '/setup' && !page.url.pathname.startsWith('/invite/')}
	<div class="flex h-screen w-screen items-center justify-center bg-[var(--bg-canvas)]">
		<div class="flex flex-col items-center gap-3">
			<div
				class="h-8 w-8 animate-spin rounded-full border-2 border-[var(--accent)] border-t-transparent"
			></div>
			<span class="font-mono text-xs text-[var(--text-tertiary)]">Verifying cluster session…</span>
		</div>
	</div>
{:else if page.url.pathname.startsWith('/invite/')}
	{@render children()}
{:else}
	<AppShell>
		{@render children()}
	</AppShell>
{/if}
