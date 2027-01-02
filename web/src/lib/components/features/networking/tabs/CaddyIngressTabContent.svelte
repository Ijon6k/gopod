<script lang="ts">
	import type { Server } from '$lib/types';
	import { LayerCard, Badge, useKumoToastManager } from 'kumo-svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import { CopyButton } from '$lib/components/ui';
	import CodeEditor from '$lib/components/ui/CodeEditor.svelte';
	import { CheckCircle, Lock, Check, Copy, ArrowsClockwise } from 'phosphor-svelte';
	import { api } from '$lib/api';
	import { onMount } from 'svelte';
	import { errorToastOptions } from '$lib/utils/toast';

	interface Props {
		server: Server;
		caddyStatus: string;
		caddyAdminUrl: string;
		caddyHttpPort: number;
		caddyHttpsPort: number;
		caddyfileContent: string;
		isLoadingCaddyfile: boolean;
		isReloadingCaddy: boolean;
		onReloadCaddy: () => Promise<void>;
		onRetryLoadCaddyfile: () => void;
	}

	let {
		server,
		caddyStatus,
		caddyAdminUrl,
		caddyHttpPort,
		caddyHttpsPort,
		caddyfileContent,
		isLoadingCaddyfile,
		isReloadingCaddy,
		onReloadCaddy,
		onRetryLoadCaddyfile
	}: Props = $props();

	const toast = useKumoToastManager();
	let customCaddyfile = $state('');
	let isSavingCustom = $state(false);
	let loadedCustom = $state(false);

	onMount(async () => {
		try {
			const res = await api.domains.getCaddyfile();
			customCaddyfile = res.customCaddyfile || '';
			loadedCustom = true;
		} catch {
			loadedCustom = true;
		}
	});

	async function handleSaveCustom() {
		isSavingCustom = true;
		toast.add({
			title: 'Saving custom Caddyfile…',
			description: 'Validating syntax and reloading Caddy ingress in the background.',
			variant: 'info'
		});
		try {
			const res = await api.domains.saveCustomCaddyfile(customCaddyfile);
			customCaddyfile = res.customCaddyfile || '';
			onRetryLoadCaddyfile();
			toast.add({
				title: 'Custom Caddyfile saved',
				description: res.message || 'Caddy configuration reloaded.',
				variant: 'success'
			});
		} catch (err: any) {
			toast.add(
				errorToastOptions(
					'Failed to save custom Caddyfile',
					err?.response?.data?.error || err?.message || 'Validation or reload failed'
				)
			);
		} finally {
			isSavingCustom = false;
		}
	}
</script>

<div class="flex flex-col gap-4">
	<!-- Caddy Ingress Architecture & Control -->
	<div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
		<!-- Ingress Status -->
		<LayerCard class="flex flex-col gap-2 p-4">
			<div class="flex items-center justify-between">
				<span class="text-xs font-medium text-[var(--text-secondary)]">Ingress Daemon</span>
				<Badge variant={caddyStatus === 'error' ? 'error' : 'success'} class="gap-1.5 text-xs">
					<CheckCircle size={12} />
					{caddyStatus === 'error' ? 'Degraded' : 'Active (Rootless)'}
				</Badge>
			</div>
			<div class="mt-1 flex items-baseline gap-2">
				<span class="text-lg font-semibold text-[var(--text-primary)]"> Caddy</span>
				<span class="font-mono text-xs text-[var(--text-tertiary)]">rootless socket</span>
			</div>
			<span class="text-xs text-[var(--text-tertiary)]">
				Bound to host ports <span class="font-mono text-[11px] text-[var(--text-secondary)]">
					:{caddyHttpPort}
				</span>
				(HTTP) &
				<span class="font-mono text-[11px] text-[var(--text-secondary)]">:{caddyHttpsPort}</span> (HTTPS)
			</span>
		</LayerCard>

		<!-- Admin API -->
		<LayerCard class="flex flex-col gap-2 p-4">
			<div class="flex items-center justify-between">
				<span class="text-xs font-medium text-[var(--text-secondary)]">Admin API Engine</span>
				<Badge variant="neutral" class="font-mono text-[10.5px]">Internal Bridge</Badge>
			</div>
			<div class="mt-1 font-mono text-xs font-medium text-[var(--text-primary)]">
				{caddyAdminUrl || 'http://localhost:2019'}
			</div>
			<span class="text-xs text-[var(--text-tertiary)]">
				Isolated inside private bridge network <span
					class="font-mono text-[11px] text-[var(--text-secondary)]"
				>
					gopod-net
				</span>
			</span>
		</LayerCard>

		<!-- TLS & Security Policy -->
		<LayerCard class="flex flex-col gap-2 p-4">
			<div class="flex items-center justify-between">
				<span class="text-xs font-medium text-[var(--text-secondary)]">TLS Automation</span>
				<Badge variant="success" class="gap-1 text-xs">
					<Lock size={12} /> ACME v2
				</Badge>
			</div>
			<div class="mt-1 flex items-baseline gap-2">
				<span class="text-sm font-semibold text-[var(--text-primary)]">
					Let's Encrypt + Internal
				</span>
			</div>
			<span class="text-xs text-[var(--text-tertiary)]">
				Dual HTTP/HTTPS local development + automatic ACME on public FQDNs
			</span>
		</LayerCard>
	</div>

	<!-- Active Caddyfile Viewer Card -->
	<LayerCard class="overflow-hidden p-0 shadow-xs">
		<div
			class="flex flex-col justify-between gap-3 border-b border-[var(--border)] bg-[var(--bg-surface)] px-4 py-3 sm:flex-row sm:items-center"
		>
			<div class="flex flex-col gap-0.5">
				<div class="flex items-center gap-2">
					<span class="text-sm font-semibold text-[var(--text-primary)]">Active Caddyfile</span>
					<Badge variant="neutral" class="font-mono text-[11px]">Auto-reconciled</Badge>
				</div>
				<span class="text-xs text-[var(--text-tertiary)]">
					Declaratively generated by GOPOD Ingress Reconciler and synchronized via Caddy Admin API.
				</span>
			</div>

			<div class="flex items-center gap-2 self-start sm:self-auto">
				<CopyButton
					text={caddyfileContent}
					label="Copy Caddyfile"
					copiedLabel="Copied"
					variant="button"
					size={13}
					disabled={!caddyfileContent}
				/>

				<Button
					variant="primary"
					size="sm"
					onclick={onReloadCaddy}
					disabled={isReloadingCaddy}
					class="gap-1.5"
				>
					<ArrowsClockwise size={13} class={isReloadingCaddy ? 'animate-spin' : ''} />
					{isReloadingCaddy ? 'Reloading...' : 'Reload Ingress'}
				</Button>
			</div>
		</div>

		<!-- Code Block / Editor -->
		<div class="w-full bg-[var(--bg-panel)] p-2">
			{#if isLoadingCaddyfile}
				<div class="flex h-80 items-center justify-center text-xs text-[var(--text-tertiary)]">
					<ArrowsClockwise size={18} class="mr-2 animate-spin text-[var(--accent)]" /> Loading current
					Caddyfile...
				</div>
			{:else if !caddyfileContent}
				<div
					class="flex h-80 flex-col items-center justify-center gap-2 text-center text-xs text-[var(--text-tertiary)]"
				>
					<span>No active Caddyfile loaded or Caddy ingress container offline.</span>
					<Button variant="secondary" size="xs" onclick={onRetryLoadCaddyfile}>Retry</Button>
				</div>
			{:else}
				<CodeEditor
					value={caddyfileContent}
					language="caddyfile"
					title="Caddyfile"
					readOnly={true}
					height="auto"
					lineNumbers={true}
				/>
			{/if}
		</div>

		<!-- Footer -->
		<div
			class="flex items-center justify-between border-t border-[var(--border)] bg-[var(--bg-table-header)] px-4 py-2 text-xs text-[var(--text-tertiary)]"
		>
			<span class="text-[11px]">Caddy reverse proxy and automatic HTTPS configuration</span>
			<span class="font-mono text-[11px]">/etc/caddy/Caddyfile</span>
		</div>
	</LayerCard>

	<!-- Custom Caddyfile Override Card -->
	<LayerCard class="overflow-hidden p-0 shadow-xs">
		<div
			class="flex flex-col justify-between gap-3 border-b border-[var(--border)] bg-[var(--bg-surface)] px-4 py-3 sm:flex-row sm:items-center"
		>
			<div class="flex flex-col gap-0.5">
				<div class="flex items-center gap-2">
					<span class="text-sm font-semibold text-[var(--text-primary)]">
						Custom Caddyfile Override
					</span>
					<Badge variant="secondary" class="font-mono text-[11px]">Preserved on reconcile</Badge>
				</div>
				<span class="text-xs text-[var(--text-tertiary)]">
					Appended safely after auto-generated domain blocks. Validated before reload.
				</span>
			</div>

			<div class="flex items-center gap-2 self-start sm:self-auto">
				<Button
					variant="primary"
					size="sm"
					onclick={handleSaveCustom}
					disabled={isSavingCustom || !loadedCustom}
					class="gap-1.5"
				>
					<Check size={13} weight="bold" />
					{isSavingCustom ? 'Saving…' : 'Save & Reload Caddy'}
				</Button>
			</div>
		</div>

		<div class="w-full bg-[var(--bg-panel)] p-2">
			<CodeEditor
				bind:value={customCaddyfile}
				language="caddyfile"
				title="Custom Caddyfile snippet"
				placeholder={'# Example:\n# custom.example.com {\n#     reverse_proxy 127.0.0.1:9000\n# }'}
				height="220px"
				lineNumbers={true}
			/>
		</div>
	</LayerCard>
</div>
