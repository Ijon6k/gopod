export type CronFrequency = 'hourly' | 'every_n_hours' | 'daily' | 'weekly' | 'monthly' | 'custom';

export interface CronBuilderState {
	frequency: CronFrequency;
	minute: number;
	hour: number;
	intervalHours: number;
	dayOfWeek: number; // 0 = Sunday .. 6 = Saturday
	dayOfMonth: number; // 1 .. 28
}

export interface CronDescription {
	valid: boolean;
	description: string;
	error?: string;
}

const DAY_NAMES = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];
const PAD = (n: number) => String(n).padStart(2, '0');

export const CRON_PRESETS = [
	{ label: 'Every 6h', expr: '0 */6 * * *' },
	{ label: 'Every 12h', expr: '0 */12 * * *' },
	{ label: 'Daily 03:00', expr: '0 3 * * *' },
	{ label: 'Weekly Sun', expr: '0 2 * * 0' },
	{ label: 'Monthly 1st', expr: '0 0 1 * *' }
] as const;

const FIELD_LIMITS: Array<{ name: string; min: number; max: number }> = [
	{ name: 'minute', min: 0, max: 59 },
	{ name: 'hour', min: 0, max: 23 },
	{ name: 'day of month', min: 1, max: 31 },
	{ name: 'month', min: 1, max: 12 },
	{ name: 'day of week', min: 0, max: 7 }
];

function isValidCronField(part: string, min: number, max: number): boolean {
	if (!part) return false;
	const segments = part.split(',');
	for (const seg of segments) {
		if (!seg) return false;
		const [range, stepStr] = seg.split('/');
		if (seg.split('/').length > 2) return false;
		if (stepStr !== undefined) {
			if (!/^\d+$/.test(stepStr)) return false;
			const step = Number(stepStr);
			if (step <= 0 || step > max - min + 1) return false;
		}
		if (range === '*') continue;
		const bounds = range.split('-');
		if (bounds.length > 2) return false;
		for (const b of bounds) {
			if (!/^\d+$/.test(b)) return false;
			const num = Number(b);
			if (num < min || num > max) return false;
		}
		if (bounds.length === 2 && Number(bounds[0]) > Number(bounds[1])) return false;
	}
	return true;
}

export function validateCron(expr: string): string | null {
	const trimmed = expr.trim();
	if (!trimmed) return 'Cron expression is required.';
	const parts = trimmed.split(/\s+/);
	if (parts.length !== 5) {
		return 'Expected 5 space-separated fields: minute hour day month weekday.';
	}
	for (let i = 0; i < 5; i++) {
		const { name, min, max } = FIELD_LIMITS[i];
		if (!isValidCronField(parts[i], min, max)) {
			return `Invalid ${name} field "${parts[i]}" (allowed ${min}-${max}).`;
		}
	}
	return null;
}

export function describeCron(expr: string): CronDescription {
	const err = validateCron(expr);
	if (err) {
		return { valid: false, description: '', error: err };
	}

	const [min, hr, dom, mon, dow] = expr.trim().split(/\s+/);

	if (min === '*' && hr === '*' && dom === '*' && mon === '*' && dow === '*') {
		return { valid: true, description: 'Runs every minute' };
	}
	if (/^\*\/(\d+)$/.test(min) && hr === '*' && dom === '*' && mon === '*' && dow === '*') {
		const step = Number(min.slice(2));
		return { valid: true, description: `Runs every ${step} minute${step === 1 ? '' : 's'}` };
	}
	if (/^\d+$/.test(min) && hr === '*' && dom === '*' && mon === '*' && dow === '*') {
		return { valid: true, description: `Runs every hour at minute ${PAD(Number(min))}` };
	}
	if (/^\d+$/.test(min) && /^\*\/(\d+)$/.test(hr) && dom === '*' && mon === '*' && dow === '*') {
		const step = Number(hr.slice(2));
		return {
			valid: true,
			description: `Runs every ${step} hour${step === 1 ? '' : 's'} at minute ${PAD(Number(min))}`
		};
	}
	if (/^\d+$/.test(min) && /^\d+$/.test(hr) && dom === '*' && mon === '*' && dow === '*') {
		return { valid: true, description: `Runs every day at ${PAD(Number(hr))}:${PAD(Number(min))}` };
	}
	if (/^\d+$/.test(min) && /^\d+$/.test(hr) && dom === '*' && mon === '*' && /^\d+$/.test(dow)) {
		const dayIdx = Number(dow) % 7;
		return {
			valid: true,
			description: `Runs every ${DAY_NAMES[dayIdx]} at ${PAD(Number(hr))}:${PAD(Number(min))}`
		};
	}
	if (/^\d+$/.test(min) && /^\d+$/.test(hr) && /^\d+$/.test(dom) && mon === '*' && dow === '*') {
		return {
			valid: true,
			description: `Runs monthly on day ${Number(dom)} at ${PAD(Number(hr))}:${PAD(Number(min))}`
		};
	}

	return {
		valid: true,
		description: `Runs on custom cron schedule (${expr.trim()})`
	};
}

export function parseCronToBuilder(expr: string): CronBuilderState {
	const fallback: CronBuilderState = {
		frequency: 'daily',
		minute: 0,
		hour: 3,
		intervalHours: 6,
		dayOfWeek: 0,
		dayOfMonth: 1
	};

	if (validateCron(expr) !== null) return { ...fallback, frequency: 'custom' };
	const [min, hr, dom, mon, dow] = expr.trim().split(/\s+/);

	if (/^\d+$/.test(min) && hr === '*' && dom === '*' && mon === '*' && dow === '*') {
		return { ...fallback, frequency: 'hourly', minute: Number(min) };
	}
	if (/^\d+$/.test(min) && /^\*\/(\d+)$/.test(hr) && dom === '*' && mon === '*' && dow === '*') {
		return {
			...fallback,
			frequency: 'every_n_hours',
			minute: Number(min),
			intervalHours: Number(hr.slice(2))
		};
	}
	if (/^\d+$/.test(min) && /^\d+$/.test(hr) && dom === '*' && mon === '*' && dow === '*') {
		return { ...fallback, frequency: 'daily', minute: Number(min), hour: Number(hr) };
	}
	if (/^\d+$/.test(min) && /^\d+$/.test(hr) && dom === '*' && mon === '*' && /^\d+$/.test(dow)) {
		return {
			...fallback,
			frequency: 'weekly',
			minute: Number(min),
			hour: Number(hr),
			dayOfWeek: Number(dow) % 7
		};
	}
	if (/^\d+$/.test(min) && /^\d+$/.test(hr) && /^\d+$/.test(dom) && mon === '*' && dow === '*') {
		return {
			...fallback,
			frequency: 'monthly',
			minute: Number(min),
			hour: Number(hr),
			dayOfMonth: Math.min(28, Math.max(1, Number(dom)))
		};
	}

	return { ...fallback, frequency: 'custom' };
}

export function buildCronFromBuilder(state: CronBuilderState): string {
	const min = Math.min(59, Math.max(0, Math.floor(state.minute)));
	const hr = Math.min(23, Math.max(0, Math.floor(state.hour)));
	const interval = Math.min(12, Math.max(2, Math.floor(state.intervalHours)));
	const dow = Math.min(6, Math.max(0, Math.floor(state.dayOfWeek)));
	const dom = Math.min(28, Math.max(1, Math.floor(state.dayOfMonth)));

	switch (state.frequency) {
		case 'hourly':
			return `${min} * * * *`;
		case 'every_n_hours':
			return `${min} */${interval} * * *`;
		case 'daily':
			return `${min} ${hr} * * *`;
		case 'weekly':
			return `${min} ${hr} * * ${dow}`;
		case 'monthly':
			return `${min} ${hr} ${dom} * *`;
		default:
			return `${min} ${hr} * * *`;
	}
}
