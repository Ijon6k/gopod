<script lang="ts">
	import type { Service } from '$lib/types';
	import {
		Badge,
		Banner,
		Button,
		Field,
		Input,
		LayerCard,
		Modal,
		Select,
		Switch,
		Table,
		TableBody,
		TableCell,
		TableHead,
		TableHeader,
		TableRow
	} from '$lib/components/ui';
	import { useKumoToastManager } from 'kumo-svelte';
	import { errorToastOptions } from '$lib/utils/toast';
	import { dataStore } from '$lib/data';
	import { authStore } from '$lib/stores/auth.svelte';
	import { schedulesApi, type ServiceSchedule } from '$lib/api/schedules';
	import {
		ClockCounterClockwise,
		PencilSimple,
		Play,
		Plus,
		TerminalWindow,
		Trash
	} from 'phosphor-svelte';

	interface Props {
		service: Service;
	}

	let { service }: Props = $props();
	const toast = useKumoToastManager();

	let schedules = $state<ServiceSchedule[]>([]);
	let loading = $state(true);
	let modalOpen = $state(false);
	let saving = $state(false);
	let runningId = $state<string | null>(null);
	let expandedId = $state<string | null>(null);
	let editing = $state<ServiceSchedule | null>(null);

	let formName = $state('');
	let formCron = $state('0 3 * * *');
	let formArgv = $state('');
	let formContainer = $state('');
	let formTimeout = $state('60');
	let formEnabled = $state(true);

	const canExec = $derived(authStore.can('canExecContainers'));
	const serviceContainers = $derived(
		dataStore.containers.filter(
			(c) => c.serviceId === service.id || c.labels?.['gopod.service'] === service.id
		)
	);
	const cronPresets = [
		{ label: 'Hourly', value: '0 * * * *' },
		{ label: 'Daily 03:00', value: '0 3 * * *' },
		{ label: 'Weekly Sun', value: '0 3 * * 0' }
	];

	function parseArgv(raw: string): string[] {
		const out: string[] = [];
		const re = /"([^"]*)"|'([^']*)'|(\S+)/g;
		let m: RegExpExecArray | null;
		while ((m = re.exec(raw)) !== null) {
			out.push(m[1] ?? m[2] ?? m[3]);
		}
		return out;
	}

	async function loadSchedules() {
		loading = true;
		try {
			const res = await schedulesApi.list(service.id);
			schedules = res.schedules ?? [];
		} catch (err: unknown) {
			toast.add(
				errorToastOptions(
					'Failed to load schedules',
					(err as { message?: string })?.message || 'Could not fetch service schedules.'
				)
			);
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		void service.id;
		void loadSchedules();
	});

	function openCreate() {
		editing = null;
		formName = '';
		formCron = '0 3 * * *';
		formArgv = '';
		formContainer = serviceContainers[0]?.name || '';
		formTimeout = '60';
		formEnabled = true;
		modalOpen = true;
	}

	function openEdit(item: ServiceSchedule) {
		editing = item;
		formName = item.name;
		formCron = item.cron;
		formArgv = item.argv.map((a) => (a.includes(' ') ? `"${a}"` : a)).join(' ');
		formContainer = item.containerName;
		formTimeout = String(item.timeoutSec || 60);
		formEnabled = item.enabled;
		modalOpen = true;
	}

	async function handleSave() {
		const argv = parseArgv(formArgv.trim());
		if (!formName.trim() || !formCron.trim() || argv.length === 0) {
			toast.add(
				errorToastOptions('Validation error', 'Name, cron expression, and command are required.')
			);
			return;
		}
		saving = true;
		try {
			const timeoutSec = Math.min(600, Math.max(5, Number(formTimeout) || 60));
			if (editing) {
				await schedulesApi.update(service.id, editing.id, {
					name: formName.trim(),
					cron: formCron.trim(),
					argv,
					containerName: formContainer.trim(),
					timeoutSec,
					enabled: formEnabled
				});
				toast.add({ title: 'Schedule updated', variant: 'success' });
			} else {
				await schedulesApi.create(service.id, {
					name: formName.trim(),
					cron: formCron.trim(),
					argv,
					containerName: formContainer.trim(),
					timeoutSec,
					enabled: formEnabled
				});
				toast.add({ title: 'Schedule created', variant: 'success' });
			}
			modalOpen = false;
			await loadSchedules();
		} catch (err: unknown) {
			toast.add(
				errorToastOptions(
					'Failed to save schedule',
					(err as { message?: string })?.message || 'Could not save scheduled job.'
				)
			);
		} finally {
			saving = false;
		}
	}

	async function handleRun(item: ServiceSchedule) {
		runningId = item.id;
		try {
			const res = await schedulesApi.run(service.id, item.id);
			expandedId = item.id;
			toast.add({
				title: res.status === 'succeeded' ? 'Schedule succeeded' : `Schedule ${res.status}`,
				description: `Exited with code ${res.exitCode} in ${res.durationMs}ms.`,
				variant: res.status === 'succeeded' ? 'success' : 'error'
			});
			await loadSchedules();
		} catch (err: unknown) {
			toast.add(
				errorToastOptions(
					'Execution failed',
					(err as { message?: string })?.message || 'Could not run schedule.'
				)
			);
		} finally {
			runningId = null;
		}
	}

	async function handleDelete(item: ServiceSchedule) {
		try {
			await schedulesApi.delete(service.id, item.id);
			toast.add({ title: 'Schedule deleted', variant: 'success' });
			await loadSchedules();
		} catch (err: unknown) {
			toast.add(
				errorToastOptions(
					'Delete failed',
					(err as { message?: string })?.message || 'Could not delete schedule.'
				)
			);
		}
	}

	async function handleToggle(item: ServiceSchedule, enabled: boolean) {
		try {
			await schedulesApi.update(service.id, item.id, { enabled });
			await loadSchedules();
		} catch (err: unknown) {
			toast.add(
				errorToastOptions(
					'Update failed',
					(err as { message?: string })?.message || 'Could not toggle schedule.'
				)
			);
		}
	}

	function statusVariant(status: string): 'success' | 'error' | 'warning' | 'neutral' {
		if (status === 'succeeded') return 'success';
		if (status === 'failed' || status === 'error') return 'error';
		if (status === 'timeout') return 'warning';
		return 'neutral';
	}
</script>

<div class="flex w-full flex-col gap-4">
	<div class="flex flex-col justify-between gap-3 sm:flex-row sm:items-center">
		<div class="flex flex-col gap-0.5">
			<h2 class="m-0 text-sm font-semibold text-[var(--text-primary)]">Scheduled Cron Jobs</h2>
			<span class="text-xs text-[var(--text-tertiary)]">
				Run recurring non-interactive commands inside this service's containers using argv arrays.
			</span>
		</div>
		<Button variant="primary" size="sm" disabled={!canExec} onclick={openCreate}>
			<Plus size={13} />
			Add Schedule
		</Button>
	</div>

	{#if !canExec}
		<Banner variant="alert" size="sm">
			<div class="text-xs">
				Read-only access: creating, editing, or running scheduled jobs requires the
				<strong>Execute in Containers</strong> permission.
				<a href="/access" class="font-medium text-[var(--accent)] hover:underline">
					Enable in Access Control
				</a>
			</div>
		</Banner>
	{/if}

	<LayerCard class="overflow-hidden p-0">
		<div class="w-full overflow-x-auto md:overflow-x-visible">
			<Table class="w-full text-left text-xs">
				<TableHeader
					class="sticky top-0 z-20 border-b border-[var(--border)] bg-[var(--bg-table-header)]"
				>
					<TableRow>
						<TableHead class="px-3.5 py-2.5 text-[13px] font-semibold text-[var(--text-secondary)]">
							Name
						</TableHead>
						<TableHead class="px-3 py-2.5 text-[13px] font-semibold text-[var(--text-secondary)]">
							Cron
						</TableHead>
						<TableHead class="px-3 py-2.5 text-[13px] font-semibold text-[var(--text-secondary)]">
							Command
						</TableHead>
						<TableHead class="px-3 py-2.5 text-[13px] font-semibold text-[var(--text-secondary)]">
							Last Run
						</TableHead>
						<TableHead class="px-3 py-2.5 text-[13px] font-semibold text-[var(--text-secondary)]">
							Enabled
						</TableHead>
						<TableHead
							class="px-3.5 py-2.5 text-right text-[13px] font-semibold text-[var(--text-secondary)]"
						>
							Actions
						</TableHead>
					</TableRow>
				</TableHeader>
				<TableBody class="divide-y divide-[var(--border-subtle)]">
					{#if loading}
						<TableRow>
							<TableCell colspan={6} class="px-4 py-8 text-center text-[var(--text-tertiary)]">
								Loading schedules…
							</TableCell>
						</TableRow>
					{:else if schedules.length === 0}
						<TableRow>
							<TableCell colspan={6} class="px-4 py-10 text-center">
								<div class="flex flex-col items-center gap-2 text-[var(--text-tertiary)]">
									<ClockCounterClockwise size={22} />
									<span class="text-xs font-medium text-[var(--text-secondary)]">
										No scheduled jobs yet
									</span>
									<span class="text-xs">
										Schedule periodic tasks such as cache clearing, queue ticks, or maintenance
										commands.
									</span>
								</div>
							</TableCell>
						</TableRow>
					{:else}
						{#each schedules as item (item.id)}
							<TableRow class="bg-[var(--bg-table-row)] hover:bg-[var(--bg-hover)]">
								<TableCell class="px-3.5 py-2.5 text-[13px] font-medium text-[var(--text-primary)]">
									<div>{item.name}</div>
									{#if item.containerName}
										<div class="font-mono text-[11px] text-[var(--text-tertiary)]">
											{item.containerName}
										</div>
									{/if}
								</TableCell>
								<TableCell
									class="px-3 py-2.5 text-xs font-[var(--font-mono)] text-[var(--text-secondary)]"
								>
									{item.cron}
								</TableCell>
								<TableCell
									class="max-w-[260px] truncate px-3 py-2.5 text-xs font-[var(--font-mono)] text-[var(--text-primary)]"
									title={item.argv.join(' ')}
								>
									{item.argv.join(' ')}
								</TableCell>
								<TableCell class="px-3 py-2.5">
									<div class="flex items-center gap-1.5">
										<Badge variant={statusVariant(item.lastStatus)}>
											{item.lastStatus}
											{#if item.lastExitCode !== undefined}
												({item.lastExitCode})
											{/if}
										</Badge>
										{#if item.lastOutput}
											<button
												type="button"
												onclick={() => (expandedId = expandedId === item.id ? null : item.id)}
												class="flex min-h-[28px] min-w-[28px] cursor-pointer items-center justify-center rounded-[var(--radius-sm)] border-0 bg-transparent p-1.5 text-[var(--text-tertiary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]"
												title="Toggle last output"
												aria-label="Toggle last output"
											>
												<TerminalWindow size={14} />
											</button>
										{/if}
									</div>
								</TableCell>
								<TableCell class="px-3 py-2.5">
									<Switch
										aria-label="Enable {item.name}"
										checked={item.enabled}
										disabled={!canExec}
										onCheckedChange={(v) => handleToggle(item, Boolean(v))}
									/>
								</TableCell>
								<TableCell class="px-3.5 py-2.5 text-right">
									<div class="inline-flex items-center gap-1">
										<button
											type="button"
											disabled={!canExec || runningId === item.id}
											onclick={() => handleRun(item)}
											class="flex min-h-[28px] min-w-[28px] cursor-pointer items-center justify-center rounded-[var(--radius-sm)] border-0 bg-transparent p-1.5 text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--accent)] disabled:opacity-40"
											title="Run now"
											aria-label="Run {item.name} now"
										>
											<Play size={14} />
										</button>
										<button
											type="button"
											disabled={!canExec}
											onclick={() => openEdit(item)}
											class="flex min-h-[28px] min-w-[28px] cursor-pointer items-center justify-center rounded-[var(--radius-sm)] border-0 bg-transparent p-1.5 text-[var(--text-tertiary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)] disabled:opacity-40"
											title="Edit schedule"
											aria-label="Edit {item.name}"
										>
											<PencilSimple size={14} />
										</button>
										<button
											type="button"
											disabled={!canExec}
											onclick={() => handleDelete(item)}
											class="flex min-h-[28px] min-w-[28px] cursor-pointer items-center justify-center rounded-[var(--radius-sm)] border-0 bg-transparent p-1.5 text-[var(--text-tertiary)] hover:bg-[var(--bg-hover)] hover:text-[var(--status-red)] disabled:opacity-40"
											title="Delete schedule"
											aria-label="Delete {item.name}"
										>
											<Trash size={14} />
										</button>
									</div>
								</TableCell>
							</TableRow>
							{#if expandedId === item.id && item.lastOutput}
								<TableRow class="bg-[var(--bg-table-row-alt)]">
									<TableCell colspan={6} class="px-4 py-3">
										<pre
											class="m-0 max-h-[220px] overflow-auto rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-shell)] p-3 font-mono text-xs text-[var(--text-primary)]">{item.lastOutput}</pre>
									</TableCell>
								</TableRow>
							{/if}
						{/each}
					{/if}
				</TableBody>
			</Table>
		</div>
	</LayerCard>
</div>

<Modal
	open={modalOpen}
	onclose={() => (modalOpen = false)}
	title={editing ? 'Edit Schedule' : 'Add Schedule'}
	subtitle="Commands execute directly via podman exec argv array (no shell wrapper)."
	size="md"
>
	<div class="flex flex-col gap-3.5">
		<Field label="Job name" required={true}>
			<Input bind:value={formName} placeholder="e.g. Clear cache" />
		</Field>

		<div class="flex flex-col gap-1.5">
			<Field label="Cron expression (5-field)" required={true}>
				<Input bind:value={formCron} placeholder="0 3 * * *" class="font-mono text-xs" />
			</Field>
			<div class="flex flex-wrap gap-1.5">
				{#each cronPresets as p (p.value)}
					<button
						type="button"
						onclick={() => (formCron = p.value)}
						class="cursor-pointer rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-table-row)] px-2 py-1 text-[11px] font-medium text-[var(--text-secondary)] hover:border-[var(--accent)] hover:text-[var(--text-primary)]"
					>
						{p.label}
					</button>
				{/each}
			</div>
		</div>

		<Field label="Command (argv)" required={true} description="Split on spaces or quotes.">
			<Input
				bind:value={formArgv}
				placeholder="php artisan cache:clear"
				class="font-mono text-xs"
			/>
		</Field>

		<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
			<Field label="Container">
				{#if serviceContainers.length > 0}
					<Select
						label=""
						bind:value={formContainer}
						options={serviceContainers.map((c) => ({ label: c.name, value: c.name }))}
						size="sm"
					/>
				{:else}
					<Input bind:value={formContainer} placeholder="auto-detect" class="font-mono text-xs" />
				{/if}
			</Field>
			<Field label="Timeout (seconds)">
				<Input type="number" bind:value={formTimeout} min="5" max="600" />
			</Field>
		</div>

		<div
			class="flex items-center justify-between rounded-[var(--radius-sm)] border border-[var(--border-subtle)] px-3 py-2"
		>
			<span class="text-xs font-medium text-[var(--text-primary)]">Enabled</span>
			<Switch aria-label="Schedule enabled" bind:checked={formEnabled} />
		</div>
	</div>

	{#snippet footer()}
		<Button variant="secondary" size="sm" onclick={() => (modalOpen = false)}>Cancel</Button>
		<Button variant="primary" size="sm" disabled={saving} onclick={handleSave}>
			{saving ? 'Saving…' : editing ? 'Save Changes' : 'Create Schedule'}
		</Button>
	{/snippet}
</Modal>
