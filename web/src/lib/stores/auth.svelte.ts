// ──────────────────────────────────────────────
// GOPOD Auth Store — Reactive Authentication & Setup State
// Svelte 5 Runes ($state) implementation
// ──────────────────────────────────────────────

import {
	authApi,
	type User,
	type SetupPayload,
	type LoginPayload,
	type PermissionKey,
	type UserPermissions
} from '$lib/api/auth';
import { EMPTY_PERMISSIONS, PRESET_PERMISSIONS } from '$lib/api/auth/presets';
import { dataStore } from '$lib/stores/data.svelte';

class AuthStore {
	user = $state<User | null>(null);
	isAuthenticated = $state(false);
	isInitialized = $state<boolean | null>(null); // null until first check completes
	isLoading = $state(false);
	error = $state<string | null>(null);

	get isAdmin(): boolean {
		return this.user?.role === 'admin';
	}

	get effectivePermissions(): UserPermissions {
		if (!this.user) return { ...EMPTY_PERMISSIONS };
		if (this.user.role === 'admin') {
			return {
				...PRESET_PERMISSIONS.sysadmin,
				canRevealSecrets: true,
				canExecContainers: Boolean(this.user.permissions?.canExecContainers)
			};
		}
		return { ...EMPTY_PERMISSIONS, ...(this.user.permissions || {}) };
	}

	can(perm: PermissionKey): boolean {
		if (!this.user) return false;
		if (perm === 'canExecContainers') {
			return Boolean(this.user.permissions?.canExecContainers);
		}
		if (this.user.role === 'admin') return true;
		return Boolean(this.user.permissions?.[perm]);
	}

	async checkStatus(): Promise<{ initialized: boolean; authenticated: boolean; user?: User }> {
		this.isLoading = true;
		this.error = null;
		try {
			const status = await authApi.getStatus();
			this.isInitialized = status.initialized;
			this.isAuthenticated = status.authenticated;
			this.user = status.user || null;
			return status;
		} catch (err: any) {
			console.warn('[AuthStore] checkStatus failed:', err.message);
			// If backend unreachable or error, preserve reasonable defaults
			return { initialized: this.isInitialized ?? true, authenticated: this.isAuthenticated };
		} finally {
			this.isLoading = false;
		}
	}

	async setup(payload: SetupPayload): Promise<User> {
		this.isLoading = true;
		this.error = null;
		try {
			const res = await authApi.setup(payload);
			if (res.user) {
				this.user = res.user;
				this.isAuthenticated = true;
				this.isInitialized = true;
				return res.user;
			}
			throw new Error('Unexpected setup response');
		} catch (err: any) {
			this.error = err.message || 'Failed to complete initial administrator setup';
			throw err;
		} finally {
			this.isLoading = false;
		}
	}

	async login(
		payload: LoginPayload
	): Promise<{ mfaRequired: boolean; mfaToken?: string; user?: User }> {
		this.isLoading = true;
		this.error = null;
		try {
			const res = await authApi.login(payload);
			if (res.mfaRequired && res.mfaToken) {
				return { mfaRequired: true, mfaToken: res.mfaToken };
			}
			if (res.user) {
				this.user = res.user;
				this.isAuthenticated = true;
				return { mfaRequired: false, user: res.user };
			}
			throw new Error('Invalid login response');
		} catch (err: any) {
			this.error = err.message || 'Invalid email or password';
			throw err;
		} finally {
			this.isLoading = false;
		}
	}

	async verifyLoginMfa(
		mfaToken: string,
		code: string
	): Promise<{ user: User; usedRecovery?: boolean }> {
		this.isLoading = true;
		this.error = null;
		try {
			const res = await authApi.verifyLoginMfa(mfaToken, code);
			if (!res.user) {
				throw new Error('Invalid two-factor response');
			}
			this.user = res.user;
			this.isAuthenticated = true;
			return { user: res.user, usedRecovery: res.usedRecovery };
		} catch (err: any) {
			this.error = err.message || 'Invalid verification code';
			throw err;
		} finally {
			this.isLoading = false;
		}
	}

	async logout(): Promise<void> {
		this.isLoading = true;
		try {
			await authApi.logout();
		} catch (err) {
			console.warn('[AuthStore] logout request failed:', err);
		} finally {
			// Stop store-owned background work (deploy pollers) with the session.
			dataStore.cleanup();
			if (typeof window !== 'undefined') {
				localStorage.removeItem('gopod_token');
			}
			this.user = null;
			this.isAuthenticated = false;
			this.isLoading = false;
		}
	}

	// sessionExpired tears down local session state after the API reported a
	// 401 on a protected route. It deliberately does NOT call the backend
	// logout endpoint: the session is already dead, another round-trip would
	// just 401 again. Clearing isAuthenticated flips the layout routeGuard,
	// which redirects to /login and unmounts the data-hungry views.
	sessionExpired(): void {
		// Stop store-owned background work (deploy pollers, streams) first so
		// no queued tick fires another 401 after the state reset.
		dataStore.cleanup();
		if (typeof window !== 'undefined') {
			localStorage.removeItem('gopod_token');
		}
		this.user = null;
		this.isAuthenticated = false;
	}

	clearError() {
		this.error = null;
	}
}

export const authStore = new AuthStore();
export default authStore;
