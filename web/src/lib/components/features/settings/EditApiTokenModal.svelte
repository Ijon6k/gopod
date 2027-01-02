<script lang="ts">
	import {
		Badge,
		Banner,
		Button,
		Checkbox,
		Field,
		Input,
		Modal,
		Select,
		useKumoToastManager
	} from '$lib/components/ui';
	import { CaretDown, CaretRight } from 'phosphor-svelte';
	import { tokensApi, type APIToken, type TokenPreset } from '$lib/api/tokens';
	import type { UserPermissions } from '$lib/api/auth/types';
	import {
		PERMISSION_OPTIONS,
		PRESET_META,
		PRESET_PERMISSIONS,
		presetAllowedFor,
		ROLE_PRESET_ORDER
	} from '$lib/api/auth/presets';
	import { authStore } from '$lib/stores/auth.svelte';

	interface Props {
		token: APIToken | null;
		projects: { id: string; name: string }[];
		onclose: () => void;
		onupdated: (token: APIToken) => void;
	}

	let { token, projects, onclose, onupdated }: Props = $props();

	const toast = useKumoToastManager();

	let name = $state('');
	let preset = $state<TokenPreset>('observer');
	let projectScope = $state('');
	let customOpen = $state(false);
	let perms = $state<UserPermissions>({ ...PRESET_PERMISSIONS.observer });
	let saving = $state(false);
	let errorMsg = $state('');

	const ceiling = $derived(authStore.effectivePermissions);
	const allowedPresets = $derived(ROLE_PRESET_ORDER.filter((p) => presetAllowedFor(p, ceiling)));

	$effect(() => {
		if (!token) return;
		name = token.name;
		preset = token.preset;
		projectScope = token.projectScope ?? '';
		perms = { ...token.permissions };
		customOpen = token.preset === 'custom';
		errorMsg = '';
	});

	function selectPreset(next: TokenPreset) {
		if (next === 'custom') {
			preset = 'custom';
			customOpen = true;
			return;
		}
		if (!presetAllowedFor(next, ceiling)) return;
		preset = next;
		perms = { ...PRESET_PERMISSIONS[next] };
	}

	function togglePerm(key: keyof UserPermissions, checked: boolean) {
		if (checked && !ceiling[key]) return;
		perms = { ...perms, [key]: checked };
		preset = 'custom';
	}

	async function handleSave() {
		if (!token || saving) return;
		if (!name.trim()) {
			errorMsg = 'Token name is required.';
			return;
		}
		saving = true;
		errorMsg = '';
		try {
			const updated = await tokensApi.update(token.id, {
				name: name.trim(),
				preset,
				permissions: perms,
				projectScope: projectScope.trim()
			});
			onupdated(updated);
			toast.add({
				title: 'Token updated',
				description: `Saved changes to "${updated.name}".`,
				variant: 'success'
			});
			onclose();
		} catch (e) {
			errorMsg = e instanceof Error ? e.message : 'Failed to update API token';
		} finally {
			saving = false;
		}
	}
</script>

{#if token}
	<Modal
		open={true}
		{onclose}
		title="Edit API Token"
		subtitle={`Update label, project scope, or permissions for ${token.prefix}…. Takes effect on the next request.`}
		size="md"
	>
		<div class="flex flex-col gap-4">
			{#if errorMsg}
				<Banner variant="error" size="sm"><div class="text-[13px]">{errorMsg}</div></Banner>
			{/if}

			<Field label="Token name" required>
				<Input bind:value={name} placeholder="e.g. Claude Desktop" />
			</Field>

			<Field label="Project scope">
				<Select
					label=""
					value={projectScope}
					options={[
						{ label: 'All projects', value: '' },
						...projects.map((p) => ({ label: p.name, value: p.id }))
					]}
					onValueChange={(v) => typeof v === 'string' && (projectScope = v)}
					size="sm"
				/>
			</Field>

			<div class="flex flex-col gap-2">
				<span class="text-[13px] font-medium text-[var(--text-primary)]">Permission preset</span>
				<div class="grid grid-cols-1 gap-2 sm:grid-cols-3">
					{#each ROLE_PRESET_ORDER as p (p)}
						{@const disabled = !allowedPresets.includes(p)}
						<button
							type="button"
							{disabled}
							onclick={() => selectPreset(p)}
							class="flex cursor-pointer flex-col items-start gap-1 rounded-[var(--radius-sm)] border p-2.5 text-left transition-colors {preset ===
							p
								? 'border-[var(--accent)] bg-[var(--accent-muted)]'
								: 'border-[var(--border)] bg-[var(--bg-surface)] hover:bg-[var(--bg-hover)]'} disabled:cursor-not-allowed disabled:opacity-45"
						>
							<span class="text-[13px] font-medium text-[var(--text-primary)]">
								{PRESET_META[p].label}
							</span>
							<span class="line-clamp-2 text-[11px] text-[var(--text-tertiary)]">
								{PRESET_META[p].description}
							</span>
						</button>
					{/each}
				</div>
			</div>

			<div
				class="rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-surface)]"
			>
				<button
					type="button"
					onclick={() => (customOpen = !customOpen)}
					class="flex w-full cursor-pointer items-center justify-between px-3 py-2.5 text-[13px] font-medium text-[var(--text-primary)]"
				>
					<span class="flex items-center gap-1.5">
						{#if customOpen}
							<CaretDown size={14} />
						{:else}
							<CaretRight size={14} />
						{/if}
						Customize permissions
					</span>
					<Badge variant="neutral" class="text-[11px]">
						{PERMISSION_OPTIONS.filter((o) => perms[o.key]).length} / {PERMISSION_OPTIONS.length}
					</Badge>
				</button>
				{#if customOpen}
					<div class="grid grid-cols-1 gap-2 border-t border-[var(--border)] p-3 sm:grid-cols-2">
						{#each PERMISSION_OPTIONS as opt (opt.key)}
							{@const outOfCeiling = !ceiling[opt.key]}
							<label
								class="flex cursor-pointer items-start gap-2 rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-panel)] p-2 text-xs select-none {outOfCeiling
									? 'cursor-not-allowed opacity-50'
									: ''}"
							>
								<Checkbox
									checked={Boolean(perms[opt.key])}
									disabled={outOfCeiling}
									onCheckedChange={(checked) => togglePerm(opt.key, Boolean(checked))}
								/>
								<span class="flex flex-col">
									<span class="font-medium text-[var(--text-primary)]">{opt.label}</span>
									<span class="text-[11px] text-[var(--text-tertiary)]">{opt.hint}</span>
								</span>
							</label>
						{/each}
					</div>
				{/if}
			</div>
		</div>

		{#snippet footer()}
			<Button variant="ghost" size="sm" {onclose} onclick={onclose}>Cancel</Button>
			<Button variant="primary" size="sm" disabled={saving || !name.trim()} onclick={handleSave}>
				{saving ? 'Saving…' : 'Save changes'}
			</Button>
		{/snippet}
	</Modal>
{/if}
