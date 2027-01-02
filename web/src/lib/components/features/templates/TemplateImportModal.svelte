<script lang="ts">
	import { api } from '$lib/api';
	import { Banner, Button, Field, Input, Modal, Select, Textarea } from '$lib/components/ui';
	import { ArrowSquareOut, LinkSimple, UploadSimple } from 'phosphor-svelte';

	interface Props {
		open: boolean;
		categories: string[];
		onClose: () => void;
		onSaved: () => Promise<void>;
	}

	let { open, categories, onClose, onSaved }: Props = $props();

	let editName = $state('');
	let editDescription = $state('');
	let editCategory = $state('Other');
	let editCompose = $state('');
	let editEnvJSON = $state('[]');
	let editOrigin = $state('');
	let editIconUrl = $state('');
	let editURL = $state('');
	let importingURL = $state(false);
	let editError = $state<string | null>(null);
	let importNotice = $state<string | null>(null);
	let saving = $state(false);

	let categoryOptions = $derived(
		categories.filter((c) => c !== 'All').map((c) => ({ label: c, value: c }))
	);

	function extractError(err: unknown, fallback: string): string {
		if (err && typeof err === 'object') {
			const e = err as { response?: { data?: unknown }; message?: string };
			const data = e.response?.data;
			if (typeof data === 'string' && data.trim()) return data.trim();
			if (data && typeof data === 'object' && 'error' in data) {
				const msg = (data as { error?: unknown }).error;
				if (typeof msg === 'string' && msg.trim()) return msg.trim();
			}
			if (typeof e.message === 'string' && e.message.trim()) return e.message.trim();
		}
		return fallback;
	}

	function parseTemplateFile(text: string, filename: string) {
		if (
			filename.endsWith('.json') ||
			text.trimStart().startsWith('{') ||
			text.trimStart().startsWith('[')
		) {
			try {
				const parsed = JSON.parse(text);
				const item = Array.isArray(parsed)
					? parsed[0]
					: Array.isArray(parsed?.templates)
						? parsed.templates[0]
						: parsed;
				if (!item) throw new Error('No template in file');
				editName = item.name || item.title || editName;
				editDescription = item.description || editDescription;
				editCategory = item.category || editCategory;
				editCompose = item.compose || item.composeYaml || item.compose_yaml || editCompose;
				editIconUrl = item.iconUrl || item.logo || editIconUrl;
				editOrigin = item.origin || editOrigin;
				editEnvJSON = JSON.stringify(item.env || [], null, 2);
				editError = null;
			} catch {
				editError = 'Invalid template JSON file';
			}
			return;
		}
		editCompose = text;
		editError = null;
	}

	async function handleFile(e: Event) {
		const input = e.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		if (!file) return;
		if (file.size > 512 * 1024) {
			editError = 'File is too large (max 512 KB)';
			return;
		}
		parseTemplateFile(await file.text(), file.name.toLowerCase());
		input.value = '';
	}

	async function importFromURL() {
		if (!editURL.trim() || importingURL) return;
		importingURL = true;
		editError = null;
		importNotice = null;
		try {
			const res = await api.templates.importUrl({
				url: editURL.trim(),
				origin: editOrigin.trim() || undefined
			});
			await onSaved();
			editURL = '';
			const parts = [
				`Imported ${res.count} template${res.count === 1 ? '' : 's'} into "${res.origin || 'Imported'}".`
			];
			if (res.skipped > 0) parts.push(`${res.skipped} unsupported skipped.`);
			if (res.truncated > 0) parts.push(`${res.truncated} beyond limit not imported.`);
			importNotice = parts.join(' ');
		} catch (err) {
			editError = extractError(err, 'Failed to import template URL');
		} finally {
			importingURL = false;
		}
	}

	async function saveCustom() {
		if (saving) return;
		saving = true;
		editError = null;
		try {
			let env = [];
			try {
				env = JSON.parse(editEnvJSON || '[]');
			} catch {
				throw new Error('Environment schema must be a valid JSON array');
			}
			await api.templates.save({
				name: editName,
				description: editDescription,
				category: editCategory,
				compose: editCompose,
				env,
				iconUrl: editIconUrl,
				origin: editOrigin || 'Custom',
				tags: [],
				version: '1.0.0'
			});
			editName = '';
			editDescription = '';
			editCompose = '';
			editEnvJSON = '[]';
			editOrigin = '';
			editIconUrl = '';
			importNotice = null;
			await onSaved();
			onClose();
		} catch (err) {
			editError = extractError(err, 'Failed to save template');
		} finally {
			saving = false;
		}
	}
</script>

{#if open}
	<Modal
		open={true}
		onclose={onClose}
		title="Add or Import Template"
		subtitle="Import a public JSON collection, upload a file, or define a custom Compose blueprint."
		size="lg"
	>
		<div class="flex flex-col gap-4">
			<Banner variant="default" size="sm">
				<div class="flex flex-wrap items-center justify-between gap-2 text-[13px]">
					<span>
						Supports native GOPOD JSON (single, array, or <code>{'{templates: [...]}'}</code>) and
						Portainer v2/v3 container catalogs.
					</span>
					<a
						href="https://github.com/Ijon6k/gopod/blob/main/templates/README.md"
						target="_blank"
						rel="noopener noreferrer"
						class="inline-flex shrink-0 items-center gap-1 font-medium text-[var(--accent)] hover:underline"
					>
						Schema docs <ArrowSquareOut size={13} />
					</a>
				</div>
			</Banner>

			{#if editError}
				<Banner variant="error" size="sm"><div class="text-[13px]">{editError}</div></Banner>
			{/if}
			{#if importNotice}
				<Banner variant="default" size="sm"><div class="text-[13px]">{importNotice}</div></Banner>
			{/if}

			<div
				class="flex flex-col gap-2.5 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-surface)] p-3.5"
			>
				<span class="text-[13px] font-medium text-[var(--text-primary)]">
					Import catalog from URL
				</span>
				<div class="flex flex-wrap items-center gap-2">
					<div class="min-w-[220px] flex-1">
						<Input
							bind:value={editURL}
							placeholder="https://raw.githubusercontent.com/.../templates.json"
							aria-label="Template JSON URL"
						/>
					</div>
					<Button
						variant="secondary"
						size="sm"
						disabled={importingURL || !editURL.trim()}
						onclick={importFromURL}
					>
						<LinkSimple size={14} />
						{importingURL ? 'Importing…' : 'Import URL'}
					</Button>
				</div>
				<span class="text-xs text-[var(--text-tertiary)]">
					Public URLs only. Existing built-in and imported collections stay untouched and coexist
					under their Origin label.
				</span>
			</div>

			<div class="flex flex-wrap items-center gap-3">
				<label
					class="inline-flex min-h-[32px] cursor-pointer items-center gap-1.5 rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-surface)] px-3 text-[13px] text-[var(--text-secondary)] transition-colors hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]"
				>
					<UploadSimple size={14} /> Upload .json / .yaml
					<input
						type="file"
						accept=".json,.yaml,.yml,application/json,text/yaml"
						class="hidden"
						onchange={handleFile}
					/>
				</label>
				<span class="text-xs text-[var(--text-tertiary)]">Max 512 KB</span>
			</div>

			<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
				<Field label="Name">
					<Input bind:value={editName} placeholder="My template" />
				</Field>
				<Field label="Category">
					<Select
						label=""
						value={editCategory}
						options={categoryOptions}
						onValueChange={(v) => typeof v === 'string' && (editCategory = v)}
						size="sm"
					/>
				</Field>
			</div>

			<Field label="Description">
				<Input bind:value={editDescription} placeholder="Short summary shown on the catalog card" />
			</Field>

			<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
				<Field label="Origin / collection">
					<Input bind:value={editOrigin} placeholder="My Templates" />
				</Field>
				<Field label="Icon URL (optional)">
					<Input bind:value={editIconUrl} placeholder="https://... or /template-icons/app.png" />
				</Field>
			</div>

			<Field label="Compose YAML">
				<Textarea
					bind:value={editCompose}
					rows={8}
					class="font-mono text-xs"
					placeholder="services:&#10;  app:&#10;    image: nginx:alpine"
				/>
			</Field>

			<Field label="Environment schema (JSON array)">
				<Textarea bind:value={editEnvJSON} rows={4} class="font-mono text-xs" />
			</Field>
		</div>

		{#snippet footer()}
			<Button variant="ghost" size="sm" onclick={onClose}>Cancel</Button>
			<Button
				variant="primary"
				size="sm"
				disabled={saving || !editName.trim() || !editCompose.trim()}
				onclick={saveCustom}
			>
				{saving ? 'Saving…' : 'Save template'}
			</Button>
		{/snippet}
	</Modal>
{/if}
