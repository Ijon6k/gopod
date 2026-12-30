<script lang="ts">
	import type { Service } from '$lib/types';
	import { Button, CopyButton, Modal } from '$lib/components/ui';
	import { api } from '$lib/api';
	import { Globe, ArrowClockwise } from 'phosphor-svelte';

	interface Props {
		service: Service;
		open: boolean;
		onclose: () => void;
	}

	let { service, open = $bindable(false), onclose }: Props = $props();

	// The webhook token is not part of service payloads anymore; it is fetched
	// (and rotated) through the dedicated endpoints.
	let webhookToken = $state('');
	let hasWebhook = $state(false);
	let tokenError = $state<string | null>(null);
	let isRotating = $state(false);
	let rotated = $state(false);
	let loadedFor = $state<string | null>(null);

	let webhookUrl = $derived(webhookToken ? api.services.getWebhookUrl(webhookToken) : '');

	let curlCommand = $derived(
		webhookUrl
			? `curl -X POST "${webhookUrl}" \\\n  -H "Content-Type: application/json" \\\n  -d '{"ref": "refs/heads/${service.branch || 'main'}", "commit": "HEAD"}'`
			: ''
	);

	$effect(() => {
		if (open && loadedFor !== service.id) {
			void loadToken();
		}
	});

	async function loadToken() {
		tokenError = null;
		try {
			const res = await api.services.getWebhookToken(service.id);
			webhookToken = res.webhookToken ?? '';
			hasWebhook = res.hasWebhook;
			loadedFor = service.id;
		} catch (err: any) {
			tokenError = err?.message || 'Failed to load the webhook token';
		}
	}

	async function rotateToken() {
		isRotating = true;
		tokenError = null;
		try {
			const res = await api.services.rotateWebhookToken(service.id);
			webhookToken = res.webhookToken ?? '';
			hasWebhook = res.hasWebhook;
			rotated = true;
			setTimeout(() => {
				rotated = false;
			}, 1800);
		} catch (err: any) {
			tokenError = err?.message || 'Failed to rotate the webhook token';
		} finally {
			isRotating = false;
		}
	}
</script>

{#snippet modalFooter()}
	<Button variant="secondary" size="sm" onclick={onclose}>Done</Button>
{/snippet}

<Modal
	{open}
	{onclose}
	title="Webhook deployment trigger"
	subtitle="Trigger zero-downtime rolling updates via webhook or CI/CD pipelines."
	icon={Globe}
	size="lg"
	footer={modalFooter}
>
	<div class="flex flex-col gap-4">
		<!-- Webhook Endpoint URL -->
		<div class="flex flex-col gap-1.5">
			<div class="flex items-center justify-between">
				<span class="text-xs font-medium text-kumo-subtle">Webhook URL (POST)</span>
				<Button
					variant="ghost"
					size="sm"
					onclick={rotateToken}
					disabled={isRotating || !hasWebhook}
					class="h-6 gap-1 px-2 text-xs text-kumo-subtle hover:text-kumo-default"
					title="Issue a new token; the previous URL stops working immediately"
				>
					<ArrowClockwise size={12} class={isRotating ? 'animate-spin' : ''} />
					<span>{rotated ? 'Rotated' : 'Rotate token'}</span>
				</Button>
			</div>
			<div
				class="flex items-center gap-2 rounded-lg bg-kumo-recessed p-2 font-mono text-xs text-kumo-default ring ring-kumo-hairline/60"
			>
				<span class="flex-1 truncate">
					{#if webhookUrl}
						{webhookUrl}
					{:else if tokenError}
						<span class="text-kumo-warning">{tokenError}</span>
					{:else}
						<span class="text-kumo-subtle">Loading webhook token…</span>
					{/if}
				</span>
				<CopyButton
					text={webhookUrl}
					label="Copy"
					copiedLabel="Copied"
					variant="ghost"
					size={12}
					disabled={!webhookUrl}
					class="h-6 px-2 text-xs"
				/>
			</div>
		</div>

		<!-- cURL Command Example -->
		<div class="flex flex-col gap-1.5">
			<div class="flex items-center justify-between">
				<span class="text-xs font-medium text-kumo-subtle">cURL trigger command</span>
				<CopyButton
					text={curlCommand}
					label="Copy command"
					copiedLabel="Copied"
					variant="ghost"
					size={12}
					disabled={!curlCommand}
					class="h-6 px-2 text-xs text-kumo-subtle hover:text-kumo-default"
				/>
			</div>

			<pre
				class="m-0 overflow-x-auto rounded-lg bg-[var(--bg-terminal)] p-3 font-mono text-xs leading-relaxed whitespace-pre text-[var(--code-text)] ring ring-kumo-hairline/50">{curlCommand ||
					'Available once the webhook token loads.'}</pre>
		</div>
	</div>
</Modal>
