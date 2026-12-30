<script lang="ts">
	import {
		CRON_PRESETS,
		buildCronFromBuilder,
		describeCron,
		parseCronToBuilder,
		type CronFrequency
	} from '$lib/utils/cron';
	import { Select } from '$lib/components/ui';
	import { Clock, WarningCircle } from 'phosphor-svelte';

	interface Props {
		value?: string;
		id?: string;
		disabled?: boolean;
		label?: string;
	}

	let {
		value = $bindable('0 3 * * *'),
		id = 'cron-expression',
		disabled = false,
		label = 'Schedule'
	}: Props = $props();

	let builder = $derived(parseCronToBuilder(value));
	let info = $derived(describeCron(value));

	const frequencyOptions = [
		{ label: 'Every hour', value: 'hourly' },
		{ label: 'Every N hours', value: 'every_n_hours' },
		{ label: 'Daily', value: 'daily' },
		{ label: 'Weekly', value: 'weekly' },
		{ label: 'Monthly', value: 'monthly' },
		{ label: 'Custom cron', value: 'custom' }
	];

	const intervalOptions = [
		{ label: '2 hours', value: '2' },
		{ label: '3 hours', value: '3' },
		{ label: '4 hours', value: '4' },
		{ label: '6 hours', value: '6' },
		{ label: '8 hours', value: '8' },
		{ label: '12 hours', value: '12' }
	];

	const dayOfWeekOptions = [
		{ label: 'Sunday', value: '0' },
		{ label: 'Monday', value: '1' },
		{ label: 'Tuesday', value: '2' },
		{ label: 'Wednesday', value: '3' },
		{ label: 'Thursday', value: '4' },
		{ label: 'Friday', value: '5' },
		{ label: 'Saturday', value: '6' }
	];

	const hourOptions = Array.from({ length: 24 }, (_, i) => ({
		label: String(i).padStart(2, '0'),
		value: String(i)
	}));

	const minuteOptions = ['0', '5', '10', '15', '20', '30', '45'].map((m) => ({
		label: m.padStart(2, '0'),
		value: m
	}));

	const dayOfMonthOptions = Array.from({ length: 28 }, (_, i) => ({
		label: `Day ${i + 1}`,
		value: String(i + 1)
	}));

	function updateBuilder(patch: Partial<typeof builder>) {
		const next = { ...builder, ...patch };
		if (next.frequency === 'custom') return;
		value = buildCronFromBuilder(next);
	}
</script>

<div class="flex flex-col gap-3">
	{#if label}
		<label for={id} class="text-xs font-medium text-[var(--text-primary)]">{label}</label>
	{/if}

	<!-- Quick Presets -->
	<div class="flex flex-wrap items-center gap-1.5">
		{#each CRON_PRESETS as preset (preset.expr)}
			{@const isActive = value.trim() === preset.expr}
			<button
				type="button"
				{disabled}
				onclick={() => (value = preset.expr)}
				class="cursor-pointer rounded-[var(--radius-sm)] border px-2.5 py-1 text-[11px] font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-50 {isActive
					? 'border-[var(--accent)] bg-[var(--accent-muted)] text-[var(--accent-text)]'
					: 'border-[var(--border)] bg-[var(--bg-surface)] text-[var(--text-secondary)] hover:border-[var(--accent)] hover:text-[var(--text-primary)]'}"
			>
				{preset.label}
			</button>
		{/each}
	</div>

	<!-- Visual Builder Controls -->
	<div class="grid grid-cols-1 gap-2 sm:grid-cols-3">
		<div class="flex flex-col gap-1">
			<span class="text-[11px] text-[var(--text-tertiary)]">Frequency</span>
			<Select
				value={builder.frequency}
				{disabled}
				size="sm"
				options={frequencyOptions}
				onValueChange={(val) => {
					if (typeof val === 'string' && val !== 'custom') {
						updateBuilder({ frequency: val as CronFrequency });
					}
				}}
			/>
		</div>

		{#if builder.frequency === 'every_n_hours'}
			<div class="flex flex-col gap-1">
				<span class="text-[11px] text-[var(--text-tertiary)]">Interval</span>
				<Select
					value={String(builder.intervalHours)}
					{disabled}
					size="sm"
					options={intervalOptions}
					onValueChange={(val) => {
						if (typeof val === 'string') updateBuilder({ intervalHours: Number(val) });
					}}
				/>
			</div>
			<div class="flex flex-col gap-1">
				<span class="text-[11px] text-[var(--text-tertiary)]">At minute</span>
				<Select
					value={String(builder.minute)}
					{disabled}
					size="sm"
					options={minuteOptions}
					onValueChange={(val) => {
						if (typeof val === 'string') updateBuilder({ minute: Number(val) });
					}}
				/>
			</div>
		{:else if builder.frequency === 'hourly'}
			<div class="flex flex-col gap-1">
				<span class="text-[11px] text-[var(--text-tertiary)]">At minute</span>
				<Select
					value={String(builder.minute)}
					{disabled}
					size="sm"
					options={minuteOptions}
					onValueChange={(val) => {
						if (typeof val === 'string') updateBuilder({ minute: Number(val) });
					}}
				/>
			</div>
		{:else if builder.frequency === 'daily'}
			<div class="flex flex-col gap-1">
				<span class="text-[11px] text-[var(--text-tertiary)]">Hour (24h)</span>
				<Select
					value={String(builder.hour)}
					{disabled}
					size="sm"
					options={hourOptions}
					onValueChange={(val) => {
						if (typeof val === 'string') updateBuilder({ hour: Number(val) });
					}}
				/>
			</div>
			<div class="flex flex-col gap-1">
				<span class="text-[11px] text-[var(--text-tertiary)]">Minute</span>
				<Select
					value={String(builder.minute)}
					{disabled}
					size="sm"
					options={minuteOptions}
					onValueChange={(val) => {
						if (typeof val === 'string') updateBuilder({ minute: Number(val) });
					}}
				/>
			</div>
		{:else if builder.frequency === 'weekly'}
			<div class="flex flex-col gap-1">
				<span class="text-[11px] text-[var(--text-tertiary)]">Day</span>
				<Select
					value={String(builder.dayOfWeek)}
					{disabled}
					size="sm"
					options={dayOfWeekOptions}
					onValueChange={(val) => {
						if (typeof val === 'string') updateBuilder({ dayOfWeek: Number(val) });
					}}
				/>
			</div>
			<div class="grid grid-cols-2 gap-1.5">
				<div class="flex flex-col gap-1">
					<span class="text-[11px] text-[var(--text-tertiary)]">Hour</span>
					<Select
						value={String(builder.hour)}
						{disabled}
						size="sm"
						options={hourOptions}
						onValueChange={(val) => {
							if (typeof val === 'string') updateBuilder({ hour: Number(val) });
						}}
					/>
				</div>
				<div class="flex flex-col gap-1">
					<span class="text-[11px] text-[var(--text-tertiary)]">Min</span>
					<Select
						value={String(builder.minute)}
						{disabled}
						size="sm"
						options={minuteOptions}
						onValueChange={(val) => {
							if (typeof val === 'string') updateBuilder({ minute: Number(val) });
						}}
					/>
				</div>
			</div>
		{:else if builder.frequency === 'monthly'}
			<div class="flex flex-col gap-1">
				<span class="text-[11px] text-[var(--text-tertiary)]">Day of month</span>
				<Select
					value={String(builder.dayOfMonth)}
					{disabled}
					size="sm"
					options={dayOfMonthOptions}
					onValueChange={(val) => {
						if (typeof val === 'string') updateBuilder({ dayOfMonth: Number(val) });
					}}
				/>
			</div>
			<div class="grid grid-cols-2 gap-1.5">
				<div class="flex flex-col gap-1">
					<span class="text-[11px] text-[var(--text-tertiary)]">Hour</span>
					<Select
						value={String(builder.hour)}
						{disabled}
						size="sm"
						options={hourOptions}
						onValueChange={(val) => {
							if (typeof val === 'string') updateBuilder({ hour: Number(val) });
						}}
					/>
				</div>
				<div class="flex flex-col gap-1">
					<span class="text-[11px] text-[var(--text-tertiary)]">Min</span>
					<Select
						value={String(builder.minute)}
						{disabled}
						size="sm"
						options={minuteOptions}
						onValueChange={(val) => {
							if (typeof val === 'string') updateBuilder({ minute: Number(val) });
						}}
					/>
				</div>
			</div>
		{/if}
	</div>

	<!-- Raw Editable Cron Expression -->
	<div class="flex flex-col gap-1">
		<div class="flex items-center justify-between">
			<span class="text-[11px] text-[var(--text-tertiary)]">Cron expression</span>
			<span class="font-[var(--font-mono)] text-[10px] text-[var(--text-muted)]">
				min &nbsp; hr &nbsp; dom &nbsp; mon &nbsp; dow
			</span>
		</div>
		<input
			{id}
			type="text"
			bind:value
			{disabled}
			placeholder="0 3 * * *"
			class="h-8 w-full rounded-[var(--radius-sm)] border border-[var(--border)] bg-[var(--bg-surface)] px-3 font-[var(--font-mono)] text-xs text-[var(--text-primary)] placeholder:text-[var(--text-muted)] transition-colors outline-none focus:border-[var(--accent)] focus:ring-1 focus:ring-[var(--accent)]/40 disabled:cursor-not-allowed disabled:opacity-50"
		/>
	</div>

	<!-- Live Plain-English Preview / Validation -->
	{#if info.valid}
		<div
			class="flex items-center gap-2 rounded-[var(--radius-sm)] border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-1.5 text-[11px] text-[var(--text-secondary)]"
		>
			<Clock size={13} class="shrink-0 text-[var(--accent)]" />
			<span>{info.description}</span>
		</div>
	{:else}
		<div
			class="flex items-center gap-2 rounded-[var(--radius-sm)] border border-[var(--status-red)]/30 bg-[var(--status-red-muted)] px-2.5 py-1.5 text-[11px] text-[var(--status-red)]"
		>
			<WarningCircle size={13} class="shrink-0" />
			<span>{info.error}</span>
		</div>
	{/if}
</div>
