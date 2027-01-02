<script lang="ts">
	import { api } from '$lib/api';
	import type { EnvVar } from '$lib/api/services/types';
	import { Badge, Button, Checkbox, Input, LayerCard } from '$lib/components/ui';
	import CodeEditor from '$lib/components/ui/CodeEditor.svelte';
	import { useKumoToastManager } from 'kumo-svelte';
	import { errorToastOptions } from '$lib/utils/toast';
	import { CircleNotch, FloppyDisk, Lock, Plus, Trash } from 'phosphor-svelte';

	interface Props {
		projectId: string;
	}

	let { projectId }: Props = $props();
	const toast = useKumoToastManager();

	const ENV_SECRET_MASK = '••••••';

	let mode = $state<'kv' | 'raw'>('kv');
	let vars = $state<EnvVar[]>([]);
	let rawText = $state('');
	let isLoading = $state(true);
	let isSaving = $state(false);
	let loadedProjectId = '';

	function varsToRaw(list: EnvVar[]): string {
		return list
			.filter((v) => v.key.trim() !== '')
			.map((v) => `${v.key.trim()}=${v.value ?? ''}`)
			.join('\n');
	}

	function looksSecret(key: string): boolean {
		const upper = key.toUpperCase();
		return [
			'SECRET',
			'PASSWORD',
			'PASSWD',
			'TOKEN',
			'API_KEY',
			'APIKEY',
			'PRIVATE_KEY',
			'ACCESS_KEY',
			'AUTH',
			'CREDENTIAL',
			'DSN',
			'DATABASE_URL'
		].some((tok) => upper.includes(tok));
	}

	function parseRaw(text: string): EnvVar[] {
		const existingSecret = new Map(vars.map((v) => [v.key.trim(), v.secret]));
		const out: EnvVar[] = [];
		const idx = new Map<string, number>();
		for (const line of text.replace(/\r\n/g, '\n').split('\n')) {
			const trimmed = line.trim();
			if (!trimmed || trimmed.startsWith('#')) continue;
			const clean = trimmed.startsWith('export ') ? trimmed.slice(7).trim() : trimmed;
			const eq = clean.indexOf('=');
			if (eq <= 0) continue;
			const key = clean.slice(0, eq).trim();
			let value = clean.slice(eq + 1).trim();
			if (
				value.length >= 2 &&
				((value.startsWith('"') && value.endsWith('"')) ||
					(value.startsWith("'") && value.endsWith("'")))
			) {
				value = value.slice(1, -1);
			}
			const secret = existingSecret.get(key) ?? looksSecret(key);
			const entry: EnvVar = { key, value, secret };
			const existingPos = idx.get(key);
			if (existingPos !== undefined) {
				out[existingPos] = entry;
			} else {
				idx.set(key, out.length);
				out.push(entry);
			}
		}
		return out;
	}

	async function loadEnv(id: string) {
		isLoading = true;
		try {
			const data = await api.projects.getEnv(id);
			vars = data.envVars ?? [];
			rawText = data.envRaw || varsToRaw(vars);
		} catch (err: unknown) {
			toast.add(
				errorToastOptions(
					'Failed to load shared environment',
					err instanceof Error ? err.message : undefined
				)
			);
		} finally {
			isLoading = false;
		}
	}

	$effect(() => {
		if (!projectId || projectId === loadedProjectId) return;
		loadedProjectId = projectId;
		void loadEnv(projectId);
	});

	function switchMode(next: 'kv' | 'raw') {
		if (next === mode) return;
		if (next === 'raw') {
			rawText = varsToRaw(vars);
		} else {
			vars = parseRaw(rawText);
		}
		mode = next;
	}

	function addRow() {
		vars = [...vars, { key: '', value: '', secret: false }];
	}

	function removeRow(index: number) {
		vars = vars.filter((_, i) => i !== index);
	}

	async function handleSave() {
		if (isSaving) return;
		isSaving = true;
		try {
			const payloadVars =
				mode === 'raw' ? parseRaw(rawText) : vars.filter((v) => v.key.trim() !== '');
			const payloadRaw = mode === 'raw' ? rawText : varsToRaw(payloadVars);
			const saved = await api.projects.updateEnv(projectId, {
				envVars: payloadVars,
				envRaw: payloadRaw
			});
			vars = saved.envVars ?? [];
			rawText = saved.envRaw || varsToRaw(vars);
			toast.add({
				title: 'Shared environment saved',
				description: 'Variables will apply on the next service deployment.',
				variant: 'success'
			});
		} catch (err: unknown) {
			toast.add(
				errorToastOptions(
					'Failed to save shared environment',
					err instanceof Error ? err.message : undefined
				)
			);
		} finally {
			isSaving = false;
		}
	}
</script>

<LayerCard class="flex flex-col gap-4 p-5">
	<div
		class="flex flex-wrap items-start justify-between gap-3 border-b border-[var(--border-subtle)] pb-3"
	>
		<div class="flex flex-col gap-1">
			<div class="flex items-center gap-2">
				<h3 class="m-0 text-sm font-semibold text-[var(--text-primary)]">
					Shared environment variables
				</h3>
				<Badge variant="neutral">{vars.filter((v) => v.key.trim()).length} keys</Badge>
			</div>
			<p class="m-0 text-xs text-[var(--text-secondary)]">
				Inherited by every service in this project at deploy time. Service-level variables with the
				same key override these values.
			</p>
		</div>

		<div class="flex items-center gap-2">
			<div
				class="inline-flex rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-surface)] p-0.5"
			>
				<button
					type="button"
					class="cursor-pointer rounded-[var(--radius-xs)] px-2.5 py-1 text-xs font-medium {mode ===
					'kv'
						? 'bg-[var(--bg-elevated)] text-[var(--text-primary)]'
						: 'text-[var(--text-tertiary)] hover:text-[var(--text-primary)]'}"
					onclick={() => switchMode('kv')}
				>
					Key-Value
				</button>
				<button
					type="button"
					class="cursor-pointer rounded-[var(--radius-xs)] px-2.5 py-1 text-xs font-medium {mode ===
					'raw'
						? 'bg-[var(--bg-elevated)] text-[var(--text-primary)]'
						: 'text-[var(--text-tertiary)] hover:text-[var(--text-primary)]'}"
					onclick={() => switchMode('raw')}
				>
					Bulk .env
				</button>
			</div>
		</div>
	</div>

	{#if isLoading}
		<div class="flex items-center gap-2 py-8 text-xs text-[var(--text-tertiary)]">
			<CircleNotch size={14} class="animate-spin" /> Loading shared variables...
		</div>
	{:else if mode === 'raw'}
		<div class="flex flex-col gap-2">
			<CodeEditor
				bind:value={rawText}
				language="env"
				placeholder="# Shared project variables (KEY=value)&#10;LOG_LEVEL=info&#10;TZ=UTC"
				height="220px"
			/>
			<span class="text-[11px] text-[var(--text-tertiary)]">
				Secret keys keep their stored values when left as <code>{ENV_SECRET_MASK}</code>.
			</span>
		</div>
	{:else}
		<div class="flex flex-col gap-2.5">
			{#if vars.length === 0}
				<div
					class="rounded-[var(--radius-sm)] border border-dashed border-[var(--border)] px-4 py-6 text-center text-xs text-[var(--text-tertiary)]"
				>
					No shared environment variables yet. Add a key or switch to Bulk .env to paste multiple
					variables.
				</div>
			{:else}
				{#each vars as entry, idx (idx)}
					<div class="grid grid-cols-1 items-center gap-2 sm:grid-cols-[1fr_1.4fr_auto_auto]">
						<Input
							bind:value={entry.key}
							placeholder="KEY_NAME"
							aria-label="Variable key"
							class="font-mono text-xs"
						/>
						<Input
							bind:value={entry.value}
							type={entry.secret ? 'password' : 'text'}
							placeholder={entry.secret ? ENV_SECRET_MASK : 'value'}
							aria-label="Variable value"
							class="font-mono text-xs"
						/>
						<label
							class="flex cursor-pointer items-center gap-1.5 px-1 text-xs text-[var(--text-secondary)]"
						>
							<Checkbox bind:checked={entry.secret} />
							<Lock size={12} />
							<span>Secret</span>
						</label>
						<button
							type="button"
							onclick={() => removeRow(idx)}
							class="flex h-7 w-7 cursor-pointer items-center justify-center rounded p-1.5 text-[var(--text-tertiary)] hover:text-[var(--status-red)]"
							title="Remove variable"
							aria-label="Remove variable {entry.key || idx + 1}"
						>
							<Trash size={14} />
						</button>
					</div>
				{/each}
			{/if}

			<div>
				<Button variant="secondary" size="sm" onclick={addRow}>
					<Plus size={13} /> Add variable
				</Button>
			</div>
		</div>
	{/if}

	<div class="flex justify-end border-t border-[var(--border-subtle)] pt-3">
		<Button variant="primary" size="sm" disabled={isSaving || isLoading} onclick={handleSave}>
			{#if isSaving}
				<CircleNotch size={13} class="animate-spin" /> Saving...
			{:else}
				<FloppyDisk size={13} /> Save shared variables
			{/if}
		</Button>
	</div>
</LayerCard>
