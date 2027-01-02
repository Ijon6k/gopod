<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import type { NotificationChannel } from '$lib/api/system/types';
	import { projects, services } from '$lib/data';
	import { formatTimeAgo } from '$lib/utils/format';
	import {
		Button,
		Field,
		Input,
		PasswordInput,
		Select,
		Switch,
		Checkbox,
		LayerCard,
		Badge,
		Table,
		TableHeader,
		TableHead,
		TableBody,
		TableRow,
		TableCell,
		ConfirmDialog
	} from '$lib/components/ui';
	import { Banner } from '$lib/components/ui';
	import { useKumoToastManager } from 'kumo-svelte';
	import { errorToastOptions } from '$lib/utils/toast';
	import { BellRinging, PencilSimple, Plus, PaperPlaneTilt, Trash } from 'phosphor-svelte';

	const toast = useKumoToastManager();

	const availableEvents = [
		{ id: 'deploy.succeeded', label: 'Deployment succeeded' },
		{ id: 'deploy.failed', label: 'Deployment failed' },
		{ id: 'backup.succeeded', label: 'Backup completed' },
		{ id: 'backup.failed', label: 'Backup / S3 mirror failed' },
		{ id: 'container.alert', label: 'Container health alert' },
		{ id: 'service.lifecycle', label: 'Service lifecycle changes' },
		{ id: 'domain.changed', label: 'Domain & ingress changes' },
		{ id: 'uptime.down', label: 'Domain uptime down' },
		{ id: 'uptime.recovered', label: 'Domain uptime recovered' },
		{ id: 'security.alert', label: 'Security & access alerts' }
	];

	const eventPresets: { label: string; events: string[] }[] = [
		{
			label: 'Critical Only',
			events: ['deploy.failed', 'backup.failed', 'uptime.down', 'security.alert']
		},
		{ label: 'Deployments', events: ['deploy.succeeded', 'deploy.failed', 'service.lifecycle'] },
		{ label: 'Uptime', events: ['uptime.down', 'uptime.recovered'] },
		{ label: 'Backups & Storage', events: ['backup.succeeded', 'backup.failed'] },
		{ label: 'Security & Audit', events: ['security.alert', 'domain.changed'] },
		{ label: 'Full Operations', events: availableEvents.map((e) => e.id) }
	];

	let channels = $state<NotificationChannel[]>([]);
	let isLoading = $state(true);
	let showForm = $state(false);
	let editingChannel = $state<NotificationChannel | null>(null);
	let isSaving = $state(false);
	let testingId = $state<string | null>(null);
	let deletingChannel = $state<NotificationChannel | null>(null);

	type NotificationProvider = 'discord' | 'telegram' | 'smtp' | 'webhook';

	let formName = $state('');
	let formProvider = $state<NotificationProvider>('discord');
	let formWebhookUrl = $state('');
	let formSigningSecret = $state('');
	let formBotToken = $state('');
	let formChatId = $state('');
	let formSmtpHost = $state('');
	let formSmtpPort = $state('587');
	let formSmtpUser = $state('');
	let formSmtpPass = $state('');
	let formSmtpFrom = $state('');
	let formSmtpTo = $state('');
	let formSmtpTls = $state<'starttls' | 'tls' | 'none'>('starttls');
	let formProjectId = $state('');
	let formServiceId = $state('');
	let formEvents = $state<string[]>(['deploy.failed', 'backup.failed']);

	let projectOptions = $derived([
		{ label: 'All projects', value: '' },
		...projects.map((p) => ({ label: p.name, value: p.id }))
	]);

	let serviceOptions = $derived([
		{ label: 'All services', value: '' },
		...services
			.filter((s) => !formProjectId || s.projectId === formProjectId)
			.map((s) => ({ label: s.name, value: s.id }))
	]);

	function scopeLabel(ch: NotificationChannel): string {
		const proj = ch.projectId
			? projects.find((p) => p.id === ch.projectId)?.name || ch.projectId
			: '';
		const svc = ch.serviceId
			? services.find((s) => s.id === ch.serviceId)?.name || ch.serviceId
			: '';
		if (proj && svc) return `${proj} / ${svc}`;
		if (svc) return `Service: ${svc}`;
		if (proj) return `Project: ${proj}`;
		return 'All projects';
	}

	async function loadChannels() {
		isLoading = true;
		try {
			channels = await api.system.listNotifications();
		} catch (err: any) {
			toast.add(errorToastOptions('Failed to load notification channels', err?.message));
		} finally {
			isLoading = false;
		}
	}

	onMount(() => {
		void loadChannels();
	});

	function toggleEvent(ev: string) {
		if (formEvents.includes(ev)) {
			formEvents = formEvents.filter((e) => e !== ev);
		} else {
			formEvents = [...formEvents, ev];
		}
	}

	function openCreateForm() {
		editingChannel = null;
		formName = '';
		formProvider = 'discord';
		formWebhookUrl = '';
		formSigningSecret = '';
		formBotToken = '';
		formChatId = '';
		formSmtpHost = '';
		formSmtpPort = '587';
		formSmtpUser = '';
		formSmtpPass = '';
		formSmtpFrom = '';
		formSmtpTo = '';
		formSmtpTls = 'starttls';
		formProjectId = '';
		formServiceId = '';
		formEvents = ['deploy.failed', 'backup.failed', 'uptime.down'];
		showForm = true;
	}

	function openEditForm(ch: NotificationChannel) {
		editingChannel = ch;
		formName = ch.name;
		formProvider =
			ch.provider === 'telegram' || ch.provider === 'smtp' || ch.provider === 'webhook'
				? ch.provider
				: 'discord';
		formWebhookUrl = '';
		formSigningSecret = '';
		formBotToken = '';
		formChatId = ch.chatId || '';
		formSmtpHost = ch.smtpHost || '';
		formSmtpPort = String(ch.smtpPort || 587);
		formSmtpUser = ch.smtpUser || '';
		formSmtpPass = '';
		formSmtpFrom = ch.smtpFrom || '';
		formSmtpTo = ch.smtpTo || '';
		formSmtpTls =
			ch.smtpTls === 'tls' || ch.smtpTls === 'none' || ch.smtpTls === 'starttls'
				? ch.smtpTls
				: 'starttls';
		formProjectId = ch.projectId || '';
		formServiceId = ch.serviceId || '';
		formEvents = [...(ch.events || ['deploy.failed', 'backup.failed'])];
		showForm = true;
	}

	function closeForm() {
		showForm = false;
		editingChannel = null;
		formWebhookUrl = '';
		formSigningSecret = '';
		formBotToken = '';
		formSmtpPass = '';
	}

	async function handleSave() {
		if (isSaving) return;
		isSaving = true;
		try {
			const parsedPort = Number.parseInt(formSmtpPort, 10) || 587;
			if (editingChannel) {
				const updated = await api.system.updateNotification(editingChannel.id, {
					name: formName.trim(),
					webhookUrl:
						(formProvider === 'discord' || formProvider === 'webhook') && formWebhookUrl.trim()
							? formWebhookUrl.trim()
							: undefined,
					signingSecret:
						formProvider === 'webhook' && formSigningSecret.trim()
							? formSigningSecret.trim()
							: undefined,
					botToken:
						formProvider === 'telegram' && formBotToken.trim() ? formBotToken.trim() : undefined,
					chatId: formProvider === 'telegram' ? formChatId.trim() : undefined,
					smtpHost: formProvider === 'smtp' ? formSmtpHost.trim() : undefined,
					smtpPort: formProvider === 'smtp' ? parsedPort : undefined,
					smtpUser: formProvider === 'smtp' ? formSmtpUser.trim() : undefined,
					smtpPass: formProvider === 'smtp' && formSmtpPass ? formSmtpPass : undefined,
					smtpFrom: formProvider === 'smtp' ? formSmtpFrom.trim() : undefined,
					smtpTo: formProvider === 'smtp' ? formSmtpTo.trim() : undefined,
					smtpTls: formProvider === 'smtp' ? formSmtpTls : undefined,
					events: formEvents,
					projectId: formProjectId,
					serviceId: formServiceId
				});
				channels = channels.map((item) => (item.id === updated.id ? updated : item));
				closeForm();
				toast.add({
					title: 'Notification channel updated',
					description: `Saved changes to "${updated.name}".`,
					variant: 'default'
				});
			} else {
				const created = await api.system.createNotification({
					name: formName.trim(),
					provider: formProvider,
					webhookUrl:
						formProvider === 'discord' || formProvider === 'webhook'
							? formWebhookUrl.trim()
							: undefined,
					signingSecret:
						formProvider === 'webhook' && formSigningSecret.trim()
							? formSigningSecret.trim()
							: undefined,
					botToken: formProvider === 'telegram' ? formBotToken.trim() : undefined,
					chatId: formProvider === 'telegram' ? formChatId.trim() : undefined,
					smtpHost: formProvider === 'smtp' ? formSmtpHost.trim() : undefined,
					smtpPort: formProvider === 'smtp' ? parsedPort : undefined,
					smtpUser: formProvider === 'smtp' ? formSmtpUser.trim() || undefined : undefined,
					smtpPass: formProvider === 'smtp' ? formSmtpPass || undefined : undefined,
					smtpFrom: formProvider === 'smtp' ? formSmtpFrom.trim() : undefined,
					smtpTo: formProvider === 'smtp' ? formSmtpTo.trim() : undefined,
					smtpTls: formProvider === 'smtp' ? formSmtpTls : undefined,
					events: formEvents,
					projectId: formProjectId || undefined,
					serviceId: formServiceId || undefined,
					enabled: true
				});
				channels = [created, ...channels];
				closeForm();
				toast.add({
					title: 'Notification channel added',
					description: `"${created.name}" (${created.provider}) saved and encrypted.`,
					variant: 'default'
				});
			}
		} catch (err: any) {
			toast.add(
				errorToastOptions(
					editingChannel
						? 'Failed to update notification channel'
						: 'Failed to add notification channel',
					err?.message
				)
			);
		} finally {
			isSaving = false;
		}
	}

	async function handleToggleEnabled(ch: NotificationChannel) {
		try {
			const updated = await api.system.updateNotification(ch.id, { enabled: !ch.enabled });
			channels = channels.map((item) => (item.id === updated.id ? updated : item));
		} catch (err: any) {
			toast.add(errorToastOptions('Failed to update channel state', err?.message));
		}
	}

	async function handleTest(ch: NotificationChannel) {
		testingId = ch.id;
		try {
			await api.system.testNotification(ch.id);
			toast.add({
				title: 'Test alert delivered',
				description: `Notification sent cleanly to ${ch.name}.`,
				variant: 'default'
			});
		} catch (err: any) {
			toast.add(errorToastOptions('Notification delivery failed', err?.message));
		} finally {
			testingId = null;
		}
	}

	async function confirmDelete() {
		if (!deletingChannel) return;
		try {
			await api.system.deleteNotification(deletingChannel.id);
			channels = channels.filter((c) => c.id !== deletingChannel?.id);
			toast.add({
				title: 'Channel deleted',
				description: `Removed "${deletingChannel.name}".`,
				variant: 'default'
			});
		} catch (err: any) {
			toast.add(errorToastOptions('Failed to remove channel', err?.message));
		} finally {
			deletingChannel = null;
		}
	}
</script>

<div class="flex flex-col gap-6">
	<LayerCard class="flex flex-col gap-4 p-5">
		<div
			class="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--border-subtle)] pb-3"
		>
			<div class="flex items-center gap-2">
				<BellRinging size={16} class="text-[var(--accent)]" />
				<div class="flex flex-col gap-0.5">
					<h3 class="m-0 text-xs font-semibold text-[var(--text-primary)]">
						Alerting &amp; Webhook Notifications
					</h3>
					<p class="m-0 text-[11px] text-[var(--text-tertiary)]">
						Send deployment, backup, uptime, and security alerts to Discord, Telegram, SMTP email,
						or generic webhooks. Secrets are encrypted at rest with the cluster master key.
					</p>
				</div>
			</div>
			<Button variant="primary" size="sm" onclick={openCreateForm}>
				<Plus size={14} />
				<span>Add channel</span>
			</Button>
		</div>

		{#if showForm}
			<div
				class="flex flex-col gap-4 rounded-[var(--radius-card)] border border-[var(--border)] bg-[var(--bg-surface)] p-4"
			>
				<div class="text-[13px] font-medium text-[var(--text-primary)]">
					{editingChannel ? `Edit channel: ${editingChannel.name}` : 'New notification channel'}
				</div>
				<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
					<Field label="Channel label">
						<Input bind:value={formName} placeholder="Homelab Ops Discord" class="text-xs" />
					</Field>
					<Field label="Provider">
						<Select
							value={formProvider}
							disabled={editingChannel !== null}
							onValueChange={(v: any) => {
								if (v === 'discord' || v === 'telegram' || v === 'smtp' || v === 'webhook') {
									formProvider = v;
								}
							}}
							options={[
								{ label: 'Discord Webhook', value: 'discord' },
								{ label: 'Telegram Bot', value: 'telegram' },
								{ label: 'SMTP Email', value: 'smtp' },
								{ label: 'Generic Webhook', value: 'webhook' }
							]}
							size="sm"
						/>
					</Field>
				</div>

				{#if formProvider === 'discord'}
					<Field label="Discord Webhook URL (HTTPS)">
						<PasswordInput
							bind:value={formWebhookUrl}
							size="sm"
							placeholder={editingChannel
								? 'Leave blank to keep existing webhook URL'
								: 'https://discord.com/api/webhooks/...'}
							class="font-mono text-xs"
						/>
					</Field>
					<Banner variant="default" size="sm">
						<div class="text-xs text-[var(--text-secondary)]">
							<strong>Setup tip:</strong> Open Discord
							<em>Server Settings → Integrations → Webhooks → New Webhook</em>, choose a channel,
							and paste the copied webhook URL here.
						</div>
					</Banner>
				{:else if formProvider === 'webhook'}
					<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
						<Field label="Webhook URL (HTTPS)">
							<PasswordInput
								bind:value={formWebhookUrl}
								size="sm"
								placeholder={editingChannel
									? 'Leave blank to keep existing webhook URL'
									: 'https://hooks.example.com/gopod'}
								class="font-mono text-xs"
							/>
						</Field>
						<Field label="Signing secret (optional HMAC-SHA256)">
							<PasswordInput
								bind:value={formSigningSecret}
								size="sm"
								placeholder={editingChannel?.hasSigningSecret
									? 'Leave blank to keep existing secret'
									: 'Optional secret for X-GoPod-Signature-256'}
								class="font-mono text-xs"
							/>
						</Field>
					</div>
					<Banner variant="default" size="sm">
						<div class="text-xs text-[var(--text-secondary)]">
							<strong>Setup tip:</strong> GoPod POSTs JSON payloads with
							<code>event</code>, <code>title</code>, <code>message</code>, <code>fields</code>, and
							<code>timestamp</code>. When a signing secret is set, verify the
							<code>X-GoPod-Signature-256: sha256=&lt;hex&gt;</code> header against the raw body.
						</div>
					</Banner>
				{:else if formProvider === 'smtp'}
					<div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
						<Field label="SMTP host">
							<Input
								bind:value={formSmtpHost}
								placeholder="smtp.example.com"
								class="font-mono text-xs"
							/>
						</Field>
						<Field label="Port">
							<Input bind:value={formSmtpPort} placeholder="587" class="font-mono text-xs" />
						</Field>
						<Field label="TLS mode">
							<Select
								bind:value={formSmtpTls}
								options={[
									{ label: 'STARTTLS (587)', value: 'starttls' },
									{ label: 'Implicit TLS (465)', value: 'tls' },
									{ label: 'Plain (relay only)', value: 'none' }
								]}
								size="sm"
							/>
						</Field>
					</div>
					<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
						<Field label="SMTP username (optional)">
							<Input
								bind:value={formSmtpUser}
								placeholder="alerts@example.com"
								class="font-mono text-xs"
							/>
						</Field>
						<Field label="SMTP password (optional)">
							<PasswordInput
								bind:value={formSmtpPass}
								size="sm"
								placeholder={editingChannel?.hasSecret
									? 'Leave blank to keep existing password'
									: 'App password or SMTP secret'}
								class="font-mono text-xs"
							/>
						</Field>
					</div>
					<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
						<Field label="From address">
							<Input
								bind:value={formSmtpFrom}
								placeholder="gopod@example.com"
								class="font-mono text-xs"
							/>
						</Field>
						<Field label="To recipients (comma-separated)">
							<Input
								bind:value={formSmtpTo}
								placeholder="ops@example.com, admin@example.com"
								class="font-mono text-xs"
							/>
						</Field>
					</div>
					<Banner variant="default" size="sm">
						<div class="text-xs text-[var(--text-secondary)]">
							<strong>Setup tip:</strong> Works with any standard SMTP server (Resend, Postmark, Amazon
							SES, Mailgun, or self-hosted relays). Passwords are encrypted at rest.
						</div>
					</Banner>
				{:else}
					<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
						<Field label="Bot token">
							<PasswordInput
								bind:value={formBotToken}
								size="sm"
								placeholder={editingChannel
									? 'Leave blank to keep existing bot token'
									: '123456:ABC-DEF...'}
								class="font-mono text-xs"
							/>
						</Field>
						<Field label="Chat ID">
							<Input
								bind:value={formChatId}
								placeholder="-1001234567890"
								class="font-mono text-xs"
							/>
						</Field>
					</div>
					<Banner variant="default" size="sm">
						<div class="text-xs text-[var(--text-secondary)]">
							<strong>Setup tip:</strong> Message <code>@BotFather</code> (<code>/newbot</code>) to
							obtain your bot token. Send a message to your bot or group, then copy your numeric
							chat ID (personal DM ID, negative group ID, or <code>-100…</code> supergroup ID).
						</div>
					</Banner>
				{/if}

				<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
					<Field label="Project scope">
						<Select
							bind:value={formProjectId}
							options={projectOptions}
							onValueChange={() => {
								if (
									formServiceId &&
									!services.some(
										(s) =>
											s.id === formServiceId && (!formProjectId || s.projectId === formProjectId)
									)
								) {
									formServiceId = '';
								}
							}}
							size="sm"
						/>
					</Field>
					<Field label="Service scope">
						<Select bind:value={formServiceId} options={serviceOptions} size="sm" />
					</Field>
				</div>

				<div class="flex flex-col gap-2">
					<div class="flex flex-wrap items-center justify-between gap-2">
						<span class="text-xs font-medium text-[var(--text-secondary)]">Subscribed events</span>
						<div class="flex flex-wrap items-center gap-1.5">
							{#each eventPresets as preset (preset.label)}
								<button
									type="button"
									onclick={() => (formEvents = [...preset.events])}
									class="cursor-pointer rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-panel)] px-2 py-0.5 text-[11px] text-[var(--text-secondary)] transition-colors hover:border-[var(--accent)] hover:text-[var(--text-primary)]"
								>
									{preset.label}
								</button>
							{/each}
						</div>
					</div>
					<div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
						{#each availableEvents as ev (ev.id)}
							<label
								class="flex cursor-pointer items-center gap-2 rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-panel)] px-2.5 py-2 text-xs select-none"
							>
								<Checkbox
									checked={formEvents.includes(ev.id)}
									onCheckedChange={() => toggleEvent(ev.id)}
								/>
								<span class="text-[var(--text-primary)]">{ev.label}</span>
							</label>
						{/each}
					</div>
				</div>

				<div class="flex justify-end gap-2 border-t border-[var(--border-subtle)] pt-3">
					<Button variant="secondary" size="sm" onclick={closeForm}>Cancel</Button>
					<Button variant="primary" size="sm" onclick={handleSave} disabled={isSaving}>
						{isSaving ? 'Saving...' : editingChannel ? 'Save changes' : 'Save channel'}
					</Button>
				</div>
			</div>
		{/if}

		<div class="w-full overflow-x-auto md:overflow-x-visible">
			<Table class="w-full text-left text-[13px]">
				<TableHeader
					class="sticky top-0 z-20 border-b border-[var(--border)] bg-[var(--bg-table-header)]"
				>
					<TableRow>
						<TableHead class="px-3.5 py-2.5 text-xs font-semibold text-[var(--text-tertiary)]">
							Channel
						</TableHead>
						<TableHead class="px-3 py-2.5 text-xs font-semibold text-[var(--text-tertiary)]">
							Provider
						</TableHead>
						<TableHead class="px-3 py-2.5 text-xs font-semibold text-[var(--text-tertiary)]">
							Scope
						</TableHead>
						<TableHead class="px-3 py-2.5 text-xs font-semibold text-[var(--text-tertiary)]">
							Events
						</TableHead>
						<TableHead class="px-3 py-2.5 text-xs font-semibold text-[var(--text-tertiary)]">
							Delivery
						</TableHead>
						<TableHead class="px-3 py-2.5 text-xs font-semibold text-[var(--text-tertiary)]">
							Enabled
						</TableHead>
						<TableHead
							class="px-3.5 py-2.5 text-right text-xs font-semibold text-[var(--text-tertiary)]"
						>
							Actions
						</TableHead>
					</TableRow>
				</TableHeader>
				<TableBody class="divide-y divide-[var(--border-subtle)]">
					{#if isLoading}
						<TableRow>
							<TableCell colspan={7} class="py-6 text-center text-xs text-[var(--text-tertiary)]">
								Loading notification channels…
							</TableCell>
						</TableRow>
					{:else if channels.length === 0}
						<TableRow>
							<TableCell colspan={7} class="py-6 text-center text-xs text-[var(--text-tertiary)]">
								No alert channels configured yet. Add Discord, Telegram, SMTP email, or a generic
								webhook above to receive alerts.
							</TableCell>
						</TableRow>
					{:else}
						{#each channels as ch (ch.id)}
							<TableRow class="hover:bg-[var(--bg-table-row-hover)]">
								<TableCell class="px-3.5 py-2.5">
									<div class="flex flex-col">
										<span class="font-medium text-[var(--text-primary)]">{ch.name}</span>
										<span class="font-mono text-[11px] text-[var(--text-tertiary)]">
											{#if ch.provider === 'discord' || ch.provider === 'webhook'}
												{ch.webhookHint || 'Webhook configured'}{ch.hasSigningSecret
													? ' · HMAC'
													: ''}
											{:else if ch.provider === 'smtp'}
												{ch.smtpHost}:{ch.smtpPort || 587} → {ch.smtpTo}
											{:else}
												Chat {ch.chatId}
											{/if}
										</span>
									</div>
								</TableCell>
								<TableCell class="px-3 py-2.5">
									<Badge variant="neutral">{ch.provider}</Badge>
								</TableCell>
								<TableCell class="px-3 py-2.5">
									<Badge
										variant={ch.projectId || ch.serviceId ? 'info' : 'neutral'}
										class="text-[11px]"
									>
										{scopeLabel(ch)}
									</Badge>
								</TableCell>
								<TableCell class="px-3 py-2.5 text-xs text-[var(--text-secondary)]">
									{(ch.events || []).join(', ')}
								</TableCell>
								<TableCell class="px-3 py-2.5">
									{#if ch.lastError}
										<Badge
											variant="error"
											class="max-w-[160px] truncate text-[11px]"
											title={ch.lastError}
										>
											Error
										</Badge>
									{:else if ch.lastSentAt}
										<span class="text-[11px] text-[var(--text-tertiary)] tabular-nums">
											{formatTimeAgo(ch.lastSentAt)}
										</span>
									{:else}
										<span class="text-[11px] text-[var(--text-muted)]">Never</span>
									{/if}
								</TableCell>
								<TableCell class="px-3 py-2.5">
									<Switch
										checked={ch.enabled}
										aria-label={`Toggle ${ch.name} notifications`}
										onCheckedChange={() => handleToggleEnabled(ch)}
									/>
								</TableCell>
								<TableCell class="px-3.5 py-2.5 text-right">
									<div class="inline-flex items-center gap-1.5">
										<Button
											variant="secondary"
											size="sm"
											onclick={() => handleTest(ch)}
											disabled={testingId === ch.id}
										>
											<PaperPlaneTilt size={13} />
											<span>{testingId === ch.id ? 'Sending...' : 'Test'}</span>
										</Button>
										<button
											type="button"
											onclick={() => openEditForm(ch)}
											class="flex h-7 w-7 cursor-pointer items-center justify-center rounded border-0 bg-transparent p-1.5 text-[var(--text-tertiary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]"
											title="Edit channel"
											aria-label="Edit channel"
										>
											<PencilSimple size={14} />
										</button>
										<button
											type="button"
											onclick={() => (deletingChannel = ch)}
											class="flex h-7 w-7 cursor-pointer items-center justify-center rounded border-0 bg-transparent p-1.5 text-[var(--text-tertiary)] hover:bg-[var(--status-red-muted)] hover:text-[var(--status-red)]"
											title="Delete channel"
											aria-label="Delete channel"
										>
											<Trash size={14} />
										</button>
									</div>
								</TableCell>
							</TableRow>
						{/each}
					{/if}
				</TableBody>
			</Table>
		</div>
	</LayerCard>
</div>

<ConfirmDialog
	open={deletingChannel !== null}
	title="Delete notification channel?"
	description={deletingChannel ? `Stop sending alerts to "${deletingChannel.name}"?` : ''}
	confirmText="Delete channel"
	variant="danger"
	oncancel={() => (deletingChannel = null)}
	onconfirm={confirmDelete}
/>
