<script lang="ts">
	import { goto } from '$app/navigation';
	import { api } from '$lib/api';
	import { dataStore } from '$lib/data';
	import type { Service } from '$lib/types';
	import { Button, Checkbox, Field, Input, Modal, Select } from '$lib/components/ui';
	import { useKumoToastManager } from 'kumo-svelte';
	import { errorToastOptions } from '$lib/utils/toast';
	import { CircleNotch, Copy } from 'phosphor-svelte';

	interface Props {
		open: boolean;
		service: Service;
		onclose: () => void;
	}

	let { open, service, onclose }: Props = $props();
	const toast = useKumoToastManager();

	let newName = $state('');
	let targetProjectId = $state('');
	let copyEnv = $state(true);
	let isCloning = $state(false);
	let errorMsg = $state('');

	const projectOptions = $derived(dataStore.projects.map((p) => ({ label: p.name, value: p.id })));

	$effect(() => {
		if (open) {
			newName = `${service.name}-copy`;
			targetProjectId = service.projectId;
			copyEnv = true;
			errorMsg = '';
		}
	});

	async function handleClone() {
		const trimmed = newName.trim();
		if (!trimmed) {
			errorMsg = 'Service name is required.';
			return;
		}
		if (isCloning) return;
		isCloning = true;
		errorMsg = '';
		try {
			const cloned = await api.services.clone(service.id, {
				name: trimmed,
				targetProjectId: targetProjectId || service.projectId,
				copyEnv
			});
			await dataStore.fetchInitialData(0).catch(() => null);
			toast.add({
				title: 'Service duplicated',
				description: `Created stopped clone "${cloned.name}".`,
				variant: 'success'
			});
			onclose();
			goto(`/projects/${cloned.projectId}/services/${cloned.id}`);
		} catch (err: unknown) {
			const msg = err instanceof Error ? err.message : 'Failed to duplicate service';
			errorMsg = msg;
			toast.add(errorToastOptions('Clone failed', msg));
		} finally {
			isCloning = false;
		}
	}
</script>

<Modal
	{open}
	{onclose}
	title="Duplicate service"
	subtitle={`Clone "${service.name}" into a new stopped service`}
	icon={Copy}
	size="sm"
>
	<div class="flex flex-col gap-4">
		<Field label="New service name" required>
			<Input
				id="clone-service-name"
				bind:value={newName}
				placeholder="service-copy"
				disabled={isCloning}
			/>
		</Field>

		<Field label="Target project" description="Choose where the cloned service will live">
			<Select bind:value={targetProjectId} items={projectOptions} disabled={isCloning} />
		</Field>

		<label
			class="flex cursor-pointer items-start gap-2.5 rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-surface)] p-3 select-none"
		>
			<Checkbox bind:checked={copyEnv} id="clone-copy-env" class="mt-0.5" disabled={isCloning} />
			<span class="flex flex-col gap-0.5">
				<span class="text-xs font-medium text-[var(--text-primary)]">
					Copy environment variables
				</span>
				<span class="text-[11px] text-[var(--text-tertiary)]">
					Includes encrypted secret values. Domains and runtime IDs are never copied.
				</span>
			</span>
		</label>

		{#if errorMsg}
			<div
				class="rounded-[var(--radius-sm)] border border-[var(--status-red)]/30 bg-[var(--status-red-muted)] p-2.5 text-xs text-[var(--status-red)]"
			>
				{errorMsg}
			</div>
		{/if}
	</div>

	{#snippet footer()}
		<Button variant="secondary" size="sm" disabled={isCloning} onclick={onclose}>Cancel</Button>
		<Button
			variant="primary"
			size="sm"
			disabled={isCloning || !newName.trim()}
			onclick={handleClone}
		>
			{#if isCloning}
				<CircleNotch size={13} class="animate-spin" /> Duplicating...
			{:else}
				<Copy size={13} /> Duplicate service
			{/if}
		</Button>
	{/snippet}
</Modal>
