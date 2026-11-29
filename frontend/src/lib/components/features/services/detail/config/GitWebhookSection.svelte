<script lang="ts">
	import type { Service } from '$lib/types';
	import { api } from '$lib/api';
	import { Button, ConfirmDialog, CopyButton, Field, Input, Select } from '$lib/components/ui';
	import { Badge, LayerCard, Switch, useKumoToastManager } from 'kumo-svelte';
	import { ArrowsClockwise, CheckCircle, Warning } from 'phosphor-svelte';
	import { errorToastOptions } from '$lib/utils/toast';

	interface Props {
		service: Service;
		provider: '' | 'github' | 'gitlab' | 'gitea';
		autoDeploy: boolean;
		watchPaths: string;
		githubAppId?: string;
	}

	let {
		service,
		provider = $bindable(),
		autoDeploy = $bindable(),
		watchPaths = $bindable(),
		githubAppId = ''
	}: Props = $props();

	const toast = useKumoToastManager();

	let webhookToken = $state('');
	let hasSecret = $state(false);
	let secretError = $state(false);
	let revealedSecret = $state('');
	let loading = $state(true);
	let rotating = $state(false);
	let lastDelivery = $state<{ ts: string; action: string; message: string } | null>(null);

	let webhookUrl = $derived(webhookToken ? api.services.getWebhookUrl(webhookToken) : '');

	$effect(() => {
		const id = service.id;
		let cancelled = false;
		loading = true;
		webhookToken = '';
		hasSecret = false;
		secretError = false;
		revealedSecret = '';
		lastDelivery = null;
		api.services
			.getWebhookToken(id)
			.then((res) => {
				if (cancelled) return;
				webhookToken = res.webhookToken ?? '';
				hasSecret = res.hasWebhookSecret ?? false;
				secretError = res.webhookSecretError ?? false;
			})
			.catch((err) => {
				if (!cancelled) console.warn('Failed to fetch webhook token', err);
			})
			.finally(() => {
				if (!cancelled) loading = false;
			});

		api.engineEvents
			.list({ serviceId: id, limit: 50 })
			.then((res) => {
				if (cancelled) return;
				const event = res.items.find(
					(item) => item.action === 'webhook.received' || item.action === 'webhook.rejected'
				);
				lastDelivery = event
					? { ts: event.ts, action: event.action ?? '', message: event.message }
					: null;
			})
			.catch(() => {
				if (!cancelled) lastDelivery = null;
			});

		return () => {
			cancelled = true;
		};
	});

	let showRotateConfirm = $state(false);

	async function generateSecret() {
		if (hasSecret) {
			showRotateConfirm = true;
			return;
		}
		await performGenerateSecret();
	}

	async function performGenerateSecret() {
		showRotateConfirm = false;
		rotating = true;
		try {
			const res = await api.services.rotateWebhookSecret(service.id);
			revealedSecret = res.webhookSecret;
			hasSecret = true;
			secretError = false;
			service.hasWebhookSecret = true;
			service.webhookSecretError = false;
			toast.add({
				title: 'Signing secret generated',
				description: 'Copy it now. It will not be shown again.',
				variant: 'success'
			});
		} catch (err: any) {
			toast.add(
				errorToastOptions(
					'Could not generate secret',
					err?.message || 'The signing secret was not changed.'
				)
			);
		} finally {
			rotating = false;
		}
	}
</script>

<LayerCard class="w-full overflow-hidden p-0">
	<LayerCard.Secondary
		class="flex flex-wrap items-center justify-between gap-3 border-b border-kumo-hairline px-5 py-3.5"
	>
		<div class="flex items-center gap-2.5">
			<h3 class="m-0 text-sm font-semibold text-kumo-default">Webhook &amp; auto-deploy</h3>
			{#if githubAppId}
				<Badge variant="success" size="sm" class="gap-1">
					<CheckCircle size={12} /> GitHub App managed
				</Badge>
			{:else if secretError}
				<Badge variant="destructive" size="sm" class="gap-1">
					<Warning size={12} /> Secret unavailable
				</Badge>
			{:else if hasSecret}
				<Badge variant="success" size="sm" class="gap-1">
					<CheckCircle size={12} /> Signed
				</Badge>
			{:else}
				<Badge variant="warning" size="sm" class="gap-1">
					<Warning size={12} /> Unsigned
				</Badge>
			{/if}
		</div>

		<label class="flex cursor-pointer items-center gap-2 select-none">
			<span class="text-xs font-medium text-kumo-subtle">Auto-deploy on push</span>
			<Switch bind:checked={autoDeploy} size="sm" />
		</label>
	</LayerCard.Secondary>

	<LayerCard.Primary class="flex flex-col gap-4 p-5">
		{#if githubAppId}
			<p class="m-0 text-[13px] text-kumo-subtle">
				Push events from your connected GitHub App automatically trigger deployments for the tracked
				branch.
			</p>
		{:else}
			<div class="grid grid-cols-1 gap-4 md:grid-cols-[minmax(0,220px)_minmax(0,1fr)]">
				<Select
					label="Git provider"
					required={true}
					value={provider}
					onValueChange={(v: unknown) => {
						if (v === '' || v === 'github' || v === 'gitlab' || v === 'gitea') provider = v;
					}}
					options={[
						{ value: '', label: 'Auto-detect from headers' },
						{ value: 'github', label: 'GitHub' },
						{ value: 'gitlab', label: 'GitLab' },
						{ value: 'gitea', label: 'Gitea' }
					]}
					size="base"
				/>

				<Field label="Webhook payload URL">
					<div class="flex items-center gap-2">
						<Input
							value={webhookUrl}
							readonly
							placeholder={loading ? 'Loading webhook URL…' : 'Unavailable'}
							class="flex-1 text-[13px] text-kumo-subtle"
						/>
						{#if webhookUrl}
							<CopyButton text={webhookUrl} />
						{/if}
					</div>
				</Field>
			</div>

			<div
				class="flex flex-wrap items-center justify-between gap-3 border-t border-kumo-hairline pt-4"
			>
				<div class="flex flex-col gap-0.5">
					<span class="text-[13px] font-medium text-kumo-default">Signing secret</span>
					<span class="text-xs text-kumo-subtle">
						{secretError
							? 'Secret unreadable; rotate to restore webhook verification.'
							: hasSecret
								? 'HMAC signature is verified before deploying.'
								: 'Add a signing secret to reject unauthorized requests.'}
					</span>
				</div>
				<Button
					variant={hasSecret ? 'secondary' : 'primary'}
					size="sm"
					disabled={rotating}
					onclick={generateSecret}
					class="gap-1.5"
				>
					<ArrowsClockwise size={13} class={rotating ? 'animate-spin' : ''} />
					<span>{hasSecret ? 'Rotate secret' : 'Generate secret'}</span>
				</Button>
			</div>

			{#if revealedSecret}
				<div class="flex flex-col gap-1.5">
					<div class="flex items-center gap-2">
						<Input value={revealedSecret} readonly class="flex-1 text-[13px]" />
						<CopyButton text={revealedSecret} />
						<Button variant="ghost" size="sm" onclick={() => (revealedSecret = '')}>Dismiss</Button>
					</div>
					<span class="text-kumo-danger text-xs">
						Copy this secret now — it is encrypted at rest and cannot be revealed again.
					</span>
				</div>
			{/if}
		{/if}

		<div class="grid grid-cols-1 gap-4 border-t border-kumo-hairline pt-4 sm:grid-cols-2">
			<Field label="Watch paths" description="Only deploy when matching files change.">
				<Input
					id="watch-paths"
					bind:value={watchPaths}
					placeholder="src/**, packages/api/**"
					class="text-[13px]"
				/>
			</Field>

			{#if !githubAppId}
				<div class="flex flex-col justify-center gap-1">
					<span class="text-[13px] font-medium text-kumo-default">Last delivery</span>
					{#if lastDelivery}
						<span class="text-xs text-kumo-subtle">
							{new Date(lastDelivery.ts).toLocaleString()} — {lastDelivery.message}
						</span>
					{:else}
						<span class="text-xs text-kumo-subtle">No deliveries recorded yet.</span>
					{/if}
				</div>
			{/if}
		</div>
	</LayerCard.Primary>
</LayerCard>

<ConfirmDialog
	open={showRotateConfirm}
	title="Rotate signing secret?"
	description="The provider webhook will stop validating incoming deliveries until you update it with the new secret."
	variant="danger"
	confirmText="Rotate secret"
	isConfirming={rotating}
	onconfirm={performGenerateSecret}
	oncancel={() => (showRotateConfirm = false)}
/>
